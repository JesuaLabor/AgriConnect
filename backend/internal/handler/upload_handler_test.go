package handler

import (
	"bytes"
	"context"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/agriconnect/backend/internal/middleware"
	"github.com/golang-jwt/jwt/v5"
)

type fakeStorage struct{ uploaded bool }

func (f *fakeStorage) Upload(context.Context, string, string, io.Reader) (string, error) {
	f.uploaded = true
	return "/uploads/x", nil
}
func (f *fakeStorage) Delete(context.Context, string) error { return nil }

func upload(t *testing.T, name string, body []byte) (int, bool) {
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
	return rec.Code, fs.uploaded
}

func TestUploadValidation(t *testing.T) {
	png := append([]byte("\x89PNG\r\n\x1a\n"), make([]byte, 32)...)

	if code, ok := upload(t, "a.png", png); code != 200 || !ok {
		t.Errorf("valid png: code %d uploaded %v", code, ok)
	}
	for name, body := range map[string][]byte{
		"fake.png":  []byte("<?php system($_GET['c']); ?>"),
		"page.html": []byte("<script>alert(1)</script>"),
		"run.exe":   []byte("MZ"),
		"noext":     png,
		"vid.mp4":   []byte("not a video at all"),
	} {
		if code, ok := upload(t, name, body); code != 400 || ok {
			t.Errorf("%s: code %d uploaded %v, want 400/false", name, code, ok)
		}
	}
}
