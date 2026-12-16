package main

import (
	"bufio"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/baguspanji/pos-printer/middleware"
	"github.com/baguspanji/pos-printer/posprinter"
)

// Each route is wrapped twice: CORS answers preflight (OPTIONS) and reflects
// allowed origins, Security validates Origin / X-POS-Client /
// Content-Type / method and caps the body (Host is unrestricted).
// See middleware/security.go.
func main() {
	if path, ok := loadEnv(); ok {
		log.Printf("loaded config from %s", path)
	}

	log.Printf("allowed origins: %s", strings.Join(middleware.AllowedOrigins(), ", "))

	http.HandleFunc("/print", middleware.CORS(middleware.Security(posprinter.PrintHandler)))
	http.HandleFunc("/print-image", middleware.CORS(middleware.Security(posprinter.PrintImageHandler)))
	http.HandleFunc("/printers", middleware.CORS(middleware.Security(posprinter.PrintersHandler)))
	http.HandleFunc("/test", middleware.CORS(middleware.Security(posprinter.TestHandler)))
	http.HandleFunc("/health", middleware.CORS(middleware.Security(posprinter.HealthHandler)))

	fmt.Println("Printer middleware running on 0.0.0.0:3000")
	log.Fatal(http.ListenAndServe("0.0.0.0:3000", nil))
}

// loadEnv locates a .env file and loads its KEY=VALUE lines into the process
// environment, so settings such as POS_PRINTER_ALLOWED_ORIGINS can be
// configured alongside the binary. It searches next to the executable first
// and then the current working directory, so double-click launches, shortcuts
// and services (whose working directory may differ from the .exe location) all
// find the file.
//
// Existing environment variables are never overwritten: a real env var
// (export/set, a service manager, docker) always wins over the file. Blank
// lines, `#` comments and malformed lines are ignored.
func loadEnv() (string, bool) {
	for _, dir := range envDirs() {
		path := filepath.Join(dir, ".env")
		if loadEnvFile(path) {
			return path, true
		}
	}
	return "", false
}

// envDirs returns the directories in which .env is looked up, de-duplicated.
func envDirs() []string {
	var dirs []string
	if exe, err := os.Executable(); err == nil {
		dirs = append(dirs, filepath.Dir(exe))
	}
	if wd, err := os.Getwd(); err == nil {
		dirs = append(dirs, wd)
	}

	var out []string
	seen := map[string]bool{}
	for _, d := range dirs {
		if d == "" || seen[d] {
			continue
		}
		seen[d] = true
		out = append(out, d)
	}
	return out
}

func loadEnvFile(path string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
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
	return true
}
