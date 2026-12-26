package attach

import (
	"archive/zip"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const (
	// MaxImageBytes caps image and PDF attachments at 10 MB.
	MaxImageBytes = 10 << 20
	// MaxTextBytes caps inline text/document extracts at 64 KB.
	MaxTextBytes = 64 << 10
)

// Attachment represents a pasted image, document, or text file.
type Attachment struct {
	Name      string
	Path      string
	Kind      string // image | text | pdf | docx
	MIMEType  string
	SizeBytes int64
	Data      []byte // populated for image/pdf
	Text      string // populated for text/docx
}

// ApproxTokens estimates token cost for text attachments.
func (a Attachment) ApproxTokens() int {
	if a.Text == "" {
		return 0
	}
	return (len(a.Text) + 3) / 4
}

// IsBinary returns true when the attachment carries raw bytes for multimodal APIs.
func (a Attachment) IsBinary() bool {
	return a.Kind == "image" || a.Kind == "pdf"
}

// Chip formats one compact chip label for the composer.
func (a Attachment) Chip() string {
	switch a.Kind {
	case "image":
		return fmt.Sprintf("[img: %s · %s]", a.Name, humanBytes(a.SizeBytes))
	case "pdf":
		return fmt.Sprintf("[pdf: %s · %s]", a.Name, humanBytes(a.SizeBytes))
	case "docx":
		return fmt.Sprintf("[docx: %s · ~%d tok]", a.Name, a.ApproxTokens())
	default:
		return fmt.Sprintf("[doc: %s · ~%d tok]", a.Name, a.ApproxTokens())
	}
}

// FormatChips joins attachment chips concisely for display above the input box.
func FormatChips(items []Attachment) string {
	if len(items) == 0 {
		return ""
	}
	parts := make([]string, 0, len(items))
	for _, it := range items {
		parts = append(parts, it.Chip())
	}
	return strings.Join(parts, " ")
}

// FormatTextBlocks formats text/docx attachments into a prompt section.
func FormatTextBlocks(items []Attachment) string {
	var sb strings.Builder
	for _, it := range items {
		if it.Text == "" {
			continue
		}
		fmt.Fprintf(&sb, "\n### Attached: %s\n```\n%s\n```\n", it.Name, strings.TrimRight(it.Text, "\n"))
	}
	return sb.String()
}

// FromPath loads an attachment from disk with strict type and size checks.
func FromPath(path string) (Attachment, error) {
	cleaned := cleanPastedPath(path)
	if cleaned == "" {
		return Attachment{}, errors.New("empty attachment path")
	}
	fi, err := os.Stat(cleaned)
	if err != nil {
		return Attachment{}, err
	}
	if fi.IsDir() {
		return Attachment{}, fmt.Errorf("%s is a directory", cleaned)
	}
	ext := strings.ToLower(filepath.Ext(cleaned))
	name := filepath.Base(cleaned)

	if IsVideoExt(ext) {
		return Attachment{}, fmt.Errorf("video %s is not supported in v1 — attach 1-2 screenshots or a short transcript instead", name)
	}
	if mime, ok := imageMIME(ext); ok {
		if fi.Size() > MaxImageBytes {
			return Attachment{}, fmt.Errorf("image %s exceeds %s limit", name, humanBytes(MaxImageBytes))
		}
		data, err := os.ReadFile(cleaned)
		if err != nil {
			return Attachment{}, err
		}
		return Attachment{Name: name, Path: cleaned, Kind: "image", MIMEType: mime, SizeBytes: fi.Size(), Data: data}, nil
	}
	if ext == ".pdf" {
		if fi.Size() > MaxImageBytes {
			return Attachment{}, fmt.Errorf("pdf %s exceeds %s limit", name, humanBytes(MaxImageBytes))
		}
		data, err := os.ReadFile(cleaned)
		if err != nil {
			return Attachment{}, err
		}
		return Attachment{Name: name, Path: cleaned, Kind: "pdf", MIMEType: "application/pdf", SizeBytes: fi.Size(), Data: data}, nil
	}
	if ext == ".docx" {
		text, err := ExtractDOCXText(cleaned)
		if err != nil {
			return Attachment{}, fmt.Errorf("read docx %s: %w", name, err)
		}
		return Attachment{Name: name, Path: cleaned, Kind: "docx", MIMEType: "text/plain", SizeBytes: fi.Size(), Text: text}, nil
	}

	// Read text/code/config files safely with a 64 KB cap.
	f, err := os.Open(cleaned)
	if err != nil {
		return Attachment{}, err
	}
	defer f.Close()
	buf, err := io.ReadAll(io.LimitReader(f, MaxTextBytes+1))
	if err != nil {
		return Attachment{}, err
	}
	sampleLen := len(buf)
	if sampleLen > 512 {
		sampleLen = 512
	}
	for _, b := range buf[:sampleLen] {
		if b == 0 {
			return Attachment{}, fmt.Errorf("binary file type %q is not supported (supported: images, pdf, docx, text/code)", ext)
		}
	}
	text := string(buf)
	if len(buf) > MaxTextBytes {
		text = string(buf[:MaxTextBytes]) + "\n... [truncated at 64 KB]"
	}
	return Attachment{Name: name, Path: cleaned, Kind: "text", MIMEType: "text/plain", SizeBytes: fi.Size(), Text: text}, nil
}

// ExtractDOCXText extracts plain text from word/document.xml using stdlib zip+xml.
func ExtractDOCXText(path string) (string, error) {
	zr, err := zip.OpenReader(path)
	if err != nil {
		return "", err
	}
	defer zr.Close()
	var docFile *zip.File
	for _, f := range zr.File {
		if f.Name == "word/document.xml" {
			docFile = f
			break
		}
	}
	if docFile == nil {
		return "", errors.New("missing word/document.xml")
	}
	rc, err := docFile.Open()
	if err != nil {
		return "", err
	}
	defer rc.Close()

	dec := xml.NewDecoder(rc)
	var sb strings.Builder
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return "", err
		}
		switch t := tok.(type) {
		case xml.CharData:
			if sb.Len() < MaxTextBytes {
				sb.Write(t)
			}
		case xml.EndElement:
			if t.Name.Local == "p" || t.Name.Local == "tr" {
				sb.WriteByte('\n')
			}
		}
		if sb.Len() >= MaxTextBytes {
			sb.WriteString("\n... [truncated at 64 KB]")
			break
		}
	}
	return strings.TrimSpace(sb.String()), nil
}

// CleanupOld removes cached clipboard attachments older than maxAge.
func CleanupOld(cacheDir string, maxAge time.Duration) {
	entries, err := os.ReadDir(cacheDir)
	if err != nil {
		return
	}
	cutoff := time.Now().Add(-maxAge)
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		if fi, err := e.Info(); err == nil && fi.ModTime().Before(cutoff) {
			_ = os.Remove(filepath.Join(cacheDir, e.Name()))
		}
	}
}

func imageMIME(ext string) (string, bool) {
	switch ext {
	case ".png":
		return "image/png", true
	case ".jpg", ".jpeg":
		return "image/jpeg", true
	case ".webp":
		return "image/webp", true
	case ".gif":
		return "image/gif", true
	default:
		return "", false
	}
}

func cleanPastedPath(raw string) string {
	s := strings.TrimSpace(raw)
	if len(s) >= 2 && ((s[0] == '"' && s[len(s)-1] == '"') || (s[0] == '\'' && s[len(s)-1] == '\'')) {
		s = s[1 : len(s)-1]
	}
	s = strings.TrimPrefix(s, "file://")
	return strings.TrimSpace(s)
}

func humanBytes(n int64) string {
	switch {
	case n >= 1<<20:
		return fmt.Sprintf("%.1fMB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%dKB", n>>10)
	default:
		return fmt.Sprintf("%dB", n)
	}
}
