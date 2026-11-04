package middleware

import (
	"net/http"
	"net/netip"
	"strings"
)

var platformNets []netip.Prefix

// SetPlatformNetworks limits the Platform Admin API (/api/platform/*) to clients on the listed addresses or CIDR ranges (the
// office or a VPN). Empty = no limit. It is a second lock behind the sign-in and two-step code, not a replacement for them.
// The client address is the one ClientIP settled on (forwarded headers are believed only from TRUSTED_PROXIES).
func SetPlatformNetworks(list string) error {
	var out []netip.Prefix
	for _, item := range strings.Split(list, ",") {
		item = strings.TrimSpace(item)
		if item == "" {
			continue
		}
		if p, err := netip.ParsePrefix(item); err == nil {
			out = append(out, p.Masked())
			continue
		}
		a, err := netip.ParseAddr(item)
		if err != nil {
			return err
		}
		a = a.Unmap()
		out = append(out, netip.PrefixFrom(a, a.BitLen()))
	}
	platformNets = out
	return nil
}

// PlatformNetworks answers 404 to a client outside the Platform Admin networks (nothing is revealed about the routes).
func PlatformNetworks(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if len(platformNets) > 0 {
			a, err := netip.ParseAddr(hostOf(r.RemoteAddr))
			ok := false
			if err == nil {
				a = a.Unmap()
				for _, p := range platformNets {
					if p.Contains(a) {
						ok = true
						break
					}
				}
			}
			if !ok {
				http.NotFound(w, r)
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}
