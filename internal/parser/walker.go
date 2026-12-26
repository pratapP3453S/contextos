package parser

import (
	"bytes"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// WalkEntry describes one candidate file in the repository.
type WalkEntry struct {
	RelPath   string // slash-normalized relative path
	AbsPath   string
	Language  string
	SizeBytes int64
}

// maxFileSize is the largest file the walker will include (1 MB).
const maxFileSize = 1 << 20

var extLanguage = map[string]string{
	".go":  "go",
	".ts":  "ts",
	".mts": "ts",
	".cts": "ts",
	".tsx": "tsx",
	".js":  "js",
	".mjs": "js",
	".cjs": "js",
	".jsx": "jsx",
	".py":  "py",
	".java": "java",
	".cs":  "cs",
	".rs":  "rs",
	".c":   "c",
	".h":   "c",
	".cpp": "cpp",
	".cc":  "cpp",
	".cxx": "cpp",
	".hpp": "cpp",
	".hh":  "cpp",
	".hxx": "cpp",
	".php": "php",
	".rb":  "rb",
	".kt":  "kt",
	".kts": "kt",
	".md":  "md",
}

// DetectLanguage maps a file path to its language key ("" when unsupported).
func DetectLanguage(path string) string {
	ext := strings.ToLower(filepath.Ext(path))
	return extLanguage[ext]
}

// WalkRepo walks repoRoot and returns supported files, skipping ignored paths,
// large files and binaries.
func WalkRepo(repoRoot string, ignorePaths []string) ([]WalkEntry, error) {
	ignored := make(map[string]bool, len(ignorePaths))
	for _, p := range ignorePaths {
		ignored[strings.ToLower(strings.Trim(p, "/\\"))] = true
	}

	var out []WalkEntry
	err := filepath.WalkDir(repoRoot, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		name := d.Name()
		if d.IsDir() {
			if path != repoRoot && ignored[strings.ToLower(name)] {
				return filepath.SkipDir
			}
			return nil
		}
		if !d.Type().IsRegular() {
			return nil
		}
		rel, err := filepath.Rel(repoRoot, path)
		if err != nil {
			return nil
		}
		relSlash := filepath.ToSlash(rel)
		lang := DetectLanguage(relSlash)
		if lang == "" {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return nil
		}
		if info.Size() > maxFileSize {
			return nil
		}
		// Binary check: null byte in first 512 bytes.
		f, err := os.Open(path)
		if err != nil {
			return nil
		}
		buf := make([]byte, 512)
		n, _ := f.Read(buf)
		f.Close()
		if bytes.IndexByte(buf[:n], 0) >= 0 {
			return nil
		}
		out = append(out, WalkEntry{
			RelPath:   relSlash,
			AbsPath:   path,
			Language:  lang,
			SizeBytes: info.Size(),
		})
		return nil
	})
	return out, err
}
