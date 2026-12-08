package posprinter

import (
	"errors"
	"fmt"
)

// maxBottomOffsetLines bounds bottomOffset so a client cannot waste paper
// with an absurd pre-cut feed, nor strip an absurd amount of trailing blank
// lines after the last content.
const maxBottomOffsetLines = 20

var errNoCutCommand = errors.New("escpos has no cut command (ESC i / GS V) to anchor bottomOffset")

// validateBottomOffset reports whether offset is within the accepted range
// (in lines). 0 is always valid and means "pass payload through unchanged".
func validateBottomOffset(offset int) error {
	if offset < -maxBottomOffsetLines || offset > maxBottomOffsetLines {
		return fmt.Errorf("bottomOffset out of range [%d, %d] lines", -maxBottomOffsetLines, maxBottomOffsetLines)
	}
	return nil
}

// parseBottomOffsetParam parses the ?bottomOffset= query value used by
// TestHandler. An empty value means 0.
func parseBottomOffsetParam(v string) (int, error) {
	if v == "" {
		return 0, nil
	}
	offset, err := parseIntParam(v)
	if err != nil {
		return 0, fmt.Errorf("invalid bottomOffset %q: must be an integer number of lines", v)
	}
	if err := validateBottomOffset(offset); err != nil {
		return 0, err
	}
	return offset, nil
}

// findCutCommandStart returns the start index of the last cut command in
// data — ESC i (full cut) or GS V n (cut variants) — or -1 when the payload
// contains none. Scanning is deliberately simple: a stray ESC i inside
// printed text is not valid ESC/POS content anyway, so the worst case is a
// feed inserted at a harmless spot.
func findCutCommandStart(data []byte) int {
	last := -1
	for i := 0; i+1 < len(data); i++ {
		if data[i] == escByte && data[i+1] == 'i' {
			last = i
		}
		if data[i] == gsByte && data[i+1] == 'V' && i+2 < len(data) {
			last = i
		}
	}
	return last
}

// applyBottomOffset adjusts the blank space at the bottom of an ESC/POS
// payload, anchored at the cut command (ESC i / GS V):
//
//	offset == 0: payload is returned unchanged (byte-identical passthrough).
//	offset  > 0: feed `offset` extra lines (ESC d) immediately before the
//	             cut, so the last printed line (e.g. the thank-you footer)
//	             clears the cutter instead of being clipped by it.
//	offset  < 0: drop up to |offset| trailing blank lines (LF / CR / CRLF)
//	             immediately before the cut. Stripping never crosses the
//	             last non-blank byte before the cut, so content is safe.
//
// When the payload has no cut command, a non-zero offset is an error rather
// than a silent no-op, because the anchor the caller asked for does not
// exist. Callers must validate the range with validateBottomOffset first.
func applyBottomOffset(data []byte, offset int) ([]byte, error) {
	if offset == 0 || len(data) == 0 {
		return data, nil
	}

	cutIdx := findCutCommandStart(data)
	if cutIdx < 0 {
		return nil, errNoCutCommand
	}

	if offset > 0 {
		out := make([]byte, 0, len(data)+3)
		out = append(out, data[:cutIdx]...)
		out = append(out, feedLinesCommand(offset)...)
		out = append(out, data[cutIdx:]...)
		return out, nil
	}

	// offset < 0: drop up to |offset| trailing blank lines before the cut.
	before := data[:cutIdx]
	n := -offset
	end := len(before)
	for end > 0 && n > 0 {
		b := before[end-1]
		if b == crByte {
			end--
			if end > 0 && before[end-1] == lfByte {
				end--
			}
			n--
			continue
		}
		if b == lfByte {
			end--
			n--
			continue
		}
		break
	}

	out := make([]byte, 0, len(data))
	out = append(out, before[:end]...)
	out = append(out, data[cutIdx:]...)
	return out, nil
}
