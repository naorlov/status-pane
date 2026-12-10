package state

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

const (
	// StatusFileName is a session's status file, in the session's folder.
	StatusFileName = "status.md"
	// StartDirFile, in a session's folder, holds the directory the session started in.
	StartDirFile = "start-dir"
)

var (
	sessionDirByID     sync.Map
	globMetacharacters = strings.NewReplacer(`*`, `\*`, `?`, `\?`, `[`, `\[`, `\`, `\\`)
)

// SessionDir is the folder of the session id, <project>/<id>/ under the state dir; "" when it has
// none. A session moved to another project leaves a link where its folder was, which this resolves.
func SessionDir(id string) string {
	if id == "" || strings.ContainsAny(id, `/\`) || id == "." || id == ".." {
		return ""
	}
	key := Dir() + "\x00" + id
	if dir, ok := sessionDirByID.Load(key); ok {
		if info, err := os.Lstat(dir.(string)); err == nil && info.IsDir() {
			return dir.(string)
		}
	}
	matches, _ := filepath.Glob(filepath.Join(globMetacharacters.Replace(Dir()), "*", globMetacharacters.Replace(id)))
	found := ""
	for _, match := range matches {
		info, err := os.Lstat(match)
		if err != nil {
			continue
		}
		if info.IsDir() {
			found = match
			break
		}
		if info.Mode()&fs.ModeSymlink != 0 && found == "" {
			if real, err := filepath.EvalSymlinks(match); err == nil {
				found = real
			}
		}
	}
	if found != "" {
		sessionDirByID.Store(key, found)
	}
	return found
}

// CreateSessionFolder gives the session a folder under the project startDir belongs to, with starter
// as its status, unless it has a status file already; records startDir there, and startDir's checkout in
// the project's record. It gives the status file.
func CreateSessionFolder(id, startDir, starter string) (string, error) {
	if dir := SessionDir(id); dir != "" {
		// The pane may have made the folder first, to queue requests typed before the SessionStart hook ran.
		statusFile := filepath.Join(dir, StatusFileName)
		if !Exists(statusFile) {
			os.WriteFile(filepath.Join(dir, StartDirFile), []byte(startDir+"\n"), 0o644)
			if err := os.WriteFile(statusFile, []byte(starter), 0o644); err != nil {
				return "", err
			}
		}
		return statusFile, nil
	}
	checkout, known := FindCheckout(startDir)
	projectDir := ProjectDir(UnsortedProject)
	if known {
		projectDir = ProjectDir(checkout.ProjectName())
	}
	dir := filepath.Join(projectDir, id)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	if known {
		RecordCheckout(projectDir, checkout)
	}
	os.WriteFile(filepath.Join(dir, StartDirFile), []byte(startDir+"\n"), 0o644)
	statusFile := filepath.Join(dir, StatusFileName)
	if !Exists(statusFile) {
		if err := os.WriteFile(statusFile, []byte(starter), 0o644); err != nil {
			return "", err
		}
	}
	sessionDirByID.Store(Dir()+"\x00"+id, dir)
	return statusFile, nil
}

// StartDir is the directory the session whose status file this is started in, "" when not known.
func StartDir(statusFile string) string {
	text, _ := os.ReadFile(WithSuffix(statusFile, "."+StartDirFile))
	return strings.TrimSpace(string(text))
}

// ForgetSessionDir drops what SessionDir remembers of the session, as after it moved.
func ForgetSessionDir(id string) { sessionDirByID.Delete(Dir() + "\x00" + id) }

// Owner is the session an owner file names: the session that wrote the plan or artifact beside it,
// whose agent its comments go to; "" when none does.
func Owner(ownerFile string) string {
	text, _ := os.ReadFile(ownerFile)
	return strings.TrimSpace(string(text))
}

// SetOwner makes the session id the owner, in ownerFile.
func SetOwner(ownerFile, id string) error {
	return writeAtomically(ownerFile, []byte(id+"\n"))
}

// ClaimIfUnowned makes the session id the owner unless another session already is.
func ClaimIfUnowned(ownerFile, id string) {
	if Owner(ownerFile) == "" && id != "" {
		SetOwner(ownerFile, id)
	}
}

// SessionStatusFiles are every session's status file, in its folder, and those from before session
// folders, <id>.md, beside each other.
func SessionStatusFiles() []string {
	root := globMetacharacters.Replace(Dir())
	inFolders, _ := filepath.Glob(filepath.Join(root, "*", "*", StatusFileName))
	flat, _ := filepath.Glob(filepath.Join(root, "*.md"))
	return append(inFolders, flat...)
}
