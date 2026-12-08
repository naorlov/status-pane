package ui

import (
	"os"
	"path/filepath"
	"testing"
)

// fakeCommand puts an executable sh script named name first on PATH.
func fakeCommand(t *testing.T, name, script string) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\n"+script+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+":/usr/bin:/bin")
}

func TestLinuxReadsTheFirstImageTypeTheClipboardOffers(t *testing.T) {
	for _, c := range []struct{ display, command, listTypesArgs string }{
		{"WAYLAND_DISPLAY", "wl-paste", "--list-types"},
		{"DISPLAY", "xclip", "-selection clipboard -t TARGETS -o"},
	} {
		t.Run(c.command, func(t *testing.T) {
			fakeCommand(t, c.command, `if [ "$*" = "`+c.listTypesArgs+`" ]; then printf "text/plain\nimage/jpeg\nimage/png\n"; else for last; do :; done; printf "bytes of %s" "$last"; fi`)
			t.Setenv("WAYLAND_DISPLAY", "")
			t.Setenv(c.display, ":0")
			image, kind, ok := linuxClipboardImage()
			if string(image) != "bytes of image/png" || kind != "png" || !ok {
				t.Errorf("got %q, %q, %v", image, kind, ok)
			}
		})
	}
}

func TestLinuxWithoutAnImageOnTheClipboardReadsNone(t *testing.T) {
	fakeCommand(t, "wl-paste", `printf "text/plain\n"`)
	t.Setenv("WAYLAND_DISPLAY", "wayland-0")
	if image, kind, ok := linuxClipboardImage(); ok {
		t.Errorf("got %q, %q", image, kind)
	}
}
