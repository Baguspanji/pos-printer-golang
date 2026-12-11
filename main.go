package main

import (
	"bufio"
	"fmt"
	"log"
	"net/http"
	"os"
	"strings"

	"github.com/baguspanji/pos-printer/middleware"
	"github.com/baguspanji/pos-printer/posprinter"
)

// Each route is wrapped twice: CORS answers preflight (OPTIONS) and reflects
// allowed origins, Security validates Origin / X-POS-Client /
// Content-Type / method and caps the body (Host is unrestricted).
// See middleware/security.go.
func main() {
	loadEnv(".env")

	http.HandleFunc("/print", middleware.CORS(middleware.Security(posprinter.PrintHandler)))
	http.HandleFunc("/print-image", middleware.CORS(middleware.Security(posprinter.PrintImageHandler)))
	http.HandleFunc("/printers", middleware.CORS(middleware.Security(posprinter.PrintersHandler)))
	http.HandleFunc("/test", middleware.CORS(middleware.Security(posprinter.TestHandler)))
	http.HandleFunc("/health", middleware.CORS(middleware.Security(posprinter.HealthHandler)))

	fmt.Println("Printer middleware running on 0.0.0.0:3000")
	log.Fatal(http.ListenAndServe("0.0.0.0:3000", nil))
}

// loadEnv reads KEY=VALUE lines from a .env file next to the binary into the
// process environment, so settings such as POS_PRINTER_ALLOWED_ORIGINS can be
// configured without exporting them in every shell. It is called before the
// server starts, and env values are read lazily per request by middleware, so
// allowlisted origins apply immediately.
//
// Existing environment variables are never overwritten: a real env var
// (export/set, a service manager, docker) always wins over the file. Blank
// lines, `#` comments and malformed lines are ignored.
func loadEnv(path string) {
	f, err := os.Open(path)
	if err != nil {
		return
	}
	defer f.Close()

	s := bufio.NewScanner(f)
	for s.Scan() {
		line := strings.TrimSpace(s.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		key = strings.TrimSpace(key)
		value = strings.TrimSpace(value)
		// Strip one matching pair of single/double quotes (dotenv-style).
		if len(value) >= 2 && (value[0] == '"' || value[0] == '\'') && value[len(value)-1] == value[0] {
			value = value[1 : len(value)-1]
		}
		if key == "" || os.Getenv(key) != "" {
			continue
		}
		os.Setenv(key, value)
	}
}
