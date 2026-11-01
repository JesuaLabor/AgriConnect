package middleware

import (
	"net"
	"net/http"
	"net/netip"
	"strings"
)

var trustedProxies []netip.Prefix

// SetTrustedProxies sets the proxies whose X-Forwarded-For and CF-Connecting-IP headers are believed: a comma-separated
// list of addresses or CIDR ranges. Call it once at start. With none set, the connecting address is the client.
func SetTrustedProxies(list string) error {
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
		out = append(out, netip.PrefixFrom(a.Unmap(), a.Unmap().BitLen()))
	}
	trustedProxies = out
	return nil
}

func isTrusted(a netip.Addr) bool {
	a = a.Unmap()
	for _, p := range trustedProxies {
		if p.Contains(a) {
			return true
		}
	}
	return false
}

// hostOf returns the address part of "ip:port" (or the value itself when it has no port, as after ClientIP).
func hostOf(remote string) string {
	if h, _, err := net.SplitHostPort(remote); err == nil {
		return h
	}
	return remote
}

// ClientIP replaces chi's RealIP: the request's RemoteAddr becomes the real client address, but forwarded headers are
// only believed when the connecting peer is a configured trusted proxy. X-Forwarded-For is read from the right, so
// entries a client prepends are ignored: the client is the first address that is not itself a trusted proxy.
func ClientIP(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		peer, err := netip.ParseAddr(hostOf(r.RemoteAddr))
		if err == nil && isTrusted(peer) {
			if ip, err := netip.ParseAddr(strings.TrimSpace(r.Header.Get("CF-Connecting-IP"))); err == nil {
				r.RemoteAddr = ip.Unmap().String()
			} else {
				hops := strings.Split(strings.Join(r.Header.Values("X-Forwarded-For"), ","), ",")
				for i := len(hops) - 1; i >= 0; i-- {
					ip, err := netip.ParseAddr(strings.TrimSpace(hops[i]))
					if err != nil {
						break // a malformed entry: do not guess
					}
					if !isTrusted(ip) {
						r.RemoteAddr = ip.Unmap().String()
						break
					}
				}
			}
		}
		next.ServeHTTP(w, r)
	})
}
