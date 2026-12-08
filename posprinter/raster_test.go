package posprinter

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"testing"
)

func mustEncode(t *testing.T, img *image.Gray, threshold uint8) []byte {
	t.Helper()
	out, err := EncodeRasterESCPos(img, threshold, DensityNormal)
	if err != nil {
		t.Fatalf("EncodeRasterESCPos: unexpected error: %v", err)
	}
	return out
}

func TestEncodeRasterSingleDot(t *testing.T) {
	// 8x1 image, first pixel black, rest white.
	img := image.NewGray(image.Rect(0, 0, 8, 1))
	for x := 0; x < 8; x++ {
		img.SetGray(x, 0, color.Gray{Y: 255})
	}
	img.SetGray(0, 0, color.Gray{Y: 0})

	out := mustEncode(t, img, 128)

	// ESC @ | ESC 3 16 (line spacing = one band) |
	// ESC * 33 nL=8 nH=0 | col0: 0x80 0x00 0x00 (the single dot),
	// cols 1..7: 0x00... | LF | ESC 2 | ESC d 3 | ESC i
	want := []byte{0x1B, '@', 0x1B, '3', 16, 0x1B, '*', 33, 0x08, 0x00, 0x80}
	want = append(want, make([]byte, 23)...) // col0's remaining 2 bytes + 7 columns * 3 bytes
	want = append(want, 0x0A, 0x1B, '2', 0x1B, 'd', 0x03, 0x1B, 'i')
	if !bytes.Equal(out, want) {
		t.Fatalf("got  %v\nwant %v", out, want)
	}
}

func TestEncodeRasterChunking(t *testing.T) {
	// 1x300 all-white image → two GS v 0 chunks (255 + 45 rows).
	img := image.NewGray(image.Rect(0, 0, 1, 300))
	for y := 0; y < 300; y++ {
		img.SetGray(0, y, color.Gray{Y: 255})
	}

	out := mustEncode(t, img, 128)

	// 300 rows at 24-dot bands -> ceil(300/24) = 13 bands, one ESC * each.
	count := 0
	for i := 0; i+1 < len(out); i++ {
		if out[i] == 0x1B && out[i+1] == '*' {
			count++
		}
	}
	if count != 13 {
		t.Fatalf("expected 13 ESC * bands, got %d (len=%d)", count, len(out))
	}
}

func TestEncodeRasterRejectsTooWide(t *testing.T) {
	img := image.NewGray(image.Rect(0, 0, maxRasterWidth+1, 1))
	if _, err := EncodeRasterESCPos(img, 128, DensityNormal); err == nil {
		t.Fatal("expected error for width > maxRasterWidth, got nil")
	}
}

func TestEncodeRasterRejectsTooTall(t *testing.T) {
	img := image.NewGray(image.Rect(0, 0, 8, maxRasterHeight+1))
	if _, err := EncodeRasterESCPos(img, 128, DensityNormal); err == nil {
		t.Fatal("expected error for height > maxRasterHeight, got nil")
	}
}

func TestImageToRasterESCPosFromPNG(t *testing.T) {
	// Build a tiny PNG in memory: 16x2, left half black.
	img := image.NewRGBA(image.Rect(0, 0, 16, 2))
	for y := 0; y < 2; y++ {
		for x := 0; x < 16; x++ {
			c := color.RGBA{255, 255, 255, 255}
			if x < 8 {
				c = color.RGBA{0, 0, 0, 255}
			}
			img.Set(x, y, c)
		}
	}

	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("png.Encode: %v", err)
	}

	out, err := ImageToRasterESCPos(buf.Bytes(), 128, "80mm", DensityNormal)
	if err != nil {
		t.Fatalf("ImageToRasterESCPos: %v", err)
	}

	// Header: ESC @ + ESC 3 16 + ESC * 33 nL=16 nH=0 (one 24-dot band).
	wantPrefix := []byte{0x1B, '@', 0x1B, '3', 16, 0x1B, '*', 33, 0x10, 0x00}
	if !bytes.HasPrefix(out, wantPrefix) {
		t.Fatalf("bad prefix: got %v want %v", out[:len(wantPrefix)], wantPrefix)
	}
	// Column 0 top byte: rows 0..7 of the band. The source image is only
	// 2 rows tall (rows 0..1 black on the left half), so bits 0..1 are set:
	// 11000000 = 0xC0. Column 0 middle byte (rows 8..15) is all white -> 0x00.
	// Data starts after ESC @ (2) + ESC 3 16 (3) + ESC * m nL nH (5) = index 10.
	dataStart := 10
	if out[dataStart] != 0xC0 || out[dataStart+1] != 0x00 {
		t.Fatalf("first column bits: got %02x %02x, want c0 00", out[dataStart], out[dataStart+1])
	}
	// Column 7 is the last black column (left half); column 8 starts the
	// white half (0x00).
	if out[dataStart+7*3] != 0xC0 || out[dataStart+8*3] != 0x00 {
		t.Fatalf("black/white boundary: got %02x %02x, want c0 00",
			out[dataStart+7*3], out[dataStart+8*3])
	}
	// Ends with feed + cut.
	wantSuffix := []byte{0x1B, 'd', 0x03, 0x1B, 'i'}
	if !bytes.HasSuffix(out, wantSuffix) {
		t.Fatalf("bad suffix: got %v want %v", out[len(out)-5:], wantSuffix)
	}
}

func TestDownscaleToWidthBoxAverage(t *testing.T) {
	// 4x1 source: black, white, black, white → downscale to 2 wide:
	// each output pixel averages a 2x1 block: (0+255)/2=127, (0+255)/2=127.
	src := image.NewGray(image.Rect(0, 0, 4, 1))
	vals := []uint8{0, 255, 0, 255}
	for x, v := range vals {
		src.SetGray(x, 0, color.Gray{Y: v})
	}

	dst := downscaleToWidth(src, 2)
	if got := dst.Bounds().Dx(); got != 2 {
		t.Fatalf("width: got %d, want 2", got)
	}
	for x := 0; x < 2; x++ {
		if got := dst.GrayAt(x, 0).Y; got != 127 {
			t.Fatalf("pixel %d: got %d, want 127 (box average)", x, got)
		}
	}

	// Already at/below target width → unchanged.
	same := downscaleToWidth(src, 4)
	if same != src {
		t.Fatal("downscale to same width should return source unchanged")
	}
}

func TestImageToRasterDownscales2xCapture58mm(t *testing.T) {
	// Simulate a scale-2 capture of a 384-wide template: 768x2, left half black.
	img := image.NewRGBA(image.Rect(0, 0, 768, 2))
	for y := 0; y < 2; y++ {
		for x := 0; x < 768; x++ {
			c := color.RGBA{255, 255, 255, 255}
			if x < 384 {
				c = color.RGBA{0, 0, 0, 255}
			}
			img.Set(x, y, c)
		}
	}

	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("png.Encode: %v", err)
	}

	out, err := ImageToRasterESCPos(buf.Bytes(), 0, "58mm", DensityNormal)
	if err != nil {
		t.Fatalf("ImageToRasterESCPos: %v", err)
	}

	// ESC * 33 with n=384 columns (nL=128, nH=1). Height scales with width:
	// 2 rows -> 1 row, padded to one 24-dot band.
	// Header: ESC @ + ESC 3 16 + ESC * 33 xL=128 xH=1.
	wantPrefix := []byte{0x1B, '@', 0x1B, '3', 16, 0x1B, '*', 33, 128, 0x01}
	if !bytes.HasPrefix(out, wantPrefix) {
		t.Fatalf("bad prefix: got %v want %v", out[:len(wantPrefix)], wantPrefix)
	}
	// Left half of the 768px source is black -> columns 0..191 of the
	// 384-dot output are black. The source is 2 rows tall; downscaled by 2
	// it becomes 1 row, so the top byte of a black column is 10000000 = 0x80.
	// Column 191 (last black) top byte is 0x80; column 192 is white -> 0x00.
	dataStart := 10
	if out[dataStart] != 0x80 || out[dataStart+191*3] != 0x80 || out[dataStart+192*3] != 0x00 {
		t.Fatalf("expected boundary at column 192, got %02x %02x %02x",
			out[dataStart], out[dataStart+191*3], out[dataStart+192*3])
	}
}

func TestOtsuThresholdSplitsBimodalImage(t *testing.T) {
	// Half black (0), half white (255): any cutoff in between separates
	// perfectly; Otsu must land inside the valid clamp range.
	img := image.NewGray(image.Rect(0, 0, 16, 2))
	for y := 0; y < 2; y++ {
		for x := 0; x < 16; x++ {
			v := uint8(255)
			if x < 8 {
				v = 0
			}
			img.SetGray(x, y, color.Gray{Y: v})
		}
	}
	got := otsuThreshold(img)
	if got < 140 || got > 220 {
		t.Fatalf("otsuThreshold = %d, want within clamp [140, 220]", got)
	}
}

func TestOtsuThresholdClampsDegenerateImage(t *testing.T) {
	// Single-tone image: no split exists; must fall back inside the clamp.
	img := image.NewGray(image.Rect(0, 0, 4, 4))
	for y := 0; y < 4; y++ {
		for x := 0; x < 4; x++ {
			img.SetGray(x, y, color.Gray{Y: 128})
		}
	}
	got := otsuThreshold(img)
	if got < 140 || got > 220 {
		t.Fatalf("otsuThreshold(single tone) = %d, want within clamp [140, 220]", got)
	}
}

func TestOtsuThresholdPreservesAntiAliasedStroke(t *testing.T) {
	// A 1px gray stroke (value 170) on white: a fixed 180 cutoff would keep
	// it, but strokes at 190+ would vanish. Otsu on this bimodal image must
	// pick a cutoff above the stroke value so the stroke survives.
	img := image.NewGray(image.Rect(0, 0, 16, 4))
	for y := 0; y < 4; y++ {
		for x := 0; x < 16; x++ {
			img.SetGray(x, y, color.Gray{Y: 255})
		}
	}
	for y := 0; y < 4; y++ {
		img.SetGray(5, y, color.Gray{Y: 190})
		img.SetGray(6, y, color.Gray{Y: 190})
	}
	got := otsuThreshold(img)
	if got <= 190 {
		t.Fatalf("otsuThreshold = %d, want > 190 so the gray stroke prints", got)
	}
}

func TestRepairDashedStrokesBridgesVerticalGapsOnly(t *testing.T) {
	// 5x7 bitmap, columns exercise: gap of 1, gap of 2, gap of 3, and a
	// trailing edge gap. Only gaps <= 2 flanked on both sides fill.
	w, h := 5, 7
	src := make([]bool, w*h)
	set := func(x, y int) { src[y*w+x] = true }
	// Column 0: black, gap 1, black -> filled.
	set(0, 0)
	set(0, 2)
	// Column 1: black, gap 2, black -> filled.
	set(1, 0)
	set(1, 3)
	// Column 2: black, gap 3, black -> NOT filled.
	set(2, 0)
	set(2, 4)
	// Column 3: black at bottom only; leading white run is an edge run.
	set(3, 6)
	// Column 4: no black at all.
	out := repairDashedStrokes(src, w, h)
	cases := []struct {
		x, y int
		want bool
	}{
		{0, 1, true},  // bridged gap of 1
		{1, 1, true},  // bridged gap of 2 (upper)
		{1, 2, true},  // bridged gap of 2 (lower)
		{2, 1, false}, // gap of 3 stays open
		{2, 2, false},
		{2, 3, false},
		{3, 0, false}, // edge run untouched
		{4, 3, false}, // all-white column untouched
	}
	for _, c := range cases {
		if got := out[c.y*w+c.x]; got != c.want {
			t.Fatalf("pixel (%d,%d): got %v, want %v", c.x, c.y, got, c.want)
		}
	}
	// Snapshot semantics: source slice must be unchanged.
	if src[1*w+0] {
		t.Fatal("repairDashedStrokes mutated its input")
	}
}

func TestRepairDashedStrokesLeavesTextRowAlone(t *testing.T) {
	// A text-like row: short 2-dot runs (glyph strokes) separated by
	// 2-dot letter gaps. Coverage is 40%, but the mean run is 2 dots,
	// so the separator rule must not fill the letter gaps.
	w, h := 20, 1
	src := make([]bool, w*h)
	for x := 0; x < w; x++ {
		if x%5 < 2 {
			src[x] = true
		}
	}
	out := repairDashedStrokes(src, w, h)
	if !bytes.Equal(boolBytes(out), boolBytes(src)) {
		t.Fatalf("text row was modified: got %v want %v", out, src)
	}
}

func TestRepairDashedStrokesLeavesIsolatedPassingRowAlone(t *testing.T) {
	// A lone row with long runs (8 on, 4 off: 67% coverage, mean run 8)
	// passes the separator coverage/run test on its own, but real rules
	// are 3 dots tall — an isolated row is a text row whose crossbars
	// passed by chance (observed at 24px font, drawing a spurious line
	// through a payment-method row). It must not be completed.
	w, h := 48, 3
	src := make([]bool, w*h)
	for x := 0; x < w; x++ {
		if x%12 < 8 {
			src[w+x] = true // middle row only
		}
	}
	out := repairDashedStrokes(src, w, h)
	if !bytes.Equal(boolBytes(out), boolBytes(src)) {
		t.Fatalf("isolated passing row was modified:\n got %v\nwant %v", boolBytes(out), boolBytes(src))
	}
}

func boolBytes(b []bool) []byte {
	out := make([]byte, len(b))
	for i, v := range b {
		if v {
			out[i] = 1
		}
	}
	return out
}

func TestEncodeRasterCompletesDashedSeparator(t *testing.T) {
	// 64x3 image: a 3-dot-tall dashed separator bar (12 on, 4 off in
	// every row, like a real rule broken by thresholding). The encoder
	// must emit each row as a solid line from the first to the last
	// black dot of that row, without extending past either end.
	img := image.NewGray(image.Rect(0, 0, 64, 3))
	for y := 0; y < 3; y++ {
		for x := 0; x < 64; x++ {
			img.SetGray(x, y, color.Gray{Y: 255})
		}
	}
	for y := 0; y < 3; y++ {
		for x := 0; x < 64; x++ {
			if x%16 < 12 {
				img.SetGray(x, y, color.Gray{Y: 0})
			}
		}
	}

	out := mustEncode(t, img, 128)

	// One band: header 10 bytes (ESC @, ESC 3 16, ESC * m nL nH), then
	// per column 3 bytes; byte 0 packs rows 0-7, so the three bar rows
	// set bits 7,6,5 -> 0xE0, and bytes 1-2 (rows 8-23) stay white.
	// Last black source dot is x=59 (48..59 dash); x=60..63 are the
	// trailing edge gap and stay white.
	dataStart := 10
	for x := 0; x <= 59; x++ {
		if got := out[dataStart+x*3]; got != 0xE0 {
			t.Fatalf("column %d byte 0: got %02x, want E0 (solid separator)", x, got)
		}
		if got := out[dataStart+x*3+1]; got != 0x00 {
			t.Fatalf("column %d byte 1: got %02x, want 00", x, got)
		}
		if got := out[dataStart+x*3+2]; got != 0x00 {
			t.Fatalf("column %d byte 2: got %02x, want 00", x, got)
		}
	}
	for b := 0; b < 3; b++ {
		if got := out[dataStart+60*3+b]; got != 0x00 {
			t.Fatalf("column 60 byte %d: got %02x, want 00 (past last black dot)", b, got)
		}
	}
}

func TestImageToRasterRejectsGarbage(t *testing.T) {
	if _, err := ImageToRasterESCPos([]byte("not an image"), 128, "58mm", DensityNormal); err == nil {
		t.Fatal("expected error for garbage input, got nil")
	}
}

func TestEncodeRasterDensityCommands(t *testing.T) {
	img := image.NewGray(image.Rect(0, 0, 8, 1))
	for x := 0; x < 8; x++ {
		img.SetGray(x, 0, color.Gray{Y: 255})
	}

	// Normal density must not emit ESC 7: the job starts with ESC @ then the
	// line-spacing command, exactly as before density support existed.
	normal, err := EncodeRasterESCPos(img, 128, DensityNormal)
	if err != nil {
		t.Fatalf("EncodeRasterESCPos: %v", err)
	}
	if !bytes.HasPrefix(normal, []byte{0x1B, '@', 0x1B, '3', 16}) {
		t.Fatalf("normal density prefix = %v, want ESC @ + ESC 3 16", normal[:min(len(normal), 5)])
	}

	// Light and lighter insert ESC 7 n1 n2 n3 + DC2 # n right after ESC @
	// (5 + 3 = 8 extra bytes before the line-spacing command).
	cases := []struct {
		density PrintDensity
		want    []byte
	}{
		{DensityLight, []byte{0x1B, '7', 7, 55, 3, 0x12, '#', 7}},
		{DensityLighter, []byte{0x1B, '7', 7, 40, 4, 0x12, '#', 5}},
	}
	for _, c := range cases {
		out, err := EncodeRasterESCPos(img, 128, c.density)
		if err != nil {
			t.Fatalf("%s: EncodeRasterESCPos: %v", c.density, err)
		}
		wantPrefix := append([]byte{0x1B, '@'}, c.want...)
		wantPrefix = append(wantPrefix, 0x1B, '3', 16)
		if !bytes.HasPrefix(out, wantPrefix) {
			t.Fatalf("%s prefix = %v, want %v", c.density, out[:min(len(out), len(wantPrefix))], wantPrefix)
		}
		// At the encoder level density only prepends the heating commands;
		// the bitmap payload must stay identical to a normal-density job
		// (threshold scaling happens in ImageToRasterESCPos).
		if len(out) != len(normal)+8 {
			t.Fatalf("%s length = %d, want %d (normal + 8)", c.density, len(out), len(normal)+8)
		}
		if !bytes.Equal(out[10:], normal[2:]) {
			t.Fatalf("%s payload differs from normal density", c.density)
		}
	}
}

func TestParsePrintDensity(t *testing.T) {
	cases := map[string]struct {
		want  PrintDensity
		valid bool
	}{
		"":        {DensityNormal, true},
		"normal":  {DensityNormal, true},
		"light":   {DensityLight, true},
		"lighter": {DensityLighter, true},
		"LIGHT":   {DensityNormal, false},
		"dark":    {DensityNormal, false},
	}
	for raw, want := range cases {
		got, ok := ParsePrintDensity(raw)
		if got != want.want || ok != want.valid {
			t.Fatalf("ParsePrintDensity(%q) = (%q, %v), want (%q, %v)", raw, got, ok, want.want, want.valid)
		}
	}
}

func TestImageToRasterDensityScalesThreshold(t *testing.T) {
	// A uniform mid-gray pixel (120) is black at threshold 160. The lighter
	// presets scale the threshold down (x0.80 / x0.65), so the same pixel
	// must drop out — this is the bitmap-thinning lever that works even on
	// heads that ignore ESC 7 / DC2 #.
	img := image.NewGray(image.Rect(0, 0, 8, 1))
	for x := 0; x < 8; x++ {
		img.SetGray(x, 0, color.Gray{Y: 120})
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("png.Encode: %v", err)
	}

	cases := []struct {
		density   PrintDensity
		dataStart int
		want      byte
	}{
		{DensityNormal, 10, 0x80},
		{DensityLight, 18, 0x80},   // 160*0.80=128 > 120: still black
		{DensityLighter, 18, 0x00}, // 160*0.65=104 < 120: dropped
	}
	for _, c := range cases {
		out, err := ImageToRasterESCPos(buf.Bytes(), 160, "58mm", c.density)
		if err != nil {
			t.Fatalf("%s: %v", c.density, err)
		}
		if got := out[c.dataStart]; got != c.want {
			t.Fatalf("%s first data byte = %02x, want %02x", c.density, got, c.want)
		}
	}

	// scaledThreshold floors at 40 so cores cannot be erased by scaling.
	if got := DensityLighter.scaledThreshold(50); got != 40 {
		t.Fatalf("lighter scaledThreshold(50) = %d, want floor 40", got)
	}
	if got := DensityNormal.scaledThreshold(160); got != 160 {
		t.Fatalf("normal scaledThreshold(160) = %d, want 160", got)
	}
}
