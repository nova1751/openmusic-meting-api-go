package providerhttp

import (
	"net"
	"net/http"
	"net/netip"
	"strings"
)

// ClientAddress extracts the client IP from a single trusted reverse-proxy header
// (using its rightmost comma-separated entry) with fallback to RemoteAddr.
// IPv6 addresses are masked to /64 so a single client cannot rotate addresses
// within its allocation.
func ClientAddress(r *http.Request, header string) string {
	candidates := []string{}
	if header != "" {
		if values := r.Header.Values(header); len(values) > 0 {
			parts := strings.Split(values[len(values)-1], ",")
			candidates = append(candidates, parts[len(parts)-1])
		}
	}
	if host, _, err := net.SplitHostPort(r.RemoteAddr); err == nil {
		candidates = append(candidates, host)
	}
	for _, candidate := range candidates {
		addr, err := netip.ParseAddr(strings.TrimSpace(candidate))
		if err != nil {
			continue
		}
		addr = addr.Unmap().WithZone("")
		if addr.Is6() {
			return netip.PrefixFrom(addr, 64).Masked().String()
		}
		return addr.String()
	}
	return "unknown"
}

// ValidHeaderName reports whether name is a valid ASCII HTTP header token up to 64 bytes.
func ValidHeaderName(name string) bool {
	for _, c := range name {
		if !(c == '-' || c >= '0' && c <= '9' || c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z') {
			return false
		}
	}
	return name != "" && len(name) <= 64
}
