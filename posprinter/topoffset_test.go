package posprinter

import (
	"bytes"
	"testing"
)

func mustApply(t *testing.T, data []byte, offset int) []byte {
	t.Helper()
	out, err := applyTopOffset(data, offset)
	if err != nil {
		t.Fatalf("applyTopOffset(%q, %d): unexpected error: %v", data, offset, err)
	}
	return out
}

func TestApplyTopOffsetZeroIsPassthrough(t *testing.T) {
	data := []byte{0x1B, 0x40, '\n', '\n', 'H', 'I'}
	if out := mustApply(t, data, 0); !bytes.Equal(out, data) {
		t.Fatalf("offset 0 changed payload: got %v, want %v", out, data)
	}
	if out := mustApply(t, nil, 0); len(out) != 0 {
		t.Fatalf("offset 0 on empty payload: got %v, want empty", out)
	}
}

func TestApplyTopOffsetPositiveFeedsLines(t *testing.T) {
	tests := []struct {
		name   string
		data   []byte
		offset int
		want   []byte
	}{
		{
			name:   "no prefix inserts at byte 0",
			data:   []byte("\nHELLO"),
			offset: 2,
			want:   append([]byte{0x1B, 'd', 2}, []byte("\nHELLO")...),
		},
		{
			name:   "inserted after ESC @ init",
			data:   append([]byte{0x1B, 0x40}, []byte("HELLO")...),
			offset: 3,
			want:   append([]byte{0x1B, 0x40, 0x1B, 'd', 3}, []byte("HELLO")...),
		},
		{
			name:   "inserted after init and alignment",
			data:   append([]byte{0x1B, 0x40, 0x1B, 'a', 1}, []byte("HELLO")...),
			offset: 1,
			want:   append([]byte{0x1B, 0x40, 0x1B, 'a', 1, 0x1B, 'd', 1}, []byte("HELLO")...),
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if out := mustApply(t, tc.data, tc.offset); !bytes.Equal(out, tc.want) {
				t.Fatalf("got %v, want %v", out, tc.want)
			}
		})
	}
}

func TestApplyTopOffsetNegativeStripsLeadingBlankLines(t *testing.T) {
	tests := []struct {
		name   string
		data   []byte
		offset int
		want   []byte
	}{
		{
			name:   "strips LF lines after init",
			data:   append([]byte{0x1B, 0x40}, []byte("\n\n\nHELLO")...),
			offset: -2,
			want:   append([]byte{0x1B, 0x40}, []byte("\nHELLO")...),
		},
		{
			name:   "CRLF counts as one line",
			data:   []byte("\r\n\r\nHELLO"),
			offset: -1,
			want:   []byte("\r\nHELLO"),
		},
		{
			name:   "strips after init and alignment",
			data:   append([]byte{0x1B, 0x40, 0x1B, 'a', 1}, []byte("\n\nHELLO")...),
			offset: -1,
			want:   append([]byte{0x1B, 0x40, 0x1B, 'a', 1}, []byte("\nHELLO")...),
		},
		{
			name:   "more offset than blank lines clamps to content",
			data:   []byte("\nHELLO"),
			offset: -5,
			want:   []byte("HELLO"),
		},
		{
			name:   "no leading blanks leaves payload unchanged",
			data:   []byte("HELLO\n\nWORLD"),
			offset: -3,
			want:   []byte("HELLO\n\nWORLD"),
		},
		{
			name:   "blank lines in the middle are untouched",
			data:   []byte{0x1B, 0x40, 'A', '\n', '\n', 'B'},
			offset: -2,
			want:   []byte{0x1B, 0x40, 'A', '\n', '\n', 'B'},
		},
		{
			// ESC d 10: the parameter byte 0x0A must not be read as a
			// blank line. The client's own feed is preserved and there
			// is nothing to strip before "HELLO".
			name:   "LF-valued parameter byte is not a blank line",
			data:   append([]byte{0x1B, 0x40, 0x1B, 'd', 10}, []byte("HELLO")...),
			offset: -1,
			want:   append([]byte{0x1B, 0x40, 0x1B, 'd', 10}, []byte("HELLO")...),
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if out := mustApply(t, tc.data, tc.offset); !bytes.Equal(out, tc.want) {
				t.Fatalf("got %q, want %q", out, tc.want)
			}
		})
	}
}

// Regression: payload from the web escposGenerator (58mm/80mm) starts with
// ESC @ followed immediately by content — no leading blank lines. Applying a
// negative topOffset (e.g. a saved -2 setting from before the generator fix)
// must leave the content intact instead of eating real receipt lines.
func TestApplyTopOffsetNegativeOnWebPayloadKeepsContent(t *testing.T) {
	// ESC @, ESC a 1 (center), "Cabang Utama / Pusat\n", ESC a 0, separator, item...
	data := []byte{0x1B, '@', 0x1B, 'a', 1}
	data = append(data, []byte("Cabang Utama / Pusat\n")...)
	data = append(data, 0x1B, 'a', 0)
	data = append(data, []byte("--------------------------------\n")...)
	data = append(data, []byte("PADDLE POP TRIC... 2x2.000 4.000\n")...)

	for _, offset := range []int{-1, -2, -5} {
		out := mustApply(t, data, offset)
		if !bytes.Equal(out, data) {
			t.Fatalf("offset %d altered web payload:\ngot  %q\nwant %q", offset, out, data)
		}
	}
}

func TestApplyTopOffsetNegativeStrippingEverythingFails(t *testing.T) {
	data := append([]byte{0x1B, 0x40}, []byte("\n\n")...)
	if _, err := applyTopOffset(data, -2); err == nil {
		t.Fatal("expected error when topOffset strips all content, got nil")
	}
}

func TestFeedLinesCommandChunksAt255(t *testing.T) {
	want := []byte{0x1B, 'd', 255, 0x1B, 'd', 45}
	if out := feedLinesCommand(300); !bytes.Equal(out, want) {
		t.Fatalf("got %v, want %v", out, want)
	}
}

func TestValidateTopOffsetRange(t *testing.T) {
	for _, offset := range []int{-50, -1, 0, 1, 50} {
		if err := validateTopOffset(offset); err != nil {
			t.Fatalf("validateTopOffset(%d): unexpected error %v", offset, err)
		}
	}
	for _, offset := range []int{-51, 51, 1000} {
		if err := validateTopOffset(offset); err == nil {
			t.Fatalf("validateTopOffset(%d): expected error, got nil", offset)
		}
	}
}

func TestParseTopOffsetParam(t *testing.T) {
	tests := []struct {
		in      string
		want    int
		wantErr bool
	}{
		{"", 0, false},
		{"0", 0, false},
		{"-3", -3, false},
		{"50", 50, false},
		{"abc", 0, true},
		{"1.5", 0, true},
		{"51", 0, true},
		{"-51", 0, true},
	}
	for _, tc := range tests {
		got, err := parseTopOffsetParam(tc.in)
		if tc.wantErr {
			if err == nil {
				t.Fatalf("parseTopOffsetParam(%q): expected error, got %d", tc.in, got)
			}
			continue
		}
		if err != nil {
			t.Fatalf("parseTopOffsetParam(%q): unexpected error %v", tc.in, err)
		}
		if got != tc.want {
			t.Fatalf("parseTopOffsetParam(%q): got %d, want %d", tc.in, got, tc.want)
		}
	}
}
