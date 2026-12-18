package http

import "testing"

// parseLocalTime takes exactly the OrderDeadline pattern of apis/openapi.yaml, ^([01][0-9]|2[0-3]):[0-5][0-9]$.
func TestParseLocalTimeTakesExactlyHHmm(t *testing.T) {
	for in, want := range map[string]int{"00:00": 0, "09:05": 545, "23:59": 23*60 + 59} {
		if got, err := parseLocalTime(in); err != nil || got != want {
			t.Errorf("parseLocalTime(%q) = %d, %v, want %d", in, got, err, want)
		}
	}
	for _, in := range []string{"", "24:00", "12:60", "1:00", "12:5", "+1:05", "01:+5", "-1:05", "01:-5", " 1:05", "01:05 ", "ab:cd", "12-30"} {
		if got, err := parseLocalTime(in); err == nil {
			t.Errorf("parseLocalTime(%q) = %d, want an error", in, got)
		}
	}
}
