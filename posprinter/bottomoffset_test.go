package posprinter

import (
	"bytes"
	"testing"
)

func mustApplyBottom(t *testing.T, data []byte, offset int) []byte {
	t.Helper()
	out, err := applyBottomOffset(data, offset)
	if err != nil {
		t.Fatalf("applyBottomOffset(%q, %d): unexpected error: %v", data, offset, err)
	}
	return out
}

func TestApplyBottomOffsetZeroIsPassthrough(t *testing.T) {
	data := []byte("FOOTER\n\n\x1B\x69")
	if out := mustApplyBottom(t, data, 0); !bytes.Equal(out, data) {
		t.Fatalf("offset 0 changed payload: got %v, want %v", out, data)
	}
}

func TestApplyBottomOffsetPositiveFeedsBeforeCut(t *testing.T) {
	// Web payload: footer line, blank line, then ESC i (cut).
	data := []byte("Terima Kasih\n\n\x1B\x69")

	want := append([]byte("Terima Kasih\n\n"), 0x1B, 'd', 3, 0x1B, 'i')
	if out := mustApplyBottom(t, data, 3); !bytes.Equal(out, want) {
		t.Fatalf("got %q, want %q", out, want)
	}
}

func TestApplyBottomOffsetPositiveAnchorsAtLastCut(t *testing.T) {
	// Only the final cut command is anchored; earlier bytes stay untouched.
	data := []byte("A\n\x1B\x69B\n\x1B\x69")

	want := append([]byte("A\n\x1B\x69B\n"), 0x1B, 'd', 2, 0x1B, 'i')
	if out := mustApplyBottom(t, data, 2); !bytes.Equal(out, want) {
		t.Fatalf("got %q, want %q", out, want)
	}
}

func TestApplyBottomOffsetSupportsGSVCut(t *testing.T) {
	data := []byte{'F', 'O', 'O', '\n', 0x1D, 'V', 0x00}

	want := append([]byte{'F', 'O', 'O', '\n'}, 0x1B, 'd', 1, 0x1D, 'V', 0x00)
	if out := mustApplyBottom(t, data, 1); !bytes.Equal(out, want) {
		t.Fatalf("got %q, want %q", out, want)
	}
}

func TestApplyBottomOffsetNegativeStripsTrailingBlanksBeforeCut(t *testing.T) {
	data := []byte("FOOTER\n\n\n\x1B\x69")

	want := []byte("FOOTER\n\x1B\x69")
	if out := mustApplyBottom(t, data, -2); !bytes.Equal(out, want) {
		t.Fatalf("got %q, want %q", out, want)
	}
}

func TestApplyBottomOffsetNegativeClampsAtContent(t *testing.T) {
	data := []byte("\n\nHELLO\n\x1B\x69")

	want := []byte("\n\nHELLO\x1B\x69")
	if out := mustApplyBottom(t, data, -5); !bytes.Equal(out, want) {
		t.Fatalf("got %q, want %q", out, want)
	}
}

func TestApplyBottomOffsetWithoutCutFails(t *testing.T) {
	if _, err := applyBottomOffset([]byte("FOOTER\n"), 2); err == nil {
		t.Fatal("expected error when payload has no cut command, got nil")
	}
}

func TestValidateBottomOffsetRange(t *testing.T) {
	for _, offset := range []int{-20, -1, 0, 1, 20} {
		if err := validateBottomOffset(offset); err != nil {
			t.Fatalf("validateBottomOffset(%d): unexpected error %v", offset, err)
		}
	}
	for _, offset := range []int{-21, 21, 100} {
		if err := validateBottomOffset(offset); err == nil {
			t.Fatalf("validateBottomOffset(%d): expected error, got nil", offset)
		}
	}
}

func TestParseBottomOffsetParam(t *testing.T) {
	tests := []struct {
		in      string
		want    int
		wantErr bool
	}{
		{"", 0, false},
		{"0", 0, false},
		{"3", 3, false},
		{"-2", -2, false},
		{"abc", 0, true},
		{"21", 0, true},
		{"-21", 0, true},
	}
	for _, tc := range tests {
		got, err := parseBottomOffsetParam(tc.in)
		if tc.wantErr {
			if err == nil {
				t.Fatalf("parseBottomOffsetParam(%q): expected error, got %d", tc.in, got)
			}
			continue
		}
		if err != nil {
			t.Fatalf("parseBottomOffsetParam(%q): unexpected error %v", tc.in, err)
		}
		if got != tc.want {
			t.Fatalf("parseBottomOffsetParam(%q): got %d, want %d", tc.in, got, tc.want)
		}
	}
}
