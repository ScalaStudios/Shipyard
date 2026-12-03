package httpapi

import "testing"

func TestStripANSI(t *testing.T) {
	cases := map[string]string{
		"\x1b[31;1mFAIL\x1b[0m done":         "FAIL done",
		"\x1b]0;title\x07> Task :build":      "> Task :build",
		"50%\r100%\ttotal":                   "50%100%\ttotal",
		"plain \x1b[2K\x1b[1Gprogress\x1b(B": "plain progress",
	}
	for in, want := range cases {
		if got := stripANSI(in); got != want {
			t.Errorf("stripANSI(%q) = %q, want %q", in, got, want)
		}
	}
}
