package pipeline

import (
	"testing"
	"time"
)

func TestScheduleDue(t *testing.T) {
	at := func(s string) time.Time {
		v, err := time.Parse(time.RFC3339, s)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	cases := []struct {
		cron string
		at   string
		want bool
	}{
		{"17 3 * * *", "2026-12-04T03:17:00Z", true},
		{"17 3 * * *", "2026-12-04T03:18:00Z", false},
		{"*/15 * * * *", "2026-12-04T10:45:00Z", true},
		{"*/15 * * * *", "2026-12-04T10:46:00Z", false},
		{"0 9 * * 1-5", "2026-12-05T09:00:00Z", false},
		{"0 9 * * 1-5", "2026-12-04T09:00:00Z", true},
		{"0 0 * * 7", "2026-12-06T00:00:00Z", true},
		{"0 0 1 * 1", "2026-12-07T00:00:00Z", true},
		{"0 0 1 * 1", "2026-12-08T00:00:00Z", false},
		{"0 0 1,15 * *", "2026-12-15T00:00:00Z", true},
	}
	for _, c := range cases {
		fields, err := ParseCron(c.cron)
		if err != nil {
			t.Fatalf("%s: %v", c.cron, err)
		}
		if got := (Schedule{fields: fields}).Due(at(c.at)); got != c.want {
			t.Errorf("%s at %s = %v, want %v", c.cron, c.at, got, c.want)
		}
	}
	for _, bad := range []string{"* * * *", "60 * * * *", "*/0 * * * *", "5-1 * * * *", "a * * * *"} {
		if _, err := ParseCron(bad); err == nil {
			t.Errorf("ParseCron(%q) accepted", bad)
		}
	}
}
