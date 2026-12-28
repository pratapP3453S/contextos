package attach

import (
	"context"
	"errors"
	"os/exec"
	"runtime"
	"strings"
	"time"
)

// WriteClipboard copies plain UTF-8 text to the OS clipboard using native
// platform utilities (clip.exe on Windows, pbcopy on macOS, wl-copy/xclip on Linux).
func WriteClipboard(text string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		cmd = exec.CommandContext(ctx, "clip.exe")
	case "darwin":
		cmd = exec.CommandContext(ctx, "pbcopy")
	default:
		if _, err := exec.LookPath("wl-copy"); err == nil {
			cmd = exec.CommandContext(ctx, "wl-copy")
		} else if _, err := exec.LookPath("xclip"); err == nil {
			cmd = exec.CommandContext(ctx, "xclip", "-selection", "clipboard")
		} else {
			return errors.New("clipboard tool not found (install wl-clipboard or xclip)")
		}
	}
	cmd.Stdin = strings.NewReader(text)
	if err := cmd.Run(); err != nil {
		return errors.New("could not write to clipboard: " + err.Error())
	}
	return nil
}
