package git

import (
	"bufio"
	"bytes"
	"errors"
	"os"
	"os/exec"
	"strconv"
	"strings"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"
)

// CommitInfo is a cached commit record.
type CommitInfo struct {
	SHA           string
	AuthorName    string
	AuthorEmail   string
	Message       string
	ParentSHAs    []string
	FilesChanged  []string
	CommittedAt   int64
}

// BlameLine is one blamed line.
type BlameLine struct {
	Line   int
	SHA    string
	Author string
}

// Client wraps git operations for a repository.
type Client struct {
	RepoPath string
	repo     *gogit.Repository
}

// Open opens the repository at repoPath.
func Open(repoPath string) (*Client, error) {
	repo, err := gogit.PlainOpenWithOptions(repoPath, &gogit.PlainOpenOptions{DetectDotGit: true})
	if err != nil {
		return nil, err
	}
	return &Client{RepoPath: repoPath, repo: repo}, nil
}

// CurrentBranchAndHEAD returns the current branch and HEAD SHA.
// Unborn repos return "main", "UNBORN", nil.
func (c *Client) CurrentBranchAndHEAD() (branch, sha string, err error) {
	head, err := c.repo.Head()
	if err != nil {
		if errors.Is(err, plumbing.ErrReferenceNotFound) {
			// Try reading .git/HEAD symbolic ref.
			if b := readUnbornBranch(c.RepoPath); b != "" {
				return b, "UNBORN", nil
			}
			return "main", "UNBORN", nil
		}
		return "", "", err
	}
	sha = head.Hash().String()
	if head.Name() == plumbing.HEAD || !head.Name().IsBranch() {
		short := sha
		if len(short) > 8 {
			short = short[:8]
		}
		return "detached-" + short, sha, nil
	}
	return head.Name().Short(), sha, nil
}

func readUnbornBranch(repoPath string) string {
	data, err := os.ReadFile(findGitDir(repoPath) + "/HEAD")
	if err != nil {
		return ""
	}
	line := strings.TrimSpace(string(data))
	if strings.HasPrefix(line, "ref: refs/heads/") {
		return strings.TrimPrefix(line, "ref: refs/heads/")
	}
	return ""
}

func findGitDir(repoPath string) string {
	dir := repoPath
	for {
		candidate := dir + "/.git"
		if info, err := os.Stat(candidate); err == nil {
			if info.IsDir() {
				return candidate
			}
			// worktree/submodule .git file
			b, err := os.ReadFile(candidate)
			if err == nil {
				line := strings.TrimSpace(string(b))
				if strings.HasPrefix(line, "gitdir:") {
					p := strings.TrimSpace(strings.TrimPrefix(line, "gitdir:"))
					if !strings.HasPrefix(p, "/") && !strings.Contains(p, ":") {
						p = dir + "/" + p
					}
					return p
				}
			}
		}
		parent := dir + "/.."
		if parent == dir || strings.HasSuffix(dir, ":") {
			return repoPath + "/.git"
		}
		dir = parent
		if len(dir) > 4096 {
			return repoPath + "/.git"
		}
	}
}

// ListCommits returns up to limit commits, newest first.
func (c *Client) ListCommits(limit int) ([]CommitInfo, error) {
	if _, err := c.repo.Head(); errors.Is(err, plumbing.ErrReferenceNotFound) {
		return nil, nil
	}
	iter, err := c.repo.Log(&gogit.LogOptions{Order: gogit.LogOrderCommitterTime})
	if err != nil {
		if errors.Is(err, plumbing.ErrReferenceNotFound) {
			return nil, nil
		}
		return nil, err
	}
	defer iter.Close()

	var out []CommitInfo
	for len(out) < limit {
		commit, err := iter.Next()
		if err != nil {
			break
		}
		info := CommitInfo{
			SHA:         commit.Hash.String(),
			AuthorName:  commit.Author.Name,
			AuthorEmail: commit.Author.Email,
			Message:     strings.TrimSpace(commit.Message),
			CommittedAt: commit.Committer.When.UnixMilli(),
		}
		for _, p := range commit.ParentHashes {
			info.ParentSHAs = append(info.ParentSHAs, p.String())
		}
		info.FilesChanged = changedFilesOfCommit(commit)
		out = append(out, info)
	}
	return out, nil
}

func changedFilesOfCommit(commit *object.Commit) []string {
	var parent *object.Commit
	if commit.NumParents() > 0 {
		if p, err := commit.Parent(0); err == nil {
			parent = p
		}
	}
	patch, err := commit.Patch(parent)
	if err == nil && patch != nil {
		var files []string
		seen := map[string]bool{}
		for _, fp := range patch.FilePatches() {
			from, to := fp.Files()
			var path string
			if to != nil {
				path = to.Path()
			} else if from != nil {
				path = from.Path()
			}
			if path != "" && !seen[path] {
				seen[path] = true
				files = append(files, path)
				if len(files) >= 200 {
					break
				}
			}
		}
		return files
	}
	// Fallback: list tree files (root commit or patch error).
	if tree, err := commit.Tree(); err == nil && tree != nil {
		var files []string
		_ = tree.Files().ForEach(func(f *object.File) error {
			files = append(files, f.Name)
			if len(files) >= 200 {
				return errors.New("stop")
			}
			return nil
		})
		return files
	}
	return nil
}

// BlameFile runs `git blame --line-porcelain` on relPath.
func (c *Client) BlameFile(relPath string) ([]BlameLine, error) {
	cmd := exec.Command("git", "blame", "--line-porcelain", "--", relPath)
	cmd.Dir = c.RepoPath
	var out bytes.Buffer
	cmd.Stdout = &out
	if err := cmd.Run(); err != nil {
		return nil, err
	}
	var lines []BlameLine
	var cur *BlameLine
	sc := bufio.NewScanner(&out)
	sc.Buffer(make([]byte, 1024*1024), 1024*1024)
	lineNo := 0
	for sc.Scan() {
		t := sc.Text()
		if len(t) >= 40 && isHex(t[:40]) && (len(t) == 40 || t[40] == ' ') {
			lineNo++
			fields := strings.Fields(t)
			cur = &BlameLine{SHA: fields[0], Line: lineNo}
			if len(fields) >= 3 {
				if n, err := strconv.Atoi(fields[2]); err == nil {
					cur.Line = n
				}
			}
			continue
		}
		if strings.HasPrefix(t, "author ") && cur != nil {
			cur.Author = strings.TrimPrefix(t, "author ")
			lines = append(lines, *cur)
		}
	}
	return lines, sc.Err()
}

// DiffWorkingTree returns `git diff` or `git diff --cached` output.
func (c *Client) DiffWorkingTree(staged bool) (string, error) {
	args := []string{"diff"}
	if staged {
		args = append(args, "--cached")
	}
	cmd := exec.Command("git", args...)
	cmd.Dir = c.RepoPath
	var out, errBuf bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errBuf
	if err := cmd.Run(); err != nil {
		return "", errors.New(strings.TrimSpace(errBuf.String()))
	}
	return out.String(), nil
}

// HasUncommittedChanges reports whether `git status --porcelain` is non-empty.
func (c *Client) HasUncommittedChanges() (bool, error) {
	cmd := exec.Command("git", "status", "--porcelain")
	cmd.Dir = c.RepoPath
	out, err := cmd.Output()
	if err != nil {
		return false, err
	}
	return strings.TrimSpace(string(out)) != "", nil
}

func isHex(s string) bool {
	for _, r := range s {
		if !(r >= '0' && r <= '9' || r >= 'a' && r <= 'f') {
			return false
		}
	}
	return true
}
