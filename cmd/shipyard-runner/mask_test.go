package main

import "testing"

func TestFetchDepth(t *testing.T) {
	cases := map[string]struct {
		with map[string]any
		want int
	}{
		"default":  {nil, 1},
		"full":     {map[string]any{"fetch-depth": float64(0)}, 0},
		"fifty":    {map[string]any{"fetch-depth": float64(50)}, 50},
		"string":   {map[string]any{"fetch-depth": "0"}, 0},
		"negative": {map[string]any{"fetch-depth": float64(-3)}, 0},
	}
	for name, c := range cases {
		if got := fetchDepth(c.with); got != c.want {
			t.Errorf("%s: got %d want %d", name, got, c.want)
		}
	}
}
