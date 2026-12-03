package mask

import (
	"cmp"
	"encoding/base64"
	"net/url"
	"slices"
	"strings"
)

func Variants(secrets []string) []string {
	values := slices.DeleteFunc(slices.Clone(secrets), func(s string) bool { return s == "" })
	out := slices.Clone(values)
	for _, secret := range values {
		for _, part := range strings.Split(secret, "\n") {
			if part = strings.TrimSpace(part); len(part) >= 8 && part != secret {
				out = append(out, part)
			}
		}
		for _, encoded := range []string{url.QueryEscape(secret), url.PathEscape(secret)} {
			if encoded != secret {
				out = append(out, encoded)
			}
		}
		for offset := range 3 {
			full := base64.RawStdEncoding.EncodeToString(append(make([]byte, offset), secret...))
			start := (offset*8 + 5) / 6
			end := (8*(offset+len(secret)) - 6) / 6
			if end-start+1 >= 8 {
				stable := full[start : end+1]
				out = append(out, stable, strings.NewReplacer("+", "-", "/", "_").Replace(stable))
			}
		}
	}
	slices.SortFunc(out, func(a, b string) int { return cmp.Or(len(b)-len(a), strings.Compare(a, b)) })
	return slices.Compact(out)
}

func Line(line string, masks []string) string {
	for _, value := range masks {
		line = strings.ReplaceAll(line, value, "***")
	}
	return line
}
