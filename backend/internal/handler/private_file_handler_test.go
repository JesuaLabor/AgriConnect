package handler

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/png"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/agriconnect/backend/internal/middleware"
	"github.com/agriconnect/backend/internal/privatefile"
	"github.com/agriconnect/backend/internal/repository"
	"github.com/agriconnect/backend/internal/secret"
	"github.com/agriconnect/backend/internal/service"
	"github.com/agriconnect/backend/internal/testdb"
	"github.com/go-chi/chi/v5"
	"github.com/golang-jwt/jwt/v5"
	"go.mongodb.org/mongo-driver/v2/bson"
)

func TestPaymentPicturesAreUploadedPrivatelyAndOpenedOnlyWithAFreshSignedLink(t *testing.T) {
	privatefile.SetKey("a-test-secret-a-test-secret-a-test-secret")
	ring, err := secret.NewRing(base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{9}, 32)), "")
	if err != nil {
		t.Fatal(err)
	}
	h := NewPrivateFileHandler(service.NewPrivateFileService(repository.NewPrivateFileRepository(testdb.New(t)), ring))
	r := chi.NewRouter()
	r.With(middleware.JWTAuth("s")).Post("/api/files", h.Upload)
	r.Get("/api/files/{id}", h.Serve)

	token := func(role string) string {
		tok, _ := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{"iss": middleware.TokenIssuer, "aud": middleware.TokenAudience, "sub": bson.NewObjectID().Hex(), "role": role,
			"sid": "s1", "tv": 0, "iat": time.Now().Unix(), "nbf": time.Now().Unix(), "exp": time.Now().Add(time.Hour).Unix()}).SignedString([]byte("s"))
		return tok
	}
	var pic bytes.Buffer
	_ = png.Encode(&pic, image.NewRGBA(image.Rect(0, 0, 4, 4)))
	upload := func(role, kind, name string, body []byte) *httptest.ResponseRecorder {
		var buf bytes.Buffer
		mw := multipart.NewWriter(&buf)
		part, _ := mw.CreateFormFile("file", name)
		part.Write(body)
		_ = mw.WriteField("kind", kind)
		mw.Close()
		req := httptest.NewRequest("POST", "/api/files", &buf)
		req.Header.Set("Content-Type", mw.FormDataContentType())
		req.Header.Set("Authorization", "Bearer "+token(role))
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		return rec
	}

	for name, rec := range map[string]*httptest.ResponseRecorder{
		"staff upload":  upload("lgu_staff", "payment_qr", "a.png", pic.Bytes()),
		"unknown kind":  upload("farmer", "profile_photo", "a.png", pic.Bytes()),
		"not a picture": upload("farmer", "payment_qr", "a.png", []byte("<script>alert(1)</script>")),
		"a video":       upload("farmer", "payment_proof", "a.mp4", []byte("....ftypisom")),
		"an svg":        upload("farmer", "payment_proof", "a.svg", []byte(`<svg xmlns="http://www.w3.org/2000/svg"/>`)),
	} {
		if rec.Code < 400 {
			t.Errorf("%s was accepted (%d)", name, rec.Code)
		}
	}
	rec := upload("buyer", "payment_proof", "proof.PNG", pic.Bytes())
	if rec.Code != http.StatusCreated {
		t.Fatalf("upload: %d %s", rec.Code, rec.Body)
	}
	var answer struct {
		URL string `json:"url"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &answer); err != nil {
		t.Fatal(err)
	}
	link := answer.URL
	u, err := url.Parse(link)
	if err != nil || !strings.HasPrefix(u.Path, privatefile.Prefix) || u.Query().Get("sig") == "" {
		t.Fatalf("the answer is not a signed private link: %q", link)
	}
	get := func(target string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest("GET", target, nil))
		return w
	}
	ok := get(link)
	if ok.Code != 200 || !strings.HasPrefix(ok.Header().Get("Content-Type"), "image/png") || ok.Header().Get("Cache-Control") != "private, no-store" {
		t.Fatalf("the signed link: %d %q %q", ok.Code, ok.Header().Get("Content-Type"), ok.Header().Get("Cache-Control"))
	}
	if _, err := png.Decode(bytes.NewReader(ok.Body.Bytes())); err != nil {
		t.Errorf("what came back is not the picture: %v", err)
	}
	id := strings.TrimPrefix(u.Path, privatefile.Prefix)
	tamper := u.Query()
	tamper.Set("exp", "9999999999")
	expired := privatefile.SignAt(privatefile.Prefix+id, time.Now().Add(-privatefile.LinkLife-time.Minute))
	for name, target := range map[string]string{
		"no signature":    u.Path,
		"a longer life":   u.Path + "?" + tamper.Encode(),
		"another file":    privatefile.Prefix + strings.Repeat("0", 24) + "?" + u.RawQuery,
		"an expired link": expired,
		"not an id":       privatefile.Prefix + "zzz?" + u.RawQuery,
	} {
		if rec := get(target); rec.Code != http.StatusNotFound {
			t.Errorf("%s: %d, want 404", name, rec.Code)
		}
	}
}
