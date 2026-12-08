package posprinter

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
)

// PrintImageRequest is the structured screenshot print payload sent by the
// web client. The client captures a rendered receipt element with
// html2canvas and posts the PNG (base64) here; the server thresholds it and
// emits ESC/POS raster commands (GS v 0). No ESC/POS bytes travel from the
// browser — the only place raw bytes exist is inside this server.
type PrintImageRequest struct {
	PrinterName string `json:"printerName"`
	// ImageBase64 is a PNG (preferred) or JPEG screenshot of the receipt.
	ImageBase64 string `json:"image"`
	// Threshold is the luminance cutoff (0..255); 0 defaults to 180.
	Threshold int `json:"threshold,omitempty"`
	// PaperSize selects the print-head width the screenshot is downscaled
	// to: "58mm" (384 dots) or "80mm" (576 dots, default).
	PaperSize string `json:"paperSize,omitempty"`
	// TopOffset feeds extra lines before the image (calibration). Range -50..50.
	TopOffset int `json:"topOffset,omitempty"`
	// BottomOffset feeds extra lines after the image, before the cut. Range -20..20.
	BottomOffset int `json:"bottomOffset,omitempty"`
	// Density selects the head-heating preset: "" / "normal" (printer
	// default), "light", or "lighter". See print_density.go.
	Density string `json:"density,omitempty"`
}

// PrintImageHandler handles POST /print-image.
func PrintImageHandler(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(r.Body)
	if err != nil {
		http.Error(w, "Failed to read request body", http.StatusBadRequest)
		return
	}

	var req PrintImageRequest
	if err := json.Unmarshal(body, &req); err != nil {
		http.Error(w, "Invalid JSON", http.StatusBadRequest)
		return
	}

	if req.PrinterName == "" {
		http.Error(w, "printerName required", http.StatusBadRequest)
		return
	}
	if req.ImageBase64 == "" {
		http.Error(w, "image required", http.StatusBadRequest)
		return
	}
	if req.Threshold < 0 || req.Threshold > 255 {
		http.Error(w, "threshold out of range [0, 255]", http.StatusBadRequest)
		return
	}
	density, ok := ParsePrintDensity(req.Density)
	if !ok {
		http.Error(w, "density must be one of normal, light, lighter", http.StatusBadRequest)
		return
	}
	if err := validateTopOffset(req.TopOffset); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if err := validateBottomOffset(req.BottomOffset); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	raw, err := base64.StdEncoding.DecodeString(req.ImageBase64)
	if err != nil {
		http.Error(w, "Invalid base64 image", http.StatusBadRequest)
		return
	}
	if len(raw) == 0 {
		http.Error(w, "image required", http.StatusBadRequest)
		return
	}

	escpos, err := ImageToRasterESCPos(raw, uint8(req.Threshold), req.PaperSize, density)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	fmt.Printf("print-image: %d image bytes -> %d escpos bytes (printer=%s threshold=%d density=%s topOffset=%d bottomOffset=%d)\n",
		len(raw), len(escpos), req.PrinterName, req.Threshold, density, req.TopOffset, req.BottomOffset)

	escpos, err = applyTopOffset(escpos, req.TopOffset)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	escpos, err = applyBottomOffset(escpos, req.BottomOffset)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	if err := PrintRaw(req.PrinterName, escpos); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.Write([]byte(`{"success":true}`))
}
