package ui

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"pitwall/internal/state"
	"pitwall/internal/status"
)

var (
	referencePattern         = regexp.MustCompile(`@(\d+)(?:-\d+)?`)
	trailingReferencePattern = regexp.MustCompile(`@(\d+)\s*$`)
	imagePattern             = regexp.MustCompile(`\[Image #(\d+)\]`)
	expandedReferencePattern = regexp.MustCompile(`(@\d+(?:-\d+)?) \("(.*?)"\)`)
	expandedImagePattern     = regexp.MustCompile(`(\[Image #\d+\]) \([^)]*\)`)
	pastedTextPattern        = regexp.MustCompile(`\[Pasted text #(\d+)(?: \+\d+ lines|, \d+ characters)\]`)
	pastedTextAtEndPattern   = regexp.MustCompile(pastedTextPattern.String() + `$`)
)

// ExpandPastes puts back in the request the text each chip, [Pasted text #N …], stands for.
func ExpandPastes(request, pastesDir string) string {
	return pastedTextPattern.ReplaceAllStringFunc(request, func(placeholder string) string {
		text, err := os.ReadFile(filepath.Join(pastesDir, pastedTextPattern.FindStringSubmatch(placeholder)[1]+".txt"))
		if err != nil {
			return placeholder
		}
		return string(text)
	})
}

// CollapsePastes shows each pasted text in a request as its chip again, so a queued request with a
// long paste takes no more room than it did in the input box.
func CollapsePastes(request, pastesDir string) string {
	if !IsLongPaste(request) {
		return request
	}
	entries, _ := os.ReadDir(pastesDir)
	for _, entry := range entries {
		number, isPaste := strings.CutSuffix(entry.Name(), ".txt")
		text, err := os.ReadFile(filepath.Join(pastesDir, entry.Name()))
		// The inbox keeps no line break at the end of a request, so neither can the paste it ends with.
		if pasted := strings.TrimRight(string(text), "\n"); isPaste && err == nil && pasted != "" {
			request = strings.ReplaceAll(request, pasted, pasteChip(number, string(text)))
		}
	}
	return request
}

// ExpandReferences follows each @N in the request with the text of item N, so it keeps its meaning
// after the status changes. An @N already followed by its item's text, as in a request taken back
// to edit, keeps that text.
func ExpandReferences(request string, numberedItems []string, shortQuotes map[string]string) string {
	var out strings.Builder
	last := 0
	for _, match := range referencePattern.FindAllStringSubmatchIndex(request, -1) {
		out.WriteString(request[last:match[1]])
		last = match[1]
		if strings.HasPrefix(request[match[1]:], ` ("`) {
			continue
		}
		number, _ := strconv.Atoi(request[match[2]:match[3]])
		if number > 0 && number <= len(numberedItems) {
			item := status.ItemText(numberedItems[number-1])
			if quote, ok := shortQuotes[item]; ok {
				item = quote
			}
			fmt.Fprintf(&out, ` ("%s")`, item)
		}
	}
	out.WriteString(request[last:])
	return out.String()
}

// ExpandImages follows each [Image #N] that was pasted with the path of its file, which the agent can read.
func ExpandImages(request, imagesDir string) string {
	return imagePattern.ReplaceAllStringFunc(request, func(placeholder string) string {
		number := imagePattern.FindStringSubmatch(placeholder)[1]
		images, _ := filepath.Glob(filepath.Join(imagesDir, number+".*"))
		if len(images) == 0 {
			return placeholder
		}
		return placeholder + " (" + images[0] + ")"
	})
}

// WithoutExpansions is the request without what ExpandReferences and ExpandImages added to it for the agent.
// Given shownItems, a reference to an item not among them keeps its quoted text, which is all that
// still says what it meant.
func WithoutExpansions(request string, shownItems map[string]bool) string {
	request = expandedReferencePattern.ReplaceAllStringFunc(request, func(reference string) string {
		parts := expandedReferencePattern.FindStringSubmatch(reference)
		if shownItems != nil && !shownItems[parts[2]] {
			return reference
		}
		return parts[1]
	})
	return expandedImagePattern.ReplaceAllString(request, "$1")
}

// CommentByItem is what the request says about each item it names with @N, by the item's text: what
// follows that @N up to the next one, or the whole request when nothing does.
func CommentByItem(request string) map[string]string {
	references := expandedReferencePattern.FindAllStringSubmatchIndex(request, -1)
	byItem := map[string]string{}
	for i, reference := range references {
		end := len(request)
		if i+1 < len(references) {
			end = references[i+1][0]
		}
		words := strings.Trim(WithoutExpansions(request[reference[1]:end], nil), " ,;:.")
		if words == "" {
			words = WithoutExpansions(request, nil)
		}
		byItem[request[reference[4]:reference[5]]] = words
	}
	return byItem
}

// OptionPickedBy is the question and option a request does no more than pick: a bare @N of an
// option, or an @N of a question followed by one of its options' text, as Enter in the answer box sends.
func OptionPickedBy(request string, openQuestions []status.Question) (question, option string, ok bool) {
	trimmed := strings.TrimSpace(request)
	reference := expandedReferencePattern.FindStringSubmatchIndex(trimmed)
	if reference == nil || reference[0] != 0 || len(expandedReferencePattern.FindAllStringIndex(request, -1)) > 1 {
		return "", "", false
	}
	item := trimmed[reference[4]:reference[5]]
	question, option, _ = strings.Cut(item, " › ")
	if option == "" {
		option = strings.TrimSpace(WithoutExpansions(trimmed[reference[1]:], nil))
	}
	for _, q := range openQuestions {
		if q.Text != question {
			continue
		}
		for _, o := range q.Options {
			if o == option && (!strings.HasSuffix(item, option) || trimmed == trimmed[:reference[1]]) {
				return question, option, true
			}
		}
	}
	return "", "", false
}

// imagesDir is where the images pasted into a session's requests are kept.
func imagesDir(inbox string) string { return besideInbox(inbox, "images") }

// besideInbox is the session's file named name, beside its inbox.
func besideInbox(inbox, name string) string {
	return state.SessionFile(state.StatusFileOf(inbox, "inbox"), name)
}

func fileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}
