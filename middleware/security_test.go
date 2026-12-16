package middleware

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// isolateEnv clears the optional security environment so tests are not
// affected by the developer's shell or .env.
func isolateEnv(t *testing.T) {
	t.Helper()
	t.Setenv("POS_PRINTER_ALLOWED_ORIGINS", "")
}

type securityResult struct {
	code   int
	called bool
	header http.Header
}

// runSecurity sends one request through Security and reports whether the
// wrapped handler ran.
func runSecurity(t *testing.T, method, path string, mutate func(*http.Request)) securityResult {
	t.Helper()

	called := false
	handler := Security(func(w http.ResponseWriter, r *http.Request) {
		called = true
		w.WriteHeader(http.StatusOK)
	})

	req := httptest.NewRequest(method, path, strings.NewReader(`{}`))
	req.Host = "localhost:3000"
	req.Header.Set(ClientHeader, ClientHeaderValue)
	if method == http.MethodPost {
		req.Header.Set("Content-Type", "application/json")
	}
	if mutate != nil {
		mutate(req)
	}

	rec := httptest.NewRecorder()
	handler(rec, req)

	return securityResult{code: rec.Code, called: called, header: rec.Header()}
}

func TestSecurityAcceptsValidRequest(t *testing.T) {
	isolateEnv(t)

	cases := []struct {
		name   string
		method string
		path   string
		mutate func(*http.Request)
	}{
		{"print-image", http.MethodPost, "/print-image", nil},
		{"print", http.MethodPost, "/print", nil},
		{"printers", http.MethodGet, "/printers", nil},
		{"test", http.MethodGet, "/test?printerName=POS-58", nil},
		{"health", http.MethodGet, "/health", func(r *http.Request) {
			r.Header.Del(ClientHeader) // health needs no client header
		}},
		{"same-origin post", http.MethodPost, "/print-image", func(r *http.Request) {
			r.Header.Set("Origin", "http://localhost:3000")
		}},
		{"local dev origin", http.MethodPost, "/print-image", func(r *http.Request) {
			r.Header.Set("Origin", "https://cashier-n-accounting.test")
		}},
		{"lan origin", http.MethodPost, "/print-image", func(r *http.Request) {
			r.Header.Set("Origin", "http://192.168.1.20:5173")
		}},
		{"content type with charset", http.MethodPost, "/print", func(r *http.Request) {
			r.Header.Set("Content-Type", "application/json; charset=utf-8")
		}},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := runSecurity(t, c.method, c.path, c.mutate)
			if got.code != http.StatusOK || !got.called {
				t.Fatalf("code = %d, called = %v; want 200 and handler called", got.code, got.called)
			}
		})
	}
}

func TestSecurityDoesNotRestrictHost(t *testing.T) {
	isolateEnv(t)

	// Host is deliberately unrestricted: the server must stay reachable
	// through whatever name/address the cashier device uses, including
	// public-looking names and an empty Host (httptest/curl probes).
	// Browser callers remain gated by Origin + X-POS-Client.
	for _, host := range []string{
		"localhost:3000",
		"127.0.0.1:3000",
		"[::1]:3000",
		"192.168.1.9:3000",
		"10.0.0.5",
		"cashier-n-accounting.test",
		"printer.local",
		"printer.example.com:3000",
		"evil.example.com",
		"example.com:3000",
		"",
	} {
		t.Run("host="+host, func(t *testing.T) {
			got := runSecurity(t, http.MethodGet, "/printers", func(r *http.Request) {
				r.Host = host
			})
			if got.code != http.StatusOK || !got.called {
				t.Fatalf("code = %d, called = %v; want 200, handler called (Host unrestricted)", got.code, got.called)
			}
		})
	}

	// The unrestricted Host must not weaken the other gates: a foreign
	// Origin or a missing client header is still rejected on a public Host.
	got := runSecurity(t, http.MethodPost, "/print-image", func(r *http.Request) {
		r.Host = "printer.example.com:3000"
		r.Header.Set("Origin", "https://evil.example.com")
	})
	if got.code != http.StatusForbidden || got.called {
		t.Fatalf("code = %d, called = %v; want 403 for foreign Origin on public Host", got.code, got.called)
	}
}

func TestSecurityRejectsForeignOrigin(t *testing.T) {
	isolateEnv(t)

	for _, origin := range []string{
		"https://evil.example.com",
		"http://attacker.test.evil.com",
		"null",
	} {
		t.Run("origin="+origin, func(t *testing.T) {
			got := runSecurity(t, http.MethodPost, "/print-image", func(r *http.Request) {
				r.Header.Set("Origin", origin)
			})
			if got.code != http.StatusForbidden || got.called {
				t.Fatalf("code = %d, called = %v; want 403, handler not called", got.code, got.called)
			}
		})
	}
}

func TestSecurityAllowsConfiguredOrigin(t *testing.T) {
	isolateEnv(t)
	t.Setenv("POS_PRINTER_ALLOWED_ORIGINS", "https://pos.example.com/")

	got := runSecurity(t, http.MethodPost, "/print-image", func(r *http.Request) {
		r.Header.Set("Origin", "https://pos.example.com")
	})
	if got.code != http.StatusOK {
		t.Fatalf("code = %d; want 200", got.code)
	}
}

func TestOriginAllowedNormalizesAllowlist(t *testing.T) {
	isolateEnv(t)
	t.Setenv("POS_PRINTER_ALLOWED_ORIGINS",
		"http://pos.example.com, https://app.example.com:8443/")

	cases := []struct {
		origin string
		want   bool
	}{
		{"http://pos.example.com", true},
		{"HTTP://Pos.Example.com/", true},
		{"http://pos.example.com:80", true},
		{"http://pos.example.com/checkout", true},
		{"https://app.example.com:8443", true},
		{"https://app.example.com", false}, // entry pins :8443, not :443
		{"http://pos.example.com:8080", false},
		{"https://evil.example.com", false},
	}
	for _, c := range cases {
		t.Run(c.origin, func(t *testing.T) {
			if got := originAllowed(c.origin, "localhost:3000"); got != c.want {
				t.Fatalf("originAllowed(%q) = %v; want %v", c.origin, got, c.want)
			}
		})
	}
}

func TestOriginAllowedIncludesHardcodedDefaults(t *testing.T) {
	// These origins are compiled into the binary and must be accepted even
	// with no POS_PRINTER_ALLOWED_ORIGINS set.
	isolateEnv(t)

	for _, origin := range []string{
		"https://staging-dc.alyasinimart.com",
		"https://dc.alyasinimart.com",
		"https://kasir.kodebagus.com",
		"https://alfindo.id",
	} {
		t.Run(origin, func(t *testing.T) {
			if got := originAllowed(origin, "localhost:3000"); !got {
				t.Fatalf("originAllowed(%q) = false; want true (hardcoded default)", origin)
			}
		})
	}
}

func TestSecurityRequiresClientHeader(t *testing.T) {
	isolateEnv(t)

	got := runSecurity(t, http.MethodPost, "/print-image", func(r *http.Request) {
		r.Header.Del(ClientHeader)
	})
	if got.code != http.StatusForbidden || got.called {
		t.Fatalf("code = %d, called = %v; want 403, handler not called", got.code, got.called)
	}

	got = runSecurity(t, http.MethodPost, "/print-image", func(r *http.Request) {
		r.Header.Set(ClientHeader, "another-app")
	})
	if got.code != http.StatusForbidden {
		t.Fatalf("code = %d; want 403 for wrong client header", got.code)
	}

	// Hardcoded client identity: only X-Bagus-Printer is accepted. The
	// previous value (cashier-accounting) must stay rejected so an old
	// bundle cannot print against a server that rotated the value.
	if ClientHeader != "X-POS-Client" || ClientHeaderValue != "X-Bagus-Printer" {
		t.Fatalf("client header = %s: %s; want X-POS-Client: X-Bagus-Printer (hardcoded)", ClientHeader, ClientHeaderValue)
	}
	got = runSecurity(t, http.MethodPost, "/print-image", func(r *http.Request) {
		r.Header.Set(ClientHeader, "cashier-accounting")
	})
	if got.code != http.StatusForbidden || got.called {
		t.Fatalf("code = %d, called = %v; want 403 for previous client value", got.code, got.called)
	}
}

func TestSecurityMethodAllowlist(t *testing.T) {
	isolateEnv(t)

	cases := []struct {
		method string
		path   string
		want   string
	}{
		{http.MethodGet, "/print-image", http.MethodPost},
		{http.MethodPost, "/printers", http.MethodGet},
		{http.MethodPost, "/health", http.MethodGet},
		{http.MethodPut, "/print", http.MethodPost},
	}
	for _, c := range cases {
		t.Run(c.method+" "+c.path, func(t *testing.T) {
			got := runSecurity(t, c.method, c.path, nil)
			if got.code != http.StatusMethodNotAllowed || got.called {
				t.Fatalf("code = %d, called = %v; want 405, handler not called", got.code, got.called)
			}
			if allow := got.header.Get("Allow"); allow != c.want {
				t.Fatalf("Allow = %q, want %q", allow, c.want)
			}
		})
	}
}

func TestSecurityRequiresJSONContentType(t *testing.T) {
	isolateEnv(t)

	for _, contentType := range []string{"", "text/plain", "application/x-www-form-urlencoded"} {
		t.Run("ct="+contentType, func(t *testing.T) {
			got := runSecurity(t, http.MethodPost, "/print", func(r *http.Request) {
				r.Header.Set("Content-Type", contentType)
			})
			if got.code != http.StatusUnsupportedMediaType || got.called {
				t.Fatalf("code = %d, called = %v; want 415, handler not called", got.code, got.called)
			}
		})
	}
}

func TestSecurityCapsRequestBody(t *testing.T) {
	isolateEnv(t)

	handler := Security(func(w http.ResponseWriter, r *http.Request) {
		if _, err := io.ReadAll(r.Body); err != nil {
			w.WriteHeader(http.StatusRequestEntityTooLarge)
			return
		}
		w.WriteHeader(http.StatusOK)
	})

	req := httptest.NewRequest(http.MethodPost, "/print-image", nil)
	req.Host = "localhost:3000"
	req.Header.Set(ClientHeader, ClientHeaderValue)
	req.Header.Set("Content-Type", "application/json")
	// 16 MiB + 1 byte, streamed so the test does not hold it as a string.
	req.Body = io.NopCloser(io.LimitReader(&repeatReader{}, MaxBodyBytes+1))

	rec := httptest.NewRecorder()
	handler(rec, req)

	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("code = %d; want 413 from oversized body", rec.Code)
	}
}

// repeatReader yields 'a' bytes indefinitely, keeping the oversized-body test
// cheap.
type repeatReader struct{}

func (r *repeatReader) Read(p []byte) (int, error) {
	for i := range p {
		p[i] = 'a'
	}
	return len(p), nil
}

func TestCORSReflectsAllowedOriginOnly(t *testing.T) {
	isolateEnv(t)

	next := func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusOK) }

	// Allowed origin: ACAO echoes the exact origin (never "*") so browser
	// credentials/credentials-free requests both stay origin-scoped.
	req := httptest.NewRequest(http.MethodPost, "/print-image", strings.NewReader(`{}`))
	req.Host = "localhost:3000"
	req.Header.Set("Origin", "https://cashier-n-accounting.test")
	rec := httptest.NewRecorder()
	CORS(next)(rec, req)
	if got := rec.Header().Get("Access-Control-Allow-Origin"); got != "https://cashier-n-accounting.test" {
		t.Fatalf("ACAO = %q; want echoed origin", got)
	}

	// Preflight from a public origin is rejected before any handler runs.
	preflight := httptest.NewRequest(http.MethodOptions, "/print-image", nil)
	preflight.Host = "localhost:3000"
	preflight.Header.Set("Origin", "https://evil.example.com")
	preflight.Header.Set("Access-Control-Request-Method", "POST")
	rec = httptest.NewRecorder()
	CORS(next)(rec, preflight)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("preflight code = %d; want 403", rec.Code)
	}
	if got := rec.Header().Get("Access-Control-Allow-Origin"); got != "" {
		t.Fatalf("ACAO = %q; want empty for rejected origin", got)
	}
}
