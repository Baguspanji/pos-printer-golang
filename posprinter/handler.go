package posprinter

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"runtime"
	"time"
)

var serverStartTime = time.Now()

type PrintRequest struct {
	PrinterName  string `json:"printerName"`
	EscposBase64 string `json:"escpos"`
	// TopOffset adjusts blank space at the top of the receipt, in lines:
	// negative strips up to that many leading blank lines (LF/CR) from the
	// payload, positive feeds that many extra lines (ESC d) before the
	// content. 0 (or omitted) passes the payload through unchanged.
	// Valid range: -50..50. See applyTopOffset.
	TopOffset int `json:"topOffset,omitempty"`
	// BottomOffset adjusts blank space at the bottom of the receipt, in
	// lines, anchored at the cut command: positive feeds extra lines before
	// the cut so the footer is not clipped, negative strips trailing blank
	// lines before the cut. 0 (or omitted) passes the payload through
	// unchanged. Valid range: -20..20. See applyBottomOffset.
	BottomOffset int `json:"bottomOffset,omitempty"`
}

type HealthResponse struct {
	Status        string `json:"status"`
	Uptime        string `json:"uptime"`
	Platform      string `json:"platform"`
	PrintersCount int    `json:"printersCount"`
	ServerTime    string `json:"serverTime"`
}

// PrintHandler handles HTTP requests for printing
func PrintHandler(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)

	var req PrintRequest
	if err := json.Unmarshal(body, &req); err != nil {
		http.Error(w, "Invalid JSON", 400)
		return
	}

	if req.PrinterName == "" {
		http.Error(w, "printerName required", 400)
		return
	}

	if err := validateTopOffset(req.TopOffset); err != nil {
		http.Error(w, err.Error(), 400)
		return
	}

	if err := validateBottomOffset(req.BottomOffset); err != nil {
		http.Error(w, err.Error(), 400)
		return
	}

	// debug: print raw base64 string
	fmt.Println("Base64 input:", req.EscposBase64)

	raw, err := base64.StdEncoding.DecodeString(req.EscposBase64)
	if err != nil {
		http.Error(w, "Invalid base64", 400)
		return
	}

	if len(raw) == 0 {
		http.Error(w, "escpos required", 400)
		return
	}

	raw, err = applyTopOffset(raw, req.TopOffset)
	if err != nil {
		http.Error(w, err.Error(), 400)
		return
	}

	raw, err = applyBottomOffset(raw, req.BottomOffset)
	if err != nil {
		http.Error(w, err.Error(), 400)
		return
	}

	err = PrintRaw(req.PrinterName, raw)
	if err != nil {
		http.Error(w, err.Error(), 500)
		return
	}

	w.Write([]byte(`{"success":true}`))
}

// PrintersHandler handles HTTP requests to list available printers
func PrintersHandler(w http.ResponseWriter, r *http.Request) {
	printers, err := ListPrinters()
	if err != nil {
		http.Error(w, err.Error(), 500)
		return
	}

	resp, _ := json.Marshal(printers)
	w.Header().Set("Content-Type", "application/json")
	w.Write(resp)
}

// TestHandler handles GET /test for testing printer printing
func TestHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	// Get printer name from query parameter
	printerName := r.URL.Query().Get("printerName")
	if printerName == "" {
		http.Error(w, "printerName required", http.StatusBadRequest)
		return
	}

	topOffset, err := parseTopOffsetParam(r.URL.Query().Get("topOffset"))
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	bottomOffset, err := parseBottomOffsetParam(r.URL.Query().Get("bottomOffset"))
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	testContent := []byte{0x1B, 0x40} // Initialize printer

	// Center header
	testContent = append(testContent, 0x1B, 0x61, 0x01) // Center align
	testContent = append(testContent, []byte("Toko Wijaya\n")...)
	testContent = append(testContent, []byte("Jl. Widorowati, Surakarta\n")...)

	// Reset to left for body
	testContent = append(testContent, 0x1B, 0x61, 0x00) // Left align
	testContent = append(testContent, []byte("================================\n")...)
	testContent = append(testContent, []byte("TRX-00001 Kasir : Kasir-1\n")...)
	// ... rest of receipt ...

	// Center footer
	testContent = append(testContent, 0x1B, 0x61, 0x01) // Center align
	testContent = append(testContent, []byte("Terima Kasih sudah belanja!\n")...)

	// Reset and close
	testContent = append(testContent, 0x1B, 0x61, 0x00) // Reset to left
	testContent = append(testContent, 0x0A, 0x0A, 0x0A) // Line feeds
	testContent = append(testContent, 0x1B, 0x69)       // Cut

	testContent, err = applyTopOffset(testContent, topOffset)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	testContent, err = applyBottomOffset(testContent, bottomOffset)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	err = PrintRaw(printerName, testContent)
	if err != nil {
		http.Error(w, err.Error(), 500)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.Write([]byte(`{"status":"ok","message":"Test print sent to printer"}`))
}

// HealthHandler handles GET /health for server health checks
func HealthHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	// Calculate uptime
	uptime := time.Since(serverStartTime)
	uptimeStr := uptime.Round(time.Second).String()

	// Get printer count
	printers, err := ListPrinters()
	printerCount := 0
	if err == nil {
		printerCount = len(printers)
	}

	// Build health response
	health := HealthResponse{
		Status:        "healthy",
		Uptime:        uptimeStr,
		Platform:      runtime.GOOS + "/" + runtime.GOARCH,
		PrintersCount: printerCount,
		ServerTime:    time.Now().Format(time.RFC3339),
	}

	w.Header().Set("Content-Type", "application/json")
	resp, _ := json.Marshal(health)
	w.Write(resp)
}
