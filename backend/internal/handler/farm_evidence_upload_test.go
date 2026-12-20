package handler

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/png"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/agriconnect/backend/internal/middleware"
	"github.com/agriconnect/backend/internal/privatefile"
	"github.com/agriconnect/backend/internal/repository"
	"github.com/agriconnect/backend/internal/scan"
	"github.com/agriconnect/backend/internal/secret"
	"github.com/agriconnect/backend/internal/service"
	"github.com/agriconnect/backend/internal/testdb"
	"github.com/go-chi/chi/v5"
	"github.com/golang-jwt/jwt/v5"
	"go.mongodb.org/mongo-driver/v2/bson"
)

type fakeScan struct{ err error }

func (f fakeScan) Scan(context.Context, []byte) error { return f.err }

func TestFarmEvidenceAcceptsPDFsOnlyForFarmersAfterAScan(t *testing.T) {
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
	upload := func(role, kind, name string, body []byte) *httptest.ResponseRecorder {
		var buf bytes.Buffer
		mw := multipart.NewWriter(&buf)
		part, _ := mw.CreateFormFile("file", name)
		_, _ = part.Write(body)
		_ = mw.WriteField("kind", kind)
		_ = mw.Close()
		req := httptest.NewRequest("POST", "/api/files", &buf)
		req.Header.Set("Content-Type", mw.FormDataContentType())
		req.Header.Set("Authorization", "Bearer "+token(role))
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		return rec
	}
	pdf := []byte("%PDF-1.4\n1 0 obj<<>>endobj\ntrailer<<>>\n%%EOF")

	// no scanner configured (or a clean one): a farmer's PDF is kept and served as a download
	rec := upload("farmer", "farm_evidence", "title.pdf", pdf)
	if rec.Code != http.StatusCreated {
		t.Fatalf("a farmer's PDF: %d %s", rec.Code, rec.Body)
	}
	var out struct{ URL string }
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	get := httptest.NewRecorder()
	r.ServeHTTP(get, httptest.NewRequest("GET", out.URL, nil))
	if get.Code != 200 || get.Header().Get("Content-Type") != "application/pdf" || !strings.HasPrefix(get.Header().Get("Content-Disposition"), "attachment") || !bytes.Equal(get.Body.Bytes(), pdf) {
		t.Errorf("served: %d %v", get.Code, get.Header())
	}
	unsigned := httptest.NewRecorder()
	r.ServeHTTP(unsigned, httptest.NewRequest("GET", strings.SplitN(out.URL, "?", 2)[0], nil))
	if unsigned.Code != 404 {
		t.Errorf("without a signature: %d", unsigned.Code)
	}

	for name, rec := range map[string]*httptest.ResponseRecorder{
		"a buyer attaching evidence":      upload("buyer", "farm_evidence", "a.pdf", pdf),
		"a supplier attaching evidence":   upload("supplier", "farm_evidence", "a.pdf", pdf),
		"a buyer sending an RSBSA card":   upload("buyer", "rsbsa_card", "a.png", tinyPNG()),
		"a PDF as an RSBSA card":          upload("farmer", "rsbsa_card", "a.pdf", pdf),
		"staff attaching evidence":        upload("lgu_staff", "farm_evidence", "a.pdf", pdf),
		"a PDF as a payment proof":        upload("farmer", "payment_proof", "a.pdf", pdf),
		"a PDF as a payment QR":           upload("farmer", "payment_qr", "a.pdf", pdf),
		"text renamed .pdf":               upload("farmer", "farm_evidence", "a.pdf", []byte("<script>alert(1)</script>")),
		"a program in a PDF-looking file": upload("farmer", "farm_evidence", "a.exe", pdf),
		"an SVG":                          upload("farmer", "farm_evidence", "a.svg", []byte(`<svg xmlns="http://www.w3.org/2000/svg"/>`)),
	} {
		if rec.Code < 400 {
			t.Errorf("%s was accepted (%d)", name, rec.Code)
		}
	}
	if big := upload("farmer", "farm_evidence", "big.pdf", append(append([]byte{}, pdf...), make([]byte, maxImageBytes)...)); big.Code != http.StatusBadRequest {
		t.Errorf("an oversized PDF: %d", big.Code)
	}

	h.SetScanner(fakeScan{err: scan.ErrInfected})
	if rec := upload("farmer", "farm_evidence", "a.pdf", pdf); rec.Code != http.StatusUnprocessableEntity {
		t.Errorf("infected: %d", rec.Code)
	}
	h.SetScanner(fakeScan{err: scan.ErrUnavailable})
	if rec := upload("farmer", "farm_evidence", "a.pdf", pdf); rec.Code != http.StatusServiceUnavailable {
		t.Errorf("scanner down: %d (nothing may be kept unchecked)", rec.Code)
	}
}

func tinyPNG() []byte {
	var b bytes.Buffer
	_ = png.Encode(&b, image.NewRGBA(image.Rect(0, 0, 2, 2)))
	return b.Bytes()
}
