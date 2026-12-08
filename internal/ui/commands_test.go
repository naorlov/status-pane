package ui

import "testing"

func TestARexNotificationCantEndItsEscapeEarly(t *testing.T) {
	got := RexNotificationEscape("Which \x1b]0;title\x07colour?", "Cl;aude")
	if want := "\x1b]777;notify;Cl,aude;Which ]0;titlecolour?\x1b\\"; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}
