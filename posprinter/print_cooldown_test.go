package posprinter

import (
	"testing"
	"time"
)

func TestCooldownFromEnvParsing(t *testing.T) {
	tests := []struct {
		name string
		set  bool
		val  string
		want time.Duration
	}{
		{"unset defaults to 4000ms", false, "", 4000 * time.Millisecond},
		{"custom 800ms", true, "800", 800 * time.Millisecond},
		{"zero disables", true, "0", 0},
		{"negative falls back to default", true, "-5", 4000 * time.Millisecond},
		{"garbage falls back to default", true, "abc", 4000 * time.Millisecond},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if tc.set {
				t.Setenv("POS_PRINTER_COOLDOWN_MS", tc.val)
			}
			if got := cooldownFromEnv(); got != tc.want {
				t.Fatalf("cooldownFromEnv() = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestBeginPrintEnforcesCooldownGap(t *testing.T) {
	origCooldown := printCooldown
	origLast := lastPrintEnd
	t.Cleanup(func() {
		printMu.Lock()
		printCooldown = origCooldown
		lastPrintEnd = origLast
		printMu.Unlock()
	})

	printMu.Lock()
	printCooldown = 120 * time.Millisecond
	lastPrintEnd = time.Now()
	printMu.Unlock()

	// First beginPrint must wait out most of the remaining cooldown.
	start := time.Now()
	beginPrint()
	elapsed := time.Since(start)
	endPrint()

	if elapsed < 60*time.Millisecond {
		t.Fatalf("beginPrint returned after %v, expected it to wait out the cooldown", elapsed)
	}
}

func TestBeginPrintSerialisesJobs(t *testing.T) {
	origCooldown := printCooldown
	origLast := lastPrintEnd
	t.Cleanup(func() {
		printMu.Lock()
		printCooldown = origCooldown
		lastPrintEnd = origLast
		printMu.Unlock()
	})

	printMu.Lock()
	printCooldown = 0
	printMu.Unlock()

	beginPrint() // acquires the lock; must be released before the next beginPrint proceeds

	done := make(chan struct{})
	go func() {
		beginPrint() // blocks until endPrint of the first job
		endPrint()
		close(done)
	}()

	select {
	case <-done:
		t.Fatal("second beginPrint proceeded while the first job still held the lock")
	case <-time.After(80 * time.Millisecond):
		// expected: still blocked
	}

	endPrint()

	select {
	case <-done:
		// expected
	case <-time.After(2 * time.Second):
		t.Fatal("second beginPrint did not proceed after endPrint")
	}
}
