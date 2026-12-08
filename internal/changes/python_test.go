package changes

import (
	"reflect"
	"slices"
	"testing"
)

func TestTextIsSplitAndStrippedAsPythonDoes(t *testing.T) {
	if got := splitLines("a\r\nb\x0cc\x1ed\u2028e\x1ff\n", false); !reflect.DeepEqual(got, []string{"a", "b", "c", "d", "e\x1ff"}) {
		t.Errorf("splitLines = %q", got)
	}
	if got := splitLines("x\n\ny", true); !reflect.DeepEqual(got, []string{"x\n", "\n", "y"}) {
		t.Errorf("splitLines keeping ends = %q", got)
	}
	if got := splitLines("", false); len(got) != 0 {
		t.Errorf("splitLines of nothing = %q", got)
	}
	if got := splitByteLines([]byte("a\r\nb\rc\x0cd\n")); len(got) != 3 || string(got[2]) != "c\x0cd" {
		t.Errorf("splitByteLines = %q", got)
	}
	if got := universalNewlines("a\r\nb\rc\n"); got != "a\nb\nc\n" {
		t.Errorf("universalNewlines = %q", got)
	}
	if got := strip("\x1f\u00a0 x 　"); got != "x" {
		t.Errorf("strip = %q", got)
	}
	if strip("\u200bx") != "\u200bx" {
		t.Error("strip took a zero-width space")
	}
	for _, test := range []struct {
		text string
		n    int
		want string
	}{{"héllo", 2, "hé"}, {"héllo", -2, "hél"}, {"hé", 9, "hé"}, {"hé", -9, ""}, {"\xffab", 2, "\xffa"}} {
		if got := prefixRunes(test.text, test.n); got != test.want {
			t.Errorf("prefixRunes(%q, %d) = %q", test.text, test.n, got)
		}
	}
	if suffixRunes("héllo", 4) != "éllo" || suffixRunes("ab", 5) != "ab" {
		t.Error("suffixRunes")
	}
}

func TestPathHelpersMatchPathlib(t *testing.T) {
	paths := []string{"/a-b", "/a/b", "/a"}
	slices.SortFunc(paths, comparePaths)
	if !reflect.DeepEqual(paths, []string{"/a", "/a/b", "/a-b"}) {
		t.Errorf("sorted = %q", paths)
	}
	if !isWithin("/s/pitwall/x.md", "/s/pitwall/") || !isWithin("/s/pitwall", "/s/pitwall") || isWithin("/s/pitwall2/x", "/s/pitwall") || isWithin("x", "/s") {
		t.Error("isWithin")
	}
	if withSuffix("/s/abc.md", ".repos") != "/s/abc.repos" || withSuffix("/s.d/abc", ".base") != "/s.d/abc.base" {
		t.Error("withSuffix")
	}
	t.Setenv("HOME", "/Users/n/")
	// As the Python's str.replace, the home directory's first occurrence anywhere becomes ~.
	for path, want := range map[string]string{"/Users/n/repo": "~/repo", "/Users/nx/repo": "~x/repo", "/x/Users/n": "/x~"} {
		if got := tildePath(path); got != want {
			t.Errorf("tildePath(%q) = %q, want %q", path, got, want)
		}
	}
}
