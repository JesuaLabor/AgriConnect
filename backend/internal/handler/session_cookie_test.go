package handler

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/agriconnect/backend/internal/models"
)

func refreshCookieOf(t *testing.T, r *http.Request) *http.Cookie {
	t.Helper()
	rec := httptest.NewRecorder()
	deliver(rec, r, &models.AuthResponse{RefreshToken: "tok", User: models.User{Role: models.RoleFarmer}})
	for _, c := range rec.Result().Cookies() {
		if c.Name == refreshCookie {
			return c
		}
	}
	t.Fatal("no refresh cookie was set")
	return nil
}

func TestRefreshCookieIsAlwaysHttpOnlyAndSecureInProduction(t *testing.T) {
	defer func() { SecureCookies = false }()
	plain := httptest.NewRequest("POST", "/api/auth/login", nil) // what the API sees behind a proxy that did not say "https"
	if c := refreshCookieOf(t, plain); !c.HttpOnly || c.Secure || c.SameSite != http.SameSiteLaxMode || c.Path != "/api/auth" {
		t.Errorf("development cookie: %+v", c)
	}
	forwarded := httptest.NewRequest("POST", "/api/auth/login", nil)
	forwarded.Header.Set("X-Forwarded-Proto", "https")
	if c := refreshCookieOf(t, forwarded); !c.Secure {
		t.Error("a request the proxy marked https got a cookie without Secure")
	}
	SecureCookies = true
	if c := refreshCookieOf(t, plain); !c.Secure || !c.HttpOnly {
		t.Errorf("production cookie without the proxy header: %+v", c)
	}
	rec := httptest.NewRecorder()
	clearRefreshCookie(rec, plain)
	if c := rec.Result().Cookies(); len(c) != 1 || !c[0].Secure || c[0].MaxAge >= 0 {
		t.Errorf("the clearing cookie: %+v", c)
	}
}
