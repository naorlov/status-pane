package changes

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"strings"
	"time"

	"pitwall/internal/agents"
	"pitwall/internal/state"
)

// Dirs is where pitwall keeps its state and the agents keep their sessions.
type Dirs struct {
	// pitwall's state: $XDG_STATE_HOME/pitwall, else ~/.local/state/pitwall.
	State string
	// Claude Code's transcripts, one directory per project: ~/.claude/projects.
	ClaudeProjects string
	// Kimi Code's: $KIMI_CODE_HOME, else ~/.kimi-code.
	KimiHome string
}

func DefaultDirs() Dirs {
	return Dirs{State: state.Dir(), ClaudeProjects: agents.ClaudeProjectsDir(), KimiHome: agents.KimiDir()}
}

func readJSON(path string) map[string]any {
	record := map[string]any{}
	text, err := os.ReadFile(path)
	if err != nil || json.Unmarshal(text, &record) != nil {
		return map[string]any{}
	}
	return record
}

// readCompleteLines is what was written to file after offset up to its last newline, and where
// that ends; a line still being written waits for the next read.
func readCompleteLines(file string, offset int64) ([]byte, int64, error) {
	opened, err := os.Open(file)
	if err != nil {
		return nil, offset, err
	}
	defer opened.Close()
	if _, err := opened.Seek(offset, io.SeekStart); err != nil {
		return nil, offset, err
	}
	chunk, err := io.ReadAll(opened)
	if err != nil {
		return nil, offset, err
	}
	complete := chunk[:bytes.LastIndexByte(chunk, '\n')+1]
	return complete, offset + int64(len(complete)), nil
}

// readNewRecords is the JSON objects written to transcript after offset, one a line, and where they
// end; a line still being written waits.
func readNewRecords(transcript string, offset int64) ([]map[string]any, int64) {
	complete, end, err := readCompleteLines(transcript, offset)
	if err != nil {
		return nil, offset
	}
	var records []map[string]any
	for _, line := range splitByteLines(complete) {
		var record map[string]any
		if json.Unmarshal(line, &record) == nil && record != nil {
			records = append(records, record)
		}
	}
	return records, end
}

// kimiSessionDir is where Kimi Code keeps a session, as its session_index.jsonl lists it; ok is
// false for a session not Kimi's.
func kimiSessionDir(kimiDir, sessionID string) (dir string, ok bool) {
	index, err := os.ReadFile(filepath.Join(kimiDir, "session_index.jsonl"))
	if err != nil {
		return "", false
	}
	for _, line := range splitLines(string(index), false) {
		var record map[string]any
		if json.Unmarshal([]byte(line), &record) != nil {
			continue
		}
		if id, _ := record["sessionId"].(string); id == sessionID {
			if dir, _ := record["sessionDir"].(string); dir != "" {
				return dir, true
			}
		}
	}
	return "", false
}

// kimiToolCall is the tool call a wire.jsonl record holds, with its name and args; nil for any
// other record.
func kimiToolCall(record map[string]any) map[string]any {
	event, _ := record["event"].(map[string]any)
	if record["type"] == "context.append_loop_event" && event != nil && event["type"] == "tool.call" {
		return event
	}
	return nil
}

// kimiTimeToISO is a Kimi Code time, milliseconds since the epoch, as the ISO time Claude Code's
// transcripts use.
func kimiTimeToISO(milliseconds any) string {
	value, ok := milliseconds.(float64)
	if !ok {
		return ""
	}
	moment := time.UnixMicro(int64(math.RoundToEven(value * 1000))).UTC()
	iso := moment.Format("2006-01-02T15:04:05")
	if micro := moment.Nanosecond() / 1000; micro != 0 {
		iso += fmt.Sprintf(".%06d", micro)
	}
	return iso + "+00:00"
}

// isoTimeLayouts are the forms of an ISO time Python's datetime.fromisoformat reads that an agent
// writes, with a zone first.
var isoTimeLayouts = []struct {
	layout string
	zoned  bool
}{
	{"2006-01-02T15:04:05Z07:00", true},
	{"2006-01-02T15:04:05-0700", true},
	{"2006-01-02T15:04Z07:00", true},
	{"2006-01-02T15:04:05", false},
	{"2006-01-02T15:04", false},
	{"2006-01-02", false},
}

// reflogTime is an ISO time as git reads it in HEAD@{...}; "now" for no time.
func reflogTime(timestamp string) string {
	if timestamp == "" {
		return "now"
	}
	timestamp = strings.ReplaceAll(timestamp, "Z", "+00:00")
	if len(timestamp) > 10 {
		timestamp = timestamp[:10] + "T" + timestamp[11:]
	}
	for _, form := range isoTimeLayouts {
		if moment, err := time.Parse(form.layout, timestamp); err == nil {
			if !form.zoned {
				return moment.Format("2006-01-02 15:04:05 ")
			}
			return moment.Format("2006-01-02 15:04:05 -0700")
		}
	}
	return "now"
}
