package monitor

import (
	"testing"
	"time"
)

const threshold = 2
const degradedLatency = 2 * time.Second

func TestNext(t *testing.T) {
	tests := []struct {
		name         string
		current      Status
		failures     int
		result       ProbeResult
		wantStatus   Status
		wantFailures int
	}{
		{
			name:         "fast success from pending",
			current:      StatusPending,
			failures:     0,
			result:       ProbeResult{Success: true, LatencyMs: 100},
			wantStatus:   StatusUp,
			wantFailures: 0,
		},
		{
			name:         "fast success exactly at threshold latency is up",
			current:      StatusUp,
			failures:     0,
			result:       ProbeResult{Success: true, LatencyMs: 2000},
			wantStatus:   StatusUp,
			wantFailures: 0,
		},
		{
			name:         "slow success is degraded",
			current:      StatusUp,
			failures:     0,
			result:       ProbeResult{Success: true, LatencyMs: 2500},
			wantStatus:   StatusDegraded,
			wantFailures: 0,
		},
		{
			name:         "single failure from up does not change status",
			current:      StatusUp,
			failures:     0,
			result:       ProbeResult{Success: false, ErrorKind: "timeout"},
			wantStatus:   StatusUp,
			wantFailures: 1,
		},
		{
			name:         "single failure from degraded does not change status",
			current:      StatusDegraded,
			failures:     0,
			result:       ProbeResult{Success: false, ErrorKind: "timeout"},
			wantStatus:   StatusDegraded,
			wantFailures: 1,
		},
		{
			name:         "second consecutive failure trips to down",
			current:      StatusUp,
			failures:     1,
			result:       ProbeResult{Success: false, ErrorKind: "timeout"},
			wantStatus:   StatusDown,
			wantFailures: 2,
		},
		{
			name:         "recovery from down with one success",
			current:      StatusDown,
			failures:     2,
			result:       ProbeResult{Success: true, LatencyMs: 50},
			wantStatus:   StatusUp,
			wantFailures: 0,
		},
		{
			name:         "initial pending state, first failure",
			current:      StatusPending,
			failures:     0,
			result:       ProbeResult{Success: false, ErrorKind: "dns"},
			wantStatus:   StatusPending,
			wantFailures: 1,
		},
		{
			name:         "already down, another failure stays down and keeps counting",
			current:      StatusDown,
			failures:     2,
			result:       ProbeResult{Success: false, ErrorKind: "timeout"},
			wantStatus:   StatusDown,
			wantFailures: 3,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			gotStatus, gotFailures := Next(tt.current, tt.failures, tt.result, degradedLatency, threshold)
			if gotStatus != tt.wantStatus {
				t.Errorf("status = %q, want %q", gotStatus, tt.wantStatus)
			}
			if gotFailures != tt.wantFailures {
				t.Errorf("failures = %d, want %d", gotFailures, tt.wantFailures)
			}
		})
	}
}

func TestDayStatus(t *testing.T) {
	tests := []struct {
		name            string
		downSeconds     int
		degradedSeconds int
		checks          int
		want            DayState
	}{
		{"no checks means no data", 0, 0, 0, DayNone},
		{"no data even with stray seconds recorded", 100, 0, 0, DayNone},
		{"fully operational", 0, 0, 1440, DayOp},
		{"degraded only", 0, 300, 1440, DayDeg},
		{"partial outage below major threshold", 3599, 0, 1440, DayPart},
		{"exactly at major threshold", 3600, 0, 1440, DayMajor},
		{"above major threshold", 7200, 0, 1440, DayMajor},
		{"down takes priority over degraded", 10, 500, 1440, DayPart},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := DayStatus(tt.downSeconds, tt.degradedSeconds, tt.checks)
			if got != tt.want {
				t.Errorf("DayStatus(%d, %d, %d) = %q, want %q", tt.downSeconds, tt.degradedSeconds, tt.checks, got, tt.want)
			}
		})
	}
}

func TestUptime(t *testing.T) {
	tests := []struct {
		name            string
		downSeconds     int
		degradedSeconds int
		daysWithData    int
		want            *float64
	}{
		{"no data returns nil", 0, 0, 0, nil},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := Uptime(tt.downSeconds, tt.degradedSeconds, tt.daysWithData)
			if (got == nil) != (tt.want == nil) {
				t.Fatalf("Uptime() = %v, want %v", got, tt.want)
			}
		})
	}

	t.Run("perfect uptime with data", func(t *testing.T) {
		got := Uptime(0, 0, 30)
		if got == nil || *got != 100 {
			t.Fatalf("Uptime(0, 0, 30) = %v, want 100", got)
		}
	})

	t.Run("full day down out of 30 days", func(t *testing.T) {
		got := Uptime(86400, 0, 30)
		if got == nil {
			t.Fatalf("Uptime() = nil, want a value")
		}
		// 1440 minutes down out of 30*1440 minutes = 1/30 = 3.333...%
		want := 100 - (100.0 / 30.0)
		if diff := *got - want; diff > 0.001 || diff < -0.001 {
			t.Fatalf("Uptime(86400, 0, 30) = %v, want %v", *got, want)
		}
	})

	t.Run("degraded weighted at 30 percent", func(t *testing.T) {
		got := Uptime(0, 3600, 1)
		if got == nil {
			t.Fatalf("Uptime() = nil, want a value")
		}
		// 60 minutes degraded * 0.3 = 18 minutes equivalent, out of 1440
		want := 100 - (18.0/1440.0)*100
		if diff := *got - want; diff > 0.001 || diff < -0.001 {
			t.Fatalf("Uptime(0, 3600, 1) = %v, want %v", *got, want)
		}
	})

	t.Run("clamped to zero when fully down beyond window", func(t *testing.T) {
		got := Uptime(999999999, 0, 1)
		if got == nil || *got != 0 {
			t.Fatalf("Uptime() = %v, want 0", got)
		}
	})
}

func TestQuietWindow_Contains(t *testing.T) {
	// A non-UTC location, so the test proves the conversion into it: the
	// instants below are built in UTC and the window is read in UTC-3.
	loc := time.FixedZone("UTC-3", -3*3600)
	localAt := func(h, m int) time.Time {
		return time.Date(2026, 12, 2, h, m, 0, 0, loc).UTC()
	}
	same := QuietWindow{From: 9*60 + 30, To: 17 * 60}
	night := QuietWindow{From: 22 * 60, To: 6 * 60}
	tests := []struct {
		name string
		w    QuietWindow
		at   time.Time
		want bool
	}{
		{"same-day: before from", same, localAt(9, 29), false},
		{"same-day: from is inside", same, localAt(9, 30), true},
		{"same-day: middle", same, localAt(12, 0), true},
		{"same-day: last minute inside", same, localAt(16, 59), true},
		{"same-day: to is outside", same, localAt(17, 0), false},
		{"same-day: midnight", same, localAt(0, 0), false},
		{"overnight: before from", night, localAt(21, 59), false},
		{"overnight: from is inside", night, localAt(22, 0), true},
		{"overnight: before midnight", night, localAt(23, 59), true},
		{"overnight: midnight", night, localAt(0, 0), true},
		{"overnight: last minute inside", night, localAt(5, 59), true},
		{"overnight: to is outside", night, localAt(6, 0), false},
		{"overnight: midday", night, localAt(12, 0), false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.w.Contains(tt.at, loc); got != tt.want {
				t.Errorf("Contains(%v) = %v, want %v", tt.at.In(loc).Format("15:04"), got, tt.want)
			}
		})
	}
}

func TestQuietWindow_ContainsUsesTheGivenLocation(t *testing.T) {
	w := QuietWindow{From: 22 * 60, To: 6 * 60}
	instant := time.Date(2026, 12, 2, 23, 0, 0, 0, time.UTC) // 20:00 in UTC-3
	if w.Contains(instant, time.UTC) != true {
		t.Error("23:00 UTC should be inside 22:00-06:00 read in UTC")
	}
	if w.Contains(instant, time.FixedZone("UTC-3", -3*3600)) != false {
		t.Error("20:00 local should be outside 22:00-06:00 read in UTC-3")
	}
}

func TestNewQuietWindow(t *testing.T) {
	tests := []struct {
		name     string
		from, to int
		ok       bool
	}{
		{"same-day", 540, 1020, true},
		{"overnight", 1320, 360, true},
		{"edges 0 and 1439", 0, 1439, true},
		{"equal is invalid", 600, 600, false},
		{"negative from", -1, 600, false},
		{"from past the day", 1440, 600, false},
		{"to past the day", 600, 1440, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w, err := NewQuietWindow(tt.from, tt.to)
			if (err == nil) != tt.ok {
				t.Fatalf("err = %v, want ok=%v", err, tt.ok)
			}
			if tt.ok && (w.From != tt.from || w.To != tt.to) {
				t.Errorf("window = %+v", w)
			}
		})
	}
}

func TestParseClock(t *testing.T) {
	tests := []struct {
		in   string
		want int
		ok   bool
	}{
		{"00:00", 0, true},
		{"06:05", 365, true},
		{"22:00", 1320, true},
		{"23:59", 1439, true},
		{"24:00", 0, false},
		{"12:60", 0, false},
		{"9:05", 0, false},
		{"09:5", 0, false},
		{"0905", 0, false},
		{"09-05", 0, false},
		{"ab:cd", 0, false},
		{"09:05:00", 0, false},
		{" 9:05", 0, false},
		{"", 0, false},
	}
	for _, tt := range tests {
		t.Run(tt.in, func(t *testing.T) {
			got, ok := ParseClock(tt.in)
			if ok != tt.ok || got != tt.want {
				t.Errorf("ParseClock(%q) = (%d, %v), want (%d, %v)", tt.in, got, ok, tt.want, tt.ok)
			}
		})
	}
}

func TestFormatClock(t *testing.T) {
	for min, want := range map[int]string{0: "00:00", 365: "06:05", 1320: "22:00", 1439: "23:59"} {
		if got := FormatClock(min); got != want {
			t.Errorf("FormatClock(%d) = %q, want %q", min, got, want)
		}
	}
}
