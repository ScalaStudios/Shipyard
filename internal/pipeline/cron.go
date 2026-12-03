package pipeline

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

type Schedule struct {
	Cron   string
	Branch string
	fields [5]uint64
}

var cronRanges = [5][2]int{{0, 59}, {0, 23}, {1, 31}, {1, 12}, {0, 7}}

func ParseCron(expr string) ([5]uint64, error) {
	var out [5]uint64
	parts := strings.Fields(expr)
	if len(parts) != 5 {
		return out, fmt.Errorf("cron %q must have 5 fields", expr)
	}
	for i, part := range parts {
		lo, hi := cronRanges[i][0], cronRanges[i][1]
		for _, item := range strings.Split(part, ",") {
			rangePart, stepPart, hasStep := strings.Cut(item, "/")
			step := 1
			if hasStep {
				n, err := strconv.Atoi(stepPart)
				if err != nil || n < 1 {
					return out, fmt.Errorf("cron %q: bad step %q", expr, stepPart)
				}
				step = n
			}
			from, to := lo, hi
			if rangePart != "*" {
				a, b, isRange := strings.Cut(rangePart, "-")
				var err error
				if from, err = strconv.Atoi(a); err != nil {
					return out, fmt.Errorf("cron %q: bad value %q", expr, a)
				}
				to = from
				if isRange {
					if to, err = strconv.Atoi(b); err != nil {
						return out, fmt.Errorf("cron %q: bad value %q", expr, b)
					}
				} else if hasStep {
					to = hi
				}
			}
			if from < lo || to > hi || from > to {
				return out, fmt.Errorf("cron %q: %q out of range %d-%d", expr, item, lo, hi)
			}
			for v := from; v <= to; v += step {
				out[i] |= 1 << v
			}
		}
	}
	if out[4]&(1<<7) != 0 {
		out[4] |= 1
	}
	return out, nil
}

func (s Schedule) Due(t time.Time) bool {
	t = t.UTC()
	f := s.fields
	has := func(i, v int) bool { return f[i]&(1<<v) != 0 }
	if !has(0, t.Minute()) || !has(1, t.Hour()) || !has(3, int(t.Month())) {
		return false
	}
	domAll := f[2] == fullMask(2)
	dowAll := f[4]&0x7f == 0x7f
	dom, dow := has(2, t.Day()), has(4, int(t.Weekday()))
	if domAll || dowAll {
		return dom && dow
	}
	return dom || dow
}

func fullMask(i int) uint64 {
	var m uint64
	for v := cronRanges[i][0]; v <= cronRanges[i][1]; v++ {
		m |= 1 << v
	}
	return m
}

func (d Document) Schedules() ([]Schedule, error) {
	raw, ok := d.On["schedule"]
	if !ok {
		return nil, nil
	}
	list, ok := raw.([]any)
	if !ok {
		return nil, fmt.Errorf("on.schedule must be a list of {cron, branch}")
	}
	out := make([]Schedule, 0, len(list))
	for _, item := range list {
		entry, ok := item.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("on.schedule entries must be objects with cron")
		}
		expr, _ := entry["cron"].(string)
		fields, err := ParseCron(expr)
		if err != nil {
			return nil, err
		}
		branch, _ := entry["branch"].(string)
		if branch == "" {
			branch = "main"
		}
		out = append(out, Schedule{Cron: expr, Branch: branch, fields: fields})
	}
	return out, nil
}
