package attach

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/oklog/ulid/v2"
)

// ClipboardResult holds either file/image attachments or plain pasted text.
type ClipboardResult struct {
	Attachments []Attachment
	Text        string
}

// ReadClipboard inspects the OS clipboard for copied files, screenshot images,
// or text (including pasted file paths). Pure Go + OS tools, zero CGO.
func ReadClipboard(cacheDir string) (ClipboardResult, error) {
	if err := os.MkdirAll(cacheDir, 0o755); err != nil {
		return ClipboardResult{}, err
	}
	CleanupOld(cacheDir, 24*time.Hour)

	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
	defer cancel()

	switch runtime.GOOS {
	case "windows":
		return readWindowsClipboard(ctx, cacheDir)
	case "darwin":
		return readDarwinClipboard(ctx, cacheDir)
	default:
		return readLinuxClipboard(ctx, cacheDir)
	}
}

func readWindowsClipboard(ctx context.Context, cacheDir string) (ClipboardResult, error) {
	imgOut := filepath.Join(cacheDir, "clip-"+ulid.Make().String()+".png")
	// Uses built-in .NET clipboard in STA mode: checks file drop list, then image, then text.
	script := fmt.Sprintf(`
Add-Type -AssemblyName System.Windows.Forms
Add-Type -AssemblyName System.Drawing
if ([System.Windows.Forms.Clipboard]::ContainsFileDropList()) {
  Write-Output "__COS_FILES__"
  [System.Windows.Forms.Clipboard]::GetFileDropList() | ForEach-Object { Write-Output $_ }
} elseif ([System.Windows.Forms.Clipboard]::ContainsImage()) {
  $img = [System.Windows.Forms.Clipboard]::GetImage()
  $img.Save('%s', [System.Drawing.Imaging.ImageFormat]::Png)
  $img.Dispose()
  Write-Output "__COS_IMAGE__"
  Write-Output '%s'
} elseif ([System.Windows.Forms.Clipboard]::ContainsText()) {
  Write-Output "__COS_TEXT__"
  [System.Windows.Forms.Clipboard]::GetText()
} else {
  Write-Output "__COS_EMPTY__"
}
`, strings.ReplaceAll(imgOut, "'", "''"), strings.ReplaceAll(imgOut, "'", "''"))

	out, err := exec.CommandContext(ctx, "powershell", "-NoProfile", "-NonInteractive", "-STA", "-Command", script).Output()
	if err != nil {
		return ClipboardResult{}, errors.New("clipboard read unavailable; use /attach <path>")
	}
	return parseTaggedClipboard(string(out))
}

func readDarwinClipboard(ctx context.Context, cacheDir string) (ClipboardResult, error) {
	if _, err := exec.LookPath("pngpaste"); err == nil {
		imgOut := filepath.Join(cacheDir, "clip-"+ulid.Make().String()+".png")
		if err := exec.CommandContext(ctx, "pngpaste", imgOut).Run(); err == nil {
			if a, ferr := FromPath(imgOut); ferr == nil {
				return ClipboardResult{Attachments: []Attachment{a}}, nil
			}
		}
	}
	if out, err := exec.CommandContext(ctx, "osascript", "-e", "POSIX path of (the clipboard as «class furl»)").Output(); err == nil {
		if a, ferr := FromPath(string(out)); ferr == nil {
			return ClipboardResult{Attachments: []Attachment{a}}, nil
		}
	}
	out, err := exec.CommandContext(ctx, "pbpaste").Output()
	if err != nil {
		return ClipboardResult{}, errors.New("clipboard empty or unavailable; use /attach <path>")
	}
	return textOrPathResult(string(out)), nil
}

func readLinuxClipboard(ctx context.Context, cacheDir string) (ClipboardResult, error) {
	if _, err := exec.LookPath("wl-paste"); err == nil {
		if types, err := exec.CommandContext(ctx, "wl-paste", "--list-types").Output(); err == nil {
			t := string(types)
			if strings.Contains(t, "text/uri-list") {
				if uris, uerr := exec.CommandContext(ctx, "wl-paste", "--type", "text/uri-list").Output(); uerr == nil {
					if res, ok := parseFileLines(string(uris)); ok {
						return res, nil
					}
				}
			}
			if strings.Contains(t, "image/png") {
				imgOut := filepath.Join(cacheDir, "clip-"+ulid.Make().String()+".png")
				if data, ierr := exec.CommandContext(ctx, "wl-paste", "--type", "image/png").Output(); ierr == nil && len(data) > 0 {
					if werr := os.WriteFile(imgOut, data, 0o600); werr == nil {
						if a, ferr := FromPath(imgOut); ferr == nil {
							return ClipboardResult{Attachments: []Attachment{a}}, nil
						}
					}
				}
			}
		}
		if out, err := exec.CommandContext(ctx, "wl-paste", "--no-newline").Output(); err == nil {
			return textOrPathResult(string(out)), nil
		}
	}
	if _, err := exec.LookPath("xclip"); err == nil {
		if types, err := exec.CommandContext(ctx, "xclip", "-selection", "clipboard", "-t", "TARGETS", "-o").Output(); err == nil {
			t := string(types)
			if strings.Contains(t, "text/uri-list") {
				if uris, uerr := exec.CommandContext(ctx, "xclip", "-selection", "clipboard", "-t", "text/uri-list", "-o").Output(); uerr == nil {
					if res, ok := parseFileLines(string(uris)); ok {
						return res, nil
					}
				}
			}
			if strings.Contains(t, "image/png") {
				imgOut := filepath.Join(cacheDir, "clip-"+ulid.Make().String()+".png")
				if data, ierr := exec.CommandContext(ctx, "xclip", "-selection", "clipboard", "-t", "image/png", "-o").Output(); ierr == nil && len(data) > 0 {
					if werr := os.WriteFile(imgOut, data, 0o600); werr == nil {
						if a, ferr := FromPath(imgOut); ferr == nil {
							return ClipboardResult{Attachments: []Attachment{a}}, nil
						}
					}
				}
			}
		}
		if out, err := exec.CommandContext(ctx, "xclip", "-selection", "clipboard", "-o").Output(); err == nil {
			return textOrPathResult(string(out)), nil
		}
	}
	return ClipboardResult{}, errors.New("clipboard tool not found (install wl-clipboard or xclip, or use /attach <path>)")
}

func parseTaggedClipboard(raw string) (ClipboardResult, error) {
	raw = strings.TrimPrefix(raw, "\xef\xbb\xbf")
	lines := strings.Split(strings.ReplaceAll(raw, "\r\n", "\n"), "\n")
	if len(lines) == 0 {
		return ClipboardResult{}, errors.New("clipboard is empty")
	}
	header := strings.TrimSpace(lines[0])
	rest := strings.Join(lines[1:], "\n")
	switch header {
	case "__COS_FILES__", "__COS_IMAGE__":
		if res, ok := parseFileLines(rest); ok {
			return res, nil
		}
		return ClipboardResult{}, errors.New("clipboard files could not be read; use /attach <path>")
	case "__COS_TEXT__":
		return textOrPathResult(strings.TrimRight(rest, "\n")), nil
	default:
		return ClipboardResult{}, errors.New("clipboard is empty")
	}
}

func parseFileLines(raw string) (ClipboardResult, bool) {
	var atts []Attachment
	for _, line := range strings.Split(strings.ReplaceAll(raw, "\r\n", "\n"), "\n") {
		p := cleanPastedPath(line)
		if p == "" || strings.HasPrefix(p, "#") {
			continue
		}
		if a, err := FromPath(p); err == nil {
			atts = append(atts, a)
		}
	}
	if len(atts) == 0 {
		return ClipboardResult{}, false
	}
	return ClipboardResult{Attachments: atts}, true
}

func textOrPathResult(text string) ClipboardResult {
	p := cleanPastedPath(text)
	if p != "" && !strings.ContainsAny(p, "\r\n") {
		if fi, err := os.Stat(p); err == nil && !fi.IsDir() {
			if a, ferr := FromPath(p); ferr == nil {
				return ClipboardResult{Attachments: []Attachment{a}}
			}
		}
	}
	return ClipboardResult{Text: text}
}
