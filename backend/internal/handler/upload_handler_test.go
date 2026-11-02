package handler

import (
	"bytes"
	"context"
	"encoding/binary"
	"hash/crc32"
	"image"
	"image/color"
	"image/gif"
	"image/png"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"regexp"
	"testing"
	"time"

	"github.com/agriconnect/backend/internal/middleware"
	"github.com/golang-jwt/jwt/v5"
)

type fakeStorage struct {
	uploaded    bool
	name, ctype string
	data        []byte
}

func (f *fakeStorage) Upload(_ context.Context, name, ctype string, r io.Reader) (string, error) {
	f.uploaded, f.name, f.ctype = true, name, ctype
	f.data, _ = io.ReadAll(r)
	return "/uploads/" + name, nil
}
func (f *fakeStorage) Delete(context.Context, string) error { return nil }

func upload(t *testing.T, name string, body []byte) (int, bool) {
	t.Helper()
	code, fs := uploadTo(t, name, body)
	return code, fs.uploaded
}

func uploadTo(t *testing.T, name string, body []byte) (int, *fakeStorage) {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	part, _ := mw.CreateFormFile("file", name)
	part.Write(body)
	mw.Close()

	tok, _ := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{"iss": middleware.TokenIssuer, "aud": middleware.TokenAudience, "sub": "u1", "role": "farmer", "sid": "s1", "tv": 0,
		"iat": time.Now().Unix(), "nbf": time.Now().Unix(), "exp": time.Now().Add(time.Hour).Unix()}).SignedString([]byte("s"))
	req := httptest.NewRequest("POST", "/", &buf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set("Authorization", "Bearer "+tok)

	fs := &fakeStorage{}
	rec := httptest.NewRecorder()
	middleware.JWTAuth("s")(http.HandlerFunc(NewUploadHandler(fs).UploadImage)).ServeHTTP(rec, req)
	return rec.Code, fs
}

func TestUploadValidation(t *testing.T) {
	var pngBuf bytes.Buffer
	_ = png.Encode(&pngBuf, image.NewRGBA(image.Rect(0, 0, 4, 4)))
	pngBytes := pngBuf.Bytes()
	headerOnly := append([]byte("\x89PNG\r\n\x1a\n"), make([]byte, 32)...) // looks like a PNG to a sniffer, is not a picture

	if code, ok := upload(t, "a.png", pngBytes); code != 200 || !ok {
		t.Errorf("valid png: code %d uploaded %v", code, ok)
	}
	for name, body := range map[string][]byte{
		"fake.png":   []byte("<?php system($_GET['c']); ?>"),
		"page.html":  []byte("<script>alert(1)</script>"),
		"run.exe":    []byte("MZ"),
		"noext":      pngBytes,
		"header.png": headerOnly,
		"vid.mp4":    []byte("not a video at all"),
	} {
		if code, ok := upload(t, name, body); code != 400 || ok {
			t.Errorf("%s: code %d uploaded %v, want 400/false", name, code, ok)
		}
	}
}

// What is stored is a clean picture under a name the client did not choose.
func TestUploadStoresACleanPictureUnderARandomName(t *testing.T) {
	var buf bytes.Buffer
	_ = png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 4, 4)))
	raw := buf.Bytes()
	iend := len(raw) - 12
	text := append(binary.BigEndian.AppendUint32(nil, uint32(len("Comment\x00hidden-gps-note"))), []byte("tEXtComment\x00hidden-gps-note")...)
	text = binary.BigEndian.AppendUint32(text, crc32.ChecksumIEEE([]byte("tEXtComment\x00hidden-gps-note")))
	dirty := append(append(append([]byte{}, raw[:iend]...), text...), raw[iend:]...)

	code, fs := uploadTo(t, "../../etc/pass\\wd photo.PNG", dirty)
	if code != 200 || !fs.uploaded {
		t.Fatalf("upload: %d", code)
	}
	if bytes.Contains(fs.data, []byte("hidden-gps-note")) {
		t.Error("the hidden text was stored")
	}
	if fs.ctype != "image/png" || !regexp.MustCompile(`^[0-9a-f]{32}\.png$`).MatchString(fs.name) {
		t.Errorf("stored as %q (%s): the name must be random hex, nothing from the client", fs.name, fs.ctype)
	}
	// a disguised file: a GIF named .png is not accepted as a PNG
	var gb bytes.Buffer
	_ = gif.Encode(&gb, image.NewPaletted(image.Rect(0, 0, 2, 2), []color.Color{color.Black, color.White}), nil)
	if code, ok := upload(t, "pic.png", gb.Bytes()); code != 400 || ok {
		t.Errorf("a gif named png: %d %v", code, ok)
	}
}
