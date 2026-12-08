package posprinter

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func tinyPNGBase64(t *testing.T) string {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 8, 1))
	for x := 0; x < 8; x++ {
		img.Set(x, 0, color.RGBA{255, 255, 255, 255})
	}
	img.Set(0, 0, color.RGBA{0, 0, 0, 255})

	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("png.Encode: %v", err)
	}
	return base64.StdEncoding.EncodeToString(buf.Bytes())
}

func postPrintImage(t *testing.T, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/print-image", strings.NewReader(body))
	rec := httptest.NewRecorder()
	PrintImageHandler(rec, req)
	return rec
}

func TestPrintImageHandlerRejectsMissingPrinter(t *testing.T) {
	body := `{"image":"` + tinyPNGBase64(t) + `"}`
	if rec := postPrintImage(t, body); rec.Code != http.StatusBadRequest {
		t.Fatalf("missing printerName: got %d (%s), want 400", rec.Code, rec.Body.String())
	}
}

func TestPrintImageHandlerRejectsMissingImage(t *testing.T) {
	body := `{"printerName":"POS-80"}`
	if rec := postPrintImage(t, body); rec.Code != http.StatusBadRequest {
		t.Fatalf("missing image: got %d (%s), want 400", rec.Code, rec.Body.String())
	}
}

func TestPrintImageHandlerRejectsBadBase64(t *testing.T) {
	body := `{"printerName":"POS-80","image":"!!!not-base64!!!"}`
	if rec := postPrintImage(t, body); rec.Code != http.StatusBadRequest {
		t.Fatalf("bad base64: got %d (%s), want 400", rec.Code, rec.Body.String())
	}
}

func TestPrintImageHandlerRejectsGarbageImage(t *testing.T) {
	b64 := base64.StdEncoding.EncodeToString([]byte("definitely not an image"))
	body := `{"printerName":"POS-80","image":"` + b64 + `"}`
	if rec := postPrintImage(t, body); rec.Code != http.StatusBadRequest {
		t.Fatalf("garbage image: got %d (%s), want 400", rec.Code, rec.Body.String())
	}
}

func TestPrintImageHandlerRejectsOutOfRangeThreshold(t *testing.T) {
	body := `{"printerName":"POS-80","image":"` + tinyPNGBase64(t) + `","threshold":999}`
	if rec := postPrintImage(t, body); rec.Code != http.StatusBadRequest {
		t.Fatalf("threshold=999: got %d (%s), want 400", rec.Code, rec.Body.String())
	}
}

func TestPrintImageHandlerRejectsOutOfRangeOffsets(t *testing.T) {
	img := tinyPNGBase64(t)

	body := `{"printerName":"POS-80","image":"` + img + `","topOffset":99}`
	if rec := postPrintImage(t, body); rec.Code != http.StatusBadRequest {
		t.Fatalf("topOffset=99: got %d (%s), want 400", rec.Code, rec.Body.String())
	}

	body = `{"printerName":"POS-80","image":"` + img + `","bottomOffset":21}`
	if rec := postPrintImage(t, body); rec.Code != http.StatusBadRequest {
		t.Fatalf("bottomOffset=21: got %d (%s), want 400", rec.Code, rec.Body.String())
	}
}

func TestPrintImageHandlerRejectsUnknownDensity(t *testing.T) {
	body := `{"printerName":"POS-80","image":"` + tinyPNGBase64(t) + `","density":"extra-bold"}`
	if rec := postPrintImage(t, body); rec.Code != http.StatusBadRequest {
		t.Fatalf("density=extra-bold: got %d (%s), want 400", rec.Code, rec.Body.String())
	}
}
