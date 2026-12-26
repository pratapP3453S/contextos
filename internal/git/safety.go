package git

import (
	"errors"
	"path/filepath"
	"strings"
)

// FindSensitiveFiles returns paths whose basename looks like a secret file.
// Matching is case-insensitive on the basename.
func FindSensitiveFiles(paths []string) []string {
	var out []string
	for _, p := range paths {
		if isSensitive(p) {
			out = append(out, p)
		}
	}
	return out
}

func isSensitive(p string) bool {
	p = strings.ReplaceAll(p, "\\", "/")
	base := strings.ToLower(filepath.Base(p))
	switch base {
	case ".env":
		return true
	case ".env.example", ".env.sample", ".env.template":
		return false
	case "id_rsa", "id_ed25519", "credentials.json", "secrets.toml":
		return true
	}
	if strings.HasPrefix(base, ".env.") {
		return true
	}
	for _, ext := range []string{".pem", ".key", ".p12", ".pfx"} {
		if strings.HasSuffix(base, ext) {
			return true
		}
	}
	return false
}

// ListChangedFiles parses `git status --porcelain -uall`.
func ListChangedFiles(repoPath string) ([]string, error) {
	out, err := execGit(repoPath, "status", "--porcelain", "-uall")
	if err != nil {
		return nil, err
	}
	var files []string
	for _, line := range strings.Split(out, "\n") {
		if len(line) < 4 {
			continue
		}
		p := strings.TrimSpace(line[3:])
		if p == "" {
			continue
		}
		if i := strings.Index(p, " -> "); i >= 0 {
			p = p[i+4:]
		}
		p = strings.Trim(p, "\"")
		files = append(files, filepath.ToSlash(p))
	}
	return files, nil
}

// StageAll runs `git add -A`.
func StageAll(repoPath string) error {
	_, err := execGit(repoPath, "add", "-A")
	return err
}

// StageFiles runs `git add -- <paths>`.
func StageFiles(repoPath string, paths []string) error {
	if len(paths) == 0 {
		return nil
	}
	args := append([]string{"add", "--"}, paths...)
	_, err := execGit(repoPath, args...)
	return err
}

// UnstageFiles runs `git reset HEAD -- <paths>` (working tree is untouched).
func UnstageFiles(repoPath string, paths []string) error {
	if len(paths) == 0 {
		return nil
	}
	args := append([]string{"reset", "HEAD", "--"}, paths...)
	_, err := execGit(repoPath, args...)
	return err
}

// Commit creates a commit with message and returns the new HEAD SHA.
func Commit(repoPath, message string) (string, error) {
	if strings.TrimSpace(message) == "" {
		return "", errors.New("commit message is empty")
	}
	if _, err := execGit(repoPath, "commit", "-m", message); err != nil {
		return "", err
	}
	sha, err := execGit(repoPath, "rev-parse", "HEAD")
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(sha), nil
}

// PushCurrentBranch pushes the current branch to origin. It never force-pushes.
func PushCurrentBranch(repoPath string) (branch string, err error) {
	b, err := execGit(repoPath, "rev-parse", "--abbrev-ref", "HEAD")
	if err != nil {
		return "", err
	}
	branch = strings.TrimSpace(b)
	if branch == "" || branch == "HEAD" {
		return "", errors.New("cannot push detached HEAD")
	}
	if _, err := execGit(repoPath, "push", "-u", "origin", branch); err != nil {
		return "", err
	}
	return branch, nil
}

func execGit(repoPath string, args ...string) (string, error) {
	cmd := gitCommand(repoPath, args...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return string(out), errors.New(strings.TrimSpace(string(out)))
	}
	return string(out), nil
}
