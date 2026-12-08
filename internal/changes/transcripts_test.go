package changes

import "testing"

func TestKimiTimesBecomeISOAndISOTimesBecomeReflogDates(t *testing.T) {
	for milliseconds, want := range map[any]string{
		float64(1796724016189): "2026-12-08T10:00:16.189000+00:00",
		float64(1796700000000): "2026-12-08T03:20:00+00:00",
		1796724038721.5:        "2026-12-08T10:00:38.721500+00:00",
		"1796700000000":        "",
		nil:                    "",
	} {
		if got := kimiTimeToISO(milliseconds); got != want {
			t.Errorf("kimiTimeToISO(%v) = %q, want %q", milliseconds, got, want)
		}
	}
	for timestamp, want := range map[string]string{
		"2026-12-07T10:00:00Z":             "2026-12-07 10:00:00 +0000",
		"2026-12-07T10:00:04.674000+00:00": "2026-12-07 10:00:04 +0000",
		"2026-12-07T10:00:00.123Z":         "2026-12-07 10:00:00 +0000",
		"2026-12-07T12:00:00+02:00":        "2026-12-07 12:00:00 +0200",
		"2026-12-07T10:00:00":              "2026-12-07 10:00:00 ",
		"":                                 "now",
		"yesterday":                        "now",
	} {
		if got := reflogTime(timestamp); got != want {
			t.Errorf("reflogTime(%q) = %q, want %q", timestamp, got, want)
		}
	}
}
