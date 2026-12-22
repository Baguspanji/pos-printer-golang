package middleware

import (
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

// ClientHeader is the custom header the official cashier web client sends.
// It is advertised in Access-Control-Allow-Headers so the browser may send it.
const ClientHeader = "X-POS-Client"

// defaultAllowedOrigins is compiled directly into the binary so the official
// cashier web clients can print without any .env or environment setup. It is
// additive: origins listed in POS_PRINTER_ALLOWED_ORIGINS (from .env or the
// environment) may allow more, but never remove these.
var defaultAllowedOrigins = []string{
	"https://staging-dc.alyasinimart.com",
	"https://dc.alyasinimart.com",
}

// CORS answers preflight requests and adds CORS headers to responses, but
// only for origins accepted by originAllowed: same-origin, local/private-
// network origins, or origins listed in POS_PRINTER_ALLOWED_ORIGINS. A public
// website never receives an Access-Control-Allow-Origin for this server, and
// its preflight is rejected so the real request is never sent.
func CORS(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		// Log incoming request
		log.Printf("[%s] %s %s - Remote: %s",
			time.Now().Format("2006-01-02 15:04:05"),
			r.Method,
			r.URL.Path,
			r.RemoteAddr)

		origin := r.Header.Get("Origin")
		allowed := origin != "" && originAllowed(origin, r.Host)
		if allowed {
			w.Header().Set("Access-Control-Allow-Origin", origin)
			w.Header().Add("Vary", "Origin")
		}
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers",
			"Content-Type, "+ClientHeader)
		w.Header().Set("Access-Control-Max-Age", "600")

		// Handle preflight requests
		if r.Method == http.MethodOptions {
			if origin != "" && !allowed {
				log.Printf("rejected preflight Origin=%q (Host=%q): origin not allowed; add it to POS_PRINTER_ALLOWED_ORIGINS to allow it", origin, r.Host)
				http.Error(w, "origin not allowed", http.StatusForbidden)
				return
			}
			w.WriteHeader(http.StatusNoContent)
			return
		}

		next(w, r)
	}
}

// originAllowed reports whether a browser Origin header may call the API.
// An empty Origin (curl, same-origin GET) is allowed. A non-empty Origin is
// accepted only when it is the request's own Host, a local/private-network
// origin, or an origin listed in POS_PRINTER_ALLOWED_ORIGINS. Allowlist
// entries and the Origin are compared in canonical form (lowercased
// scheme+host, default port dropped, trailing slash ignored), so
// "HTTP://Example.com/", "http://example.com" and "http://example.com:80"
// all match the entry "http://example.com".
func originAllowed(origin, requestHost string) bool {
	if origin == "" {
		return true
	}
	u, err := url.Parse(origin)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return false
	}
	if strings.EqualFold(u.Host, requestHost) {
		return true
	}
	if isLocalHost(stripPort(u.Host)) {
		return true
	}
	normalized := normalizeOrigin(origin)
	if normalized == "" {
		return false
	}
	for _, allowed := range AllowedOrigins() {
		if normalizeOrigin(allowed) == normalized {
			return true
		}
	}
	return false
}

// AllowedOrigins returns the origins the server accepts: the hardcoded
// defaults plus any POS_PRINTER_ALLOWED_ORIGINS entries.
func AllowedOrigins() []string {
	return append(append([]string{}, defaultAllowedOrigins...), envList("POS_PRINTER_ALLOWED_ORIGINS")...)
}

// normalizeOrigin returns a canonical "scheme://host[:port]" string used to
// compare a browser Origin against allowlist entries. It lowercases the
// scheme and host, drops default ports (80/443), and ignores any path or
// trailing slash. It returns "" when origin is not a valid absolute URL.
func normalizeOrigin(origin string) string {
	u, err := url.Parse(strings.TrimSpace(origin))
	if err != nil || u.Scheme == "" || u.Host == "" {
		return ""
	}
	scheme := strings.ToLower(u.Scheme)
	host := strings.ToLower(u.Hostname())
	port := u.Port()
	if port != "" && !isDefaultPort(scheme, port) {
		return scheme + "://" + net.JoinHostPort(host, port)
	}
	return scheme + "://" + host
}

// isDefaultPort reports whether port is the implicit port for scheme, which
// normalizeOrigin drops so "http://x:80" compares equal to "http://x".
func isDefaultPort(scheme, port string) bool {
	return (scheme == "http" && port == "80") ||
		(scheme == "https" && port == "443")
}

// isLocalHost matches loopback names, reserved local TLDs (.localhost,
// .test, .local — the Laravel Herd development domain uses .test) and
// private/loopback IP literals. Public domain names never match.
func isLocalHost(host string) bool {
	host = strings.ToLower(strings.Trim(host, "[]"))
	if host == "localhost" {
		return true
	}
	for _, suffix := range []string{".localhost", ".test", ".local"} {
		if strings.HasSuffix(host, suffix) {
			return true
		}
	}
	ip := net.ParseIP(host)
	return ip != nil && (ip.IsLoopback() || ip.IsPrivate())
}

// envList reads a comma-separated environment variable, ignoring blanks.
func envList(key string) []string {
	raw := os.Getenv(key)
	if raw == "" {
		return nil
	}
	var out []string
	for _, part := range strings.Split(raw, ",") {
		if part = strings.TrimSpace(part); part != "" {
			out = append(out, part)
		}
	}
	return out
}

// stripPort removes an optional :port and IPv6 brackets from a host.
func stripPort(host string) string {
	if h, _, err := net.SplitHostPort(host); err == nil {
		return h
	}
	return strings.Trim(host, "[]")
}