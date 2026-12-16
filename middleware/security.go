package middleware

import (
	"log"
	"mime"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
)

// Request-header validation for the printer server.
//
// The server listens on 0.0.0.0:3000 and will print whatever bytes it is
// given, so any page in the cashier's browser (or anything else on the LAN)
// could otherwise trigger a print. The rules below are the standard browser
// safeguards for a local HTTP service:
//
//  1. Origin allowlist — when the browser sends Origin (every cross-origin
//     POST and every preflight does), it must be same-origin, a local/private
//     origin, or explicitly allowed. A public website can therefore not post
//     to the local printer server even if it guesses the port.
//  2. Client header — every request except /health must carry
//     X-POS-Client: X-Bagus-Printer. Custom headers force a CORS
//     preflight, so a simple cross-site form/image request is rejected
//     before it can reach a handler.
//  3. Content-Type — POST bodies must be application/json; the request body
//     is capped at MaxBodyBytes (16 MiB).
//  4. Method allowlist — each endpoint accepts exactly one method.
//
// The Host header is deliberately NOT restricted: the server must stay
// reachable through whatever name or address the cashier device uses
// (localhost, a LAN IP, a .test domain, a tunnel hostname, ...). Browser
// callers are still gated by Origin + X-POS-Client above.
//
// Environment overrides:
//
//	POS_PRINTER_ALLOWED_ORIGINS  comma-separated extra origins (scheme://host:port)
const (
	// ClientHeader identifies the official cashier web client.
	ClientHeader = "X-POS-Client"
	// ClientHeaderValue is hardcoded: X-Bagus-Printer is the only POS
	// client this server accepts. Rotate it by changing this constant and
	// PRINTER_CLIENT_VALUE in the web client together.
	ClientHeaderValue = "X-Bagus-Printer"
	// MaxBodyBytes caps a request body. A 2x capture of a long receipt is a
	// few hundred kilobytes as PNG; 16 MiB leaves ample headroom.
	MaxBodyBytes = 16 << 20
)

// defaultAllowedOrigins is compiled directly into the binary so the official
// cashier web clients can print without any .env or environment setup. It is
// additive: origins listed in POS_PRINTER_ALLOWED_ORIGINS (from .env or the
// environment) may allow more, but never remove these.
var defaultAllowedOrigins = []string{
	"https://staging-dc.alyasinimart.com",
	"https://dc.alyasinimart.com",
	"https://kasir.kodebagus.com",
	"https://alfindo.id",
}

// methodsByPath is the method allowlist. Paths absent from the map are not
// served by this server; the mux already answers 404 for them.
var methodsByPath = map[string]string{
	"/print":       http.MethodPost,
	"/print-image": http.MethodPost,
	"/printers":    http.MethodGet,
	"/test":        http.MethodGet,
	"/health":      http.MethodGet,
}

// Security rejects requests whose headers do not match the rules above
// before the wrapped handler runs.
func Security(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Cache-Control", "no-store")

		origin := r.Header.Get("Origin")
		if !originAllowed(origin, r.Host) {
			log.Printf("rejected Origin=%q (Host=%q): origin not allowed; add it to POS_PRINTER_ALLOWED_ORIGINS to allow it", origin, r.Host)
			http.Error(w, "origin not allowed", http.StatusForbidden)
			return
		}

		// /health stays reachable without client headers so operators can
		// probe readiness with a plain curl. It exposes no print capability.
		if r.URL.Path != "/health" {
			if !strings.EqualFold(r.Header.Get(ClientHeader), ClientHeaderValue) {
				http.Error(w, "missing or invalid "+ClientHeader+" header", http.StatusForbidden)
				return
			}
		}

		if want, ok := methodsByPath[r.URL.Path]; ok && r.Method != want {
			w.Header().Set("Allow", want)
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}

		if r.Method == http.MethodPost {
			mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
			if err != nil || mediaType != "application/json" {
				http.Error(w, "Content-Type must be application/json", http.StatusUnsupportedMediaType)
				return
			}
			r.Body = http.MaxBytesReader(w, r.Body, MaxBodyBytes)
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
