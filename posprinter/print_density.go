package posprinter

// Print density / stroke-weight control.
//
// The raster encoder sends a 1-bit bitmap: every black pixel is one dot.
// On thermal paper a dot does not stay one dot — heat bleeds into the
// neighbouring coated area, so glyph strokes print heavier than the bitmap
// (dot gain). For dense small text this closes the counters of e/a/o and
// makes the receipt harder to read even though the bitmap is clean.
//
// Two levers are combined, because neither works on every head:
//
//  1. Head-heating commands (ESC 7 + DC2 #), emitted after ESC @:
//     - ESC 7 n1 n2 n3 sets max heating dots (unit 8 dots), pulse duration
//     (unit 10 us) and cooling interval (unit 10 us).
//     - DC2 # n (0x12 0x23 n) sets print density to 50% + 5%*n of nominal
//     (n in the low 5 bits; 10 = 100%).
//     Lower pulse / lower density percentage deliver less energy per dot,
//     so each dot stays closer to its nominal size and bleed shrinks.
//
//  2. Bitmap thinning: the binarisation threshold is scaled down for the
//     lighter presets (light 0.80x, lighter 0.65x of the Otsu cut), so
//     partially-covered edge dots drop out and strokes print one dot
//     narrower where the glyph edge falls between dots.
//
// Lever 1 alone was tested on an Xprinter XP-58 and produced no visible
// change: the POS-58 programming manual documents neither ESC 7 nor
// DC2 #, and that firmware appears to ignore ESC 7. Lever 2 goes through
// ImageToRasterESCPos, so it takes effect on every printer; on heads that
// do honour the heating commands the combined effect is stronger, which is
// why the presets use moderate steps on both levers.
//
// DensityNormal emits no commands and applies no threshold scaling, so
// default output is byte-identical to a build without density support.
type PrintDensity string

const (
	// DensityNormal leaves the printer's factory heating untouched.
	DensityNormal PrintDensity = "normal"
	// DensityLight thins strokes moderately (heating and threshold down).
	DensityLight PrintDensity = "light"
	// DensityLighter thins strokes the most.
	DensityLighter PrintDensity = "lighter"
)

// densityHeat maps a preset to ESC 7 n1 n2 n3 parameters. Presets absent
// from the map (including DensityNormal) emit no command.
var densityHeat = map[PrintDensity][3]byte{
	DensityLight:   {7, 55, 3},
	DensityLighter: {7, 40, 4},
}

// densityDC2 maps a preset to the DC2 # n density code
// (energy = 50% + 5%*n; 10 = nominal 100%).
var densityDC2 = map[PrintDensity]byte{
	DensityLight:   7, // ~85%
	DensityLighter: 5, // ~75%
}

// densityThresholdScale maps a preset to the multiplier applied to the
// binarisation threshold (lever 2 above).
var densityThresholdScale = map[PrintDensity]float64{
	DensityLight:   0.80,
	DensityLighter: 0.65,
}

// ParsePrintDensity validates a client-supplied density. Empty means normal.
// The second return value reports whether the value is recognised.
func ParsePrintDensity(raw string) (PrintDensity, bool) {
	switch PrintDensity(raw) {
	case "", DensityNormal:
		return DensityNormal, true
	case DensityLight:
		return DensityLight, true
	case DensityLighter:
		return DensityLighter, true
	default:
		return DensityNormal, false
	}
}

// escposCommand returns the ESC 7 + DC2 # commands for the density, or nil
// for DensityNormal. It must be emitted after ESC @ (which resets the head
// parameters) and before the first raster band.
func (d PrintDensity) escposCommand() []byte {
	params, ok := densityHeat[d]
	if !ok {
		return nil
	}
	cmd := []byte{escByte, '7', params[0], params[1], params[2]}
	if level, ok := densityDC2[d]; ok {
		cmd = append(cmd, 0x12, '#', level)
	}
	return cmd
}

// scaledThreshold applies the bitmap-thinning scale for the preset. The
// result is floored so an already-low explicit threshold cannot be scaled
// into a value that erases glyph cores entirely.
func (d PrintDensity) scaledThreshold(threshold uint8) uint8 {
	scale, ok := densityThresholdScale[d]
	if !ok {
		return threshold
	}
	scaled := int(float64(threshold) * scale)
	if scaled < 40 {
		scaled = 40
	}
	if scaled > 255 {
		scaled = 255
	}
	return uint8(scaled)
}
