package ui

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// linksOnRows are the URLs each row's first link on the screen goes to, from the row holding text.
func (p *testPane) linksOnRows(text string, count int) []string {
	p.t.Helper()
	for y, row := range p.Rows() {
		if strings.Contains(row, text) {
			var urls []string
			for i := range count {
				url := ""
				for _, link := range p.model.frame.links {
					if link.y == y+i && p.model.frame.screen.LinkAt(link.y, link.x) == link.url {
						url = link.url
						break
					}
				}
				urls = append(urls, url)
			}
			return urls
		}
	}
	p.t.Fatalf("no row holds %q", text)
	return nil
}

// openClaudeTabShowing starts the pane with an agent that shows screen, with \r\n between its rows,
// at the size of the tab, and keeps what it is sent in sent.
func (p *testPane) openClaudeTabShowing(screen, sent string) {
	p.t.Helper()
	p.WriteSteps(1, "")
	p.OpenWithClaude(fmt.Sprintf(`stty raw -echo; show() { printf '\033[H\033[2J%s\r\nready %%s' "$(stty size)"; }; trap show WINCH; show; exec 3<&0; cat <&3 > %q & while :; do sleep 0.05; done`, screen, sent))
	p.Press("C-S-t")
	p.WaitFor(contains(fmt.Sprintf("ready %d %d", p.model.frame.claudeHeight, testWidth-2)))
}

func TestARawMarkdownLinkWrappedInClaudesTableCellLinksItsWholeURLOnBothRows(t *testing.T) {
	p := newParallelTestPane(t)
	first := "https://github.com/TengriDataPlatform/tengri"
	cell := "[#689](" + first
	rest := fmt.Sprintf("%-*s", len(cell), "/pull/689)")
	p.openClaudeTabShowing(fmt.Sprintf(`│ # │ %s│\r\n│   │ %s│`, cell, rest), "/dev/null")
	if urls := p.linksOnRows("[#689]", 2); urls[0] != first+"/pull/689" || urls[1] != first+"/pull/689" {
		t.Fatalf("links on the cell's rows: %q\n%s", urls, strings.Join(p.Rows(), "\n"))
	}
}

func TestAURLClaudesTerminalWrapsLinksWholeAndOpensOnAClickOnItsLastRowThoughClaudeTakesTheMouse(t *testing.T) {
	p := newParallelTestPane(t)
	sent := filepath.Join(p.scratchDir, "sent")
	url := "https://example.com/" + strings.Repeat("a", 140) + "/end"
	p.openClaudeTabShowing(`\033[?1002h\033[?1006h`+url, sent)
	opened := filepath.Join(p.scratchDir, "opened")
	opener := filepath.Join(p.scratchDir, "opener")
	p.Write(opener, fmt.Sprintf("#!/bin/sh\nprintf %%s \"$1\" > %q\n", opened))
	os.Chmod(opener, 0o755)
	p.model.opener = opener
	first, last := -1, -1
	for y, row := range p.Rows() {
		if strings.Contains(row, "https://example.com") && first < 0 {
			first = y
		}
		if strings.Contains(row, "/end") {
			last = y
		}
	}
	if last <= first {
		t.Fatalf("the URL is not wrapped:\n%s", strings.Join(p.Rows(), "\n"))
	}
	for i, link := range p.linksOnRows("https://example.com", last-first+1) {
		if link != url {
			t.Fatalf("row %d links to %q:\n%s", first+i, link, strings.Join(p.Rows(), "\n"))
		}
	}
	p.Click(p.model.frame.claudeScreen.Min.X, last)
	waitForFile(t, opened, url)
	if text, _ := os.ReadFile(sent); len(text) > 0 {
		t.Fatalf("the click on the link reached Claude: %q", text)
	}
}

func TestALinkClaudeDrawsItselfIsKept(t *testing.T) {
	p := newParallelTestPane(t)
	p.openClaudeTabShowing(`\033]8;;https://example.com/own\033\\see here\033]8;;\033\\`, "/dev/null")
	if urls := p.linksOnRows("see here", 1); urls[0] != "https://example.com/own" {
		t.Fatalf("links: %q", urls)
	}
}
