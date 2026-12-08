package posprinter

import (
	"os"
	"strconv"
	"sync"
	"time"
)

// Inter-job cooldown for thermal heads.
//
// The raster encoder prints ESC * bit-images (m=33, triple-density), which
// put far more energy through the head than plain text lines. On generic
// USB thermal printers (e.g. Xprinter XP-58 family) the firmware then
// reduces print energy on back-to-back jobs: the second and later prints
// come out progressively thinner, and long separator rules break up at the
// 24-dot band boundaries. The head needs a short rest between jobs to
// recover full density.
//
// beginPrint/endPrint serialise PrintRaw calls and enforce a minimum gap
// between successive jobs. The gap is configurable via
// POS_PRINTER_COOLDOWN_MS (milliseconds, default 4000, 0 disables). It
// applies to every print path (text and raster), because back-to-back jobs
// stack head heat regardless of mode.
//
// The default was raised from 1500ms after on-printer testing: 1.5s was not
// enough for the Xprinter XP-58 head to recover — consecutive receipts
// still came out wavy/thin with separators breaking at band boundaries.
var (
	printMu       sync.Mutex
	lastPrintEnd  time.Time
	printCooldown = cooldownFromEnv()
)

const defaultCooldown = 4000 * time.Millisecond

func cooldownFromEnv() time.Duration {
	raw := os.Getenv("POS_PRINTER_COOLDOWN_MS")
	if raw == "" {
		return defaultCooldown
	}
	ms, err := strconv.Atoi(raw)
	if err != nil || ms < 0 {
		return defaultCooldown
	}
	return time.Duration(ms) * time.Millisecond
}

// beginPrint acquires the print lock (serialising jobs) and waits until at
// least printCooldown has elapsed since the previous job finished. The
// caller must pair it with endPrint (typically via defer).
func beginPrint() {
	printMu.Lock()

	if printCooldown <= 0 || lastPrintEnd.IsZero() {
		return
	}
	if remaining := printCooldown - time.Since(lastPrintEnd); remaining > 0 {
		time.Sleep(remaining)
	}
}

// endPrint records the end of a print job and releases the print lock.
func endPrint() {
	lastPrintEnd = time.Now()
	printMu.Unlock()
}
