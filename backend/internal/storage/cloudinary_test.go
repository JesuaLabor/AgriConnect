package storage

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestCloudinarySignMatchesDocumentedExample(t *testing.T) {
	// Example from Cloudinary's docs: params sorted, joined with &, secret appended, SHA-1.
	s := &CloudinaryStorage{secret: "abcd"}
	got := s.sign(map[string]string{"timestamp": "1315060510", "public_id": "sample"})
	if got != "c3470533147774275dd37996cc4d0e68fd03cd4f" {
		t.Errorf("signature = %s", got)
	}
}

func TestCloudinaryUpload(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/auto/upload" || r.ParseMultipartForm(1<<20) != nil {
			http.Error(w, "bad", 400)
			return
		}
		if r.FormValue("api_key") != "k" || r.FormValue("signature") == "" || r.FormValue("public_id") != "pic" {
			http.Error(w, `{"error":{"message":"bad params"}}`, 400)
			return
		}
		w.Write([]byte(`{"secure_url":"https://res.cloudinary.com/x/pic.png"}`))
	}))
	defer srv.Close()

	s := NewCloudinaryStorage("x", "k", "secret")
	s.baseURL = srv.URL
	url, err := s.Upload(context.Background(), "pic.png", "image/png", strings.NewReader("data"))
	if err != nil || url != "https://res.cloudinary.com/x/pic.png" {
		t.Fatalf("url=%q err=%v", url, err)
	}
}
