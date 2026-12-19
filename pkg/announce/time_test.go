package announce

import (
	"bytes"
	"strings"
	"testing"
	"time"
)

func TestLocalLocationUsesTimezoneOrFallsBackToUTC(t *testing.T) {
	t.Setenv("TZ", "Asia/Shanghai")
	if got := LocalLocation().String(); got != "Asia/Shanghai" {
		t.Fatalf("LocalLocation() = %q", got)
	}

	t.Setenv("TZ", "UTC")
	if got := LocalLocation(); got != time.UTC {
		t.Fatalf("LocalLocation() = %q, want UTC", got)
	}

	t.Setenv("TZ", "Invalid/Timezone")
	if got := LocalLocation(); got != time.UTC {
		t.Fatalf("LocalLocation() = %q, want UTC", got)
	}
}

func TestPrintTimeInfo(t *testing.T) {
	t.Setenv("TZ", "Asia/Shanghai")
	location, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		t.Fatal(err)
	}

	before := time.Now().In(location).Add(-time.Second)
	var output bytes.Buffer
	PrintTimeInfo(&output)
	after := time.Now().In(location).Add(time.Second)

	const prefix = "当前时间: "
	const suffix = "，时区: Asia/Shanghai (+08:00)"
	line := strings.TrimSpace(output.String())
	if !strings.HasPrefix(line, prefix) || !strings.HasSuffix(line, suffix) {
		t.Fatalf("output = %q, want current time and Asia/Shanghai (+08:00)", output.String())
	}
	printed, err := time.ParseInLocation(time.DateTime, strings.TrimSuffix(strings.TrimPrefix(line, prefix), suffix), location)
	if err != nil {
		t.Fatalf("parse printed time %q: %v", line, err)
	}
	if printed.Before(before) || printed.After(after) {
		t.Fatalf("printed time = %s, want between %s and %s", printed, before, after)
	}
}

func TestParseCreatedAt(t *testing.T) {
	want := time.Date(2026, 12, 19, 2, 20, 30, 0, time.UTC)
	cases := []struct {
		value    string
		want     time.Time
		wantTime bool
	}{
		{"2026-12-19T02:20:30Z", want, true},
		{"2026-12-19T02:20:30.123456Z", want.Add(123456 * time.Microsecond), true},
		{"2026-12-19T10:20:30+08:00", want, true},
		{"", time.Time{}, false},
		{"not-a-time", time.Time{}, false},
	}
	for _, c := range cases {
		got, ok := parseCreatedAt(c.value)
		if ok != c.wantTime || (ok && !got.Equal(c.want)) {
			t.Errorf("parseCreatedAt(%q) = %v, %t; want %v, %t", c.value, got, ok, c.want, c.wantTime)
		}
	}
}
