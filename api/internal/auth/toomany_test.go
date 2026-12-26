package auth

import (
	"strings"
	"testing"
	"time"
)

func TestTooManyCountsTheWait(t *testing.T) {
	for wait, want := range map[time.Duration]string{
		0:                "in 1 minute",
		time.Second:      "in 1 minute",
		61 * time.Second: "in 2 minutes",
		90 * time.Minute: "in 90 minutes",
		24 * time.Hour:   "in 24 hours",
	} {
		if got := tooMany("tries", wait).Error(); !strings.HasSuffix(got, want) {
			t.Errorf("after %s: %q, want it to end in %q", wait, got, want)
		}
	}
}
