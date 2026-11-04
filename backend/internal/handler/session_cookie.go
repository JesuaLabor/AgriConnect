package handler

import (
	"net/http"
	"time"

	"github.com/agriconnect/backend/internal/models"
	"github.com/agriconnect/backend/internal/service"
)

// refreshCookie is the name of the httpOnly cookie that carries the refresh token. It is only sent to /api/auth.
const refreshCookie = "agriconnect_rt"

// nativeClient is the header the Android app sends: it has no cookie jar of its own, so it receives the refresh token in the
// body and keeps it in the device's secure storage.
func nativeClient(r *http.Request) bool { return r.Header.Get("X-Client-Type") == "native" }

func secureRequest(r *http.Request) bool {
	return SecureCookies || r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https"
}

// SecureCookies makes every cookie Secure whatever the request looks like. main sets it in production: behind a proxy the API sees plain
// http, and a missing X-Forwarded-Proto header must never produce a refresh cookie that browsers would also send over http.
var SecureCookies bool

// deliver moves a new refresh token out of the response body into its cookie (the native app gets it in the body instead).
// Every handler that returns a session calls it, so no path forgets the cookie.
func deliver(w http.ResponseWriter, r *http.Request, resp *models.AuthResponse) {
	if resp == nil || resp.RefreshToken == "" || nativeClient(r) {
		return
	}
	// #nosec G124 -- Secure follows the request (https in production; plain http only on a developer's machine); HttpOnly and SameSite are set
	// nosemgrep: go.lang.security.audit.net.cookie-missing-secure.cookie-missing-secure
	http.SetCookie(w, &http.Cookie{
		Name: refreshCookie, Value: resp.RefreshToken, Path: "/api/auth", HttpOnly: true, SameSite: http.SameSiteLaxMode,
		Secure: secureRequest(r), MaxAge: int(service.RefreshLifetime(resp.User.Role) / time.Second),
	})
	resp.RefreshToken = ""
}

func clearRefreshCookie(w http.ResponseWriter, r *http.Request) {
	// #nosec G124 -- same as above: Secure follows the request
	// nosemgrep: go.lang.security.audit.net.cookie-missing-secure.cookie-missing-secure
	http.SetCookie(w, &http.Cookie{Name: refreshCookie, Value: "", Path: "/api/auth", HttpOnly: true, SameSite: http.SameSiteLaxMode, Secure: secureRequest(r), MaxAge: -1})
}

// presentedRefresh is the refresh token a request carries: the cookie, or the body for the native app.
func presentedRefresh(r *http.Request, bodyToken string) string {
	if nativeClient(r) {
		return bodyToken
	}
	if c, err := r.Cookie(refreshCookie); err == nil {
		return c.Value
	}
	return ""
}
