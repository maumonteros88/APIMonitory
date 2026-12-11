package monitor

import (
	"errors"
	"fmt"
	"time"
)

// minutesPerDay bounds a QuietWindow: minutes since local midnight run from
// 0 to minutesPerDay-1.
const minutesPerDay = 24 * 60

// ErrInvalidQuietWindow is returned for a window whose edges are out of
// range or equal.
var ErrInvalidQuietWindow = errors.New("monitor: invalid quiet window")

// QuietWindow is a daily time window, in minutes since local midnight, during
// which a monitor sends no alerts. It is half-open, [From, To): From is
// inside and To is outside. When To is before From the window crosses
// midnight (22:00 to 06:00). From == To is invalid: it would be either empty
// or the whole day, and neither is a useful setting.
type QuietWindow struct {
	From, To int
}

// NewQuietWindow validates the edges and returns the window.
func NewQuietWindow(from, to int) (QuietWindow, error) {
	if from < 0 || from >= minutesPerDay || to < 0 || to >= minutesPerDay || from == to {
		return QuietWindow{}, ErrInvalidQuietWindow
	}
	return QuietWindow{From: from, To: to}, nil
}

// Contains reports whether t, read as a wall-clock time in loc, falls inside
// the window. The conversion to loc is what makes the window follow the
// server's timezone whatever location t carries.
func (w QuietWindow) Contains(t time.Time, loc *time.Location) bool {
	local := t.In(loc)
	m := local.Hour()*60 + local.Minute()
	if w.From < w.To {
		return m >= w.From && m < w.To
	}
	return m >= w.From || m < w.To
}

// ParseClock parses a strict "HH:MM" (two digits each, 00:00 to 23:59) into
// minutes since midnight. time.Parse is avoided on purpose: it accepts
// forms such as "9:05".
func ParseClock(s string) (int, bool) {
	if len(s) != 5 || s[2] != ':' {
		return 0, false
	}
	digit := func(c byte) (int, bool) { return int(c - '0'), c >= '0' && c <= '9' }
	h1, ok1 := digit(s[0])
	h2, ok2 := digit(s[1])
	m1, ok3 := digit(s[3])
	m2, ok4 := digit(s[4])
	if !ok1 || !ok2 || !ok3 || !ok4 {
		return 0, false
	}
	h, m := h1*10+h2, m1*10+m2
	if h > 23 || m > 59 {
		return 0, false
	}
	return h*60 + m, true
}

// FormatClock renders minutes since midnight as "HH:MM".
func FormatClock(minutes int) string {
	return fmt.Sprintf("%02d:%02d", minutes/60, minutes%60)
}
