package posprinter

import (
	"errors"
	"fmt"
	"strconv"
)

// maxTopOffsetLines bounds topOffset so a client cannot waste paper with an
// absurd feed, nor strip an absurd amount of leading blank lines.
const maxTopOffsetLines = 50

const (
	escByte = 0x1B // ESC
	gsByte  = 0x1D // GS
	lfByte  = 0x0A // LF
	crByte  = 0x0D // CR
)

// validateTopOffset reports whether offset is within the accepted range
// (in lines). 0 is always valid and means "pass payload through unchanged".
func validateTopOffset(offset int) error {
	if offset < -maxTopOffsetLines || offset > maxTopOffsetLines {
		return fmt.Errorf("topOffset out of range [%d, %d] lines", -maxTopOffsetLines, maxTopOffsetLines)
	}
	return nil
}

// parseTopOffsetParam parses the ?topOffset= query value used by TestHandler.
// An empty value means 0.
func parseTopOffsetParam(v string) (int, error) {
	if v == "" {
		return 0, nil
	}
	offset, err := parseIntParam(v)
	if err != nil {
		return 0, fmt.Errorf("invalid topOffset %q: must be an integer number of lines", v)
	}
	if err := validateTopOffset(offset); err != nil {
		return 0, err
	}
	return offset, nil
}

// parseIntParam is a small shared helper for the ?topOffset=/ ?bottomOffset=
// query parameters.
func parseIntParam(v string) (int, error) {
	return strconv.Atoi(v)
}

// applyTopOffset adjusts the blank space at the top of an ESC/POS payload.
//
//	offset == 0: payload is returned unchanged (byte-identical passthrough).
//	offset  > 0: feed `offset` extra lines at the start of the content,
//	             emitted as ESC d n ("print and feed n lines").
//	offset  < 0: drop up to |offset| leading blank lines (LF / CR / CRLF)
//	             from the start of the content. Stripping stops at the
//	             first non-blank byte, so content is never truncated.
//
// The feed/strip point is after the leading ESC/POS prefix sequences
// recognised by escPosPrefixLen (e.g. ESC @, ESC a n), so initialisation and
// alignment commands stay before the first printed line. Callers must
// validate the range with validateTopOffset first.
func applyTopOffset(data []byte, offset int) ([]byte, error) {
	if offset == 0 || len(data) == 0 {
		return data, nil
	}

	prefix := escPosPrefixLen(data)

	if offset > 0 {
		out := make([]byte, 0, len(data)+3)
		out = append(out, data[:prefix]...)
		out = append(out, feedLinesCommand(offset)...)
		out = append(out, data[prefix:]...)
		return out, nil
	}

	// offset < 0: drop up to |offset| leading blank lines from the content.
	rest := data[prefix:]
	i := blankLineEnd(rest, -offset)
	if i >= len(rest) {
		return nil, errors.New("escpos has no content left after applying topOffset")
	}

	out := make([]byte, 0, len(data))
	out = append(out, data[:prefix]...)
	out = append(out, rest[i:]...)
	return out, nil
}

// blankLineEnd returns the index in data just past up to n leading blank
// lines (LF, CR, or CRLF each counting as one line).
func blankLineEnd(data []byte, n int) int {
	i := 0
	for i < len(data) && n > 0 {
		switch data[i] {
		case crByte:
			i++
			if i < len(data) && data[i] == lfByte {
				i++
			}
			n--
		case lfByte:
			i++
			n--
		default:
			return i
		}
	}
	return i
}

// feedLinesCommand builds ESC d n sequences ("print and feed n lines"),
// chunked to the single-byte parameter range of the command.
func feedLinesCommand(lines int) []byte {
	var out []byte
	for lines > 0 {
		n := lines
		if n > 255 {
			n = 255
		}
		out = append(out, escByte, 'd', byte(n))
		lines -= n
	}
	return out
}

// escPosPrefixLen returns the length of the recognised ESC/POS setup
// sequences at the start of data (initialise, alignment, print mode, line
// spacing, character size, ...). Only fixed-length sequences from this
// whitelist are skipped, so a parameter byte that happens to equal LF/CR is
// never mistaken for a blank line. Scanning stops at the first sequence
// that is not recognised: the rest is treated as content and never moved or
// deleted.
func escPosPrefixLen(data []byte) int {
	i := 0
	for i < len(data) {
		if data[i] == escByte && i+1 < len(data) {
			switch data[i+1] {
			case '@', '2': // ESC @ init, ESC 2 default line spacing: no parameter
				i += 2
				continue
			case 'a', '!', 'E', 'G', '-', 'M', 'J', 'd', 'e', 't', 'r', '3', ' ':
				// One-parameter sequences: ESC a, ESC !, ESC E, ESC G,
				// ESC -, ESC M, ESC J, ESC d, ESC e, ESC t, ESC r,
				// ESC 3, ESC SP.
				if i+2 >= len(data) {
					return i
				}
				i += 3
				continue
			case 'c': // ESC c 3|4|5 n: paper sensor setup
				if i+3 >= len(data) || (data[i+2] != 3 && data[i+2] != 4 && data[i+2] != 5) {
					return i
				}
				i += 4
				continue
			}
			return i
		}
		if data[i] == gsByte && i+1 < len(data) {
			switch data[i+1] {
			case '!', 'B': // GS ! character size, GS B reverse printing: one parameter
				if i+2 >= len(data) {
					return i
				}
				i += 3
				continue
			case 'P': // GS P horizontal/vertical motion units: two parameters
				if i+3 >= len(data) {
					return i
				}
				i += 4
				continue
			}
			return i
		}
		return i
	}
	return i
}
