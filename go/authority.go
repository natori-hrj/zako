package zako

import (
	"net/http"
	"net/netip"
	"strings"
)

func hostFilter(allowed map[string]struct{}, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key, valid := authorityKey(r.Host)
		if _, ok := allowed[key]; !valid || !ok {
			http.Error(w, "Bad Request", http.StatusBadRequest)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// authorityKey validates the authority without collapsing IP spellings, a
// trailing DNS dot, or the distinction between an absent and an explicit port.
func authorityKey(value string) (string, bool) {
	if strings.HasPrefix(value, "[") {
		host, suffix, closed := strings.Cut(value[1:], "]")
		ip, err := netip.ParseAddr(host)
		if !closed || err != nil || !ip.Is6() || !validIP(ip) {
			return "", false
		}
		port, hasPort := strings.CutPrefix(suffix, ":")
		return value, suffix == "" || (hasPort && validPort(port))
	}

	host, port, hasPort := strings.Cut(value, ":")
	if hasPort && !validPort(port) {
		return "", false
	}
	if ip, err := netip.ParseAddr(host); err == nil {
		return value, ip.Is4()
	}
	if !validDNSName(host) {
		return "", false
	}
	return strings.ToLower(value), true
}

func validDNSName(host string) bool {
	name := strings.TrimSuffix(host, ".")
	if len(name) == 0 || len(name) > 253 {
		return false
	}
	hasNonDigit := false
	for label := range strings.SplitSeq(name, ".") {
		if len(label) == 0 || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return false
		}
		for _, c := range label {
			switch {
			case '0' <= c && c <= '9':
			case 'a' <= c && c <= 'z', 'A' <= c && c <= 'Z', c == '-':
				hasNonDigit = true
			default:
				return false
			}
		}
	}
	// All-numeric names can be interpreted as alternative IPv4 spellings.
	return hasNonDigit
}
