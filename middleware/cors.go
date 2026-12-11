package middleware

import (
	"log"
	"net/http"
	"time"
)

// CORS answers preflight requests and adds CORS headers to responses, but
// only for origins accepted by originAllowed (see security.go): same-origin,
// local/private-network origins, or origins listed in
// POS_PRINTER_ALLOWED_ORIGINS. A public website never receives an
// Access-Control-Allow-Origin for this server, and its preflight is rejected
// so the real request is never sent.
//
// It must wrap Security so OPTIONS is answered before header validation.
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
