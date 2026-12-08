package posprinter

import (
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// These cases are rejected before PrintRaw is reached, so they need no
// real printer and pass on every platform.

func postPrint(t *testing.T, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/print", strings.NewReader(body))
	rec := httptest.NewRecorder()
	PrintHandler(rec, req)
	return rec
}

func TestPrintHandlerRejectsOutOfRangeTopOffset(t *testing.T) {
	escpos := base64.StdEncoding.EncodeToString([]byte{0x1B, 0x40, 'H', 'I'})
	body := `{"printerName":"POS-80","escpos":"` + escpos + `","topOffset":99}`
	if rec := postPrint(t, body); rec.Code != http.StatusBadRequest {
		t.Fatalf("topOffset=99: got status %d (%s), want 400", rec.Code, rec.Body.String())
	}
}

func TestPrintHandlerRejectsOutOfRangeBottomOffset(t *testing.T) {
	escpos := base64.StdEncoding.EncodeToString([]byte{0x1B, 0x40, 'H', 'I', 0x1B, 'i'})
	body := `{"printerName":"POS-80","escpos":"` + escpos + `","bottomOffset":21}`
	if rec := postPrint(t, body); rec.Code != http.StatusBadRequest {
		t.Fatalf("bottomOffset=21: got status %d (%s), want 400", rec.Code, rec.Body.String())
	}
}

func TestPrintHandlerRejectsBottomOffsetWithoutCut(t *testing.T) {
	escpos := base64.StdEncoding.EncodeToString([]byte("FOOTER\n"))
	body := `{"printerName":"POS-80","escpos":"` + escpos + `","bottomOffset":2}`
	if rec := postPrint(t, body); rec.Code != http.StatusBadRequest {
		t.Fatalf("bottomOffset without cut: got status %d (%s), want 400", rec.Code, rec.Body.String())
	}
}

func TestPrintHandlerRejectsEmptyEscpos(t *testing.T) {
	body := `{"printerName":"POS-80","escpos":""}`
	if rec := postPrint(t, body); rec.Code != http.StatusBadRequest {
		t.Fatalf("empty escpos: got status %d (%s), want 400", rec.Code, rec.Body.String())
	}
}

func TestPrintHandlerRejectsOffsetStrippingWholePayload(t *testing.T) {
	escpos := base64.StdEncoding.EncodeToString([]byte{0x1B, 0x40, '\n', '\n'})
	body := `{"printerName":"POS-80","escpos":"` + escpos + `","topOffset":-2}`
	if rec := postPrint(t, body); rec.Code != http.StatusBadRequest {
		t.Fatalf("offset strips all content: got status %d (%s), want 400", rec.Code, rec.Body.String())
	}
}

func TestTestHandlerRejectsInvalidTopOffsetParam(t *testing.T) {
	for _, q := range []string{"topOffset=abc", "topOffset=51", "topOffset=-51"} {
		req := httptest.NewRequest(http.MethodGet, "/test?printerName=POS-80&"+q, nil)
		rec := httptest.NewRecorder()
		TestHandler(rec, req)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("%s: got status %d (%s), want 400", q, rec.Code, rec.Body.String())
		}
	}
}

func TestTestHandlerRejectsInvalidBottomOffsetParam(t *testing.T) {
	for _, q := range []string{"bottomOffset=abc", "bottomOffset=21", "bottomOffset=-21"} {
		req := httptest.NewRequest(http.MethodGet, "/test?printerName=POS-80&"+q, nil)
		rec := httptest.NewRecorder()
		TestHandler(rec, req)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("%s: got status %d (%s), want 400", q, rec.Code, rec.Body.String())
		}
	}
}
