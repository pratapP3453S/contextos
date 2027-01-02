package cli

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"
)

const releaseRepo = "pratapP3453S/contextos"

type ghRelease struct {
	TagName string `json:"tag_name"`
}

// CheckLatestRelease checks GitHub Releases for a version newer than current.
func CheckLatestRelease(ctx context.Context, current string) (latest string, hasUpdate bool, err error) {
	reqCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet,
		"https://api.github.com/repos/"+releaseRepo+"/releases/latest", nil)
	if err != nil {
		return "", false, err
	}
	req.Header.Set("User-Agent", "cos-cli/"+current)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", false, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", false, fmt.Errorf("release check HTTP %d", resp.StatusCode)
	}
	var rel ghRelease
	if err := json.NewDecoder(resp.Body).Decode(&rel); err != nil {
		return "", false, err
	}
	tag := strings.TrimSpace(rel.TagName)
	if tag == "" {
		return "", false, nil
	}
	return tag, isNewerVersion(tag, current), nil
}

// isNewerVersion reports whether latest > current using simple semver numbers.
func isNewerVersion(latest, current string) bool {
	parse := func(v string) [3]int {
		v = strings.TrimPrefix(strings.TrimSpace(v), "v")
		if i := strings.IndexAny(v, "-+"); i >= 0 {
			v = v[:i]
		}
		parts := strings.Split(v, ".")
		var out [3]int
		for i := 0; i < 3 && i < len(parts); i++ {
			n, _ := strconv.Atoi(parts[i])
			out[i] = n
		}
		return out
	}
	a, b := parse(latest), parse(current)
	for i := 0; i < 3; i++ {
		if a[i] != b[i] {
			return a[i] > b[i]
		}
	}
	return false
}

// RunSelfUpdate downloads the latest matching binary, verifies SHA256, and
// cleanly replaces the running cos executable in-place without leaving copies.
func RunSelfUpdate(ctx context.Context, current string) (string, error) {
	tag, hasUpdate, err := CheckLatestRelease(ctx, current)
	if err != nil {
		return "", fmt.Errorf("check update: %w", err)
	}
	if tag == "" {
		return "", fmt.Errorf("no release found on GitHub")
	}
	if !hasUpdate {
		return fmt.Sprintf("ContextOS is already up to date (%s).", current), nil
	}

	ext := "tar.gz"
	binName := "cos"
	switch runtime.GOOS + "/" + runtime.GOARCH {
	case "windows/amd64":
		ext = "zip"
		binName = "cos.exe"
	case "darwin/arm64", "linux/amd64":
		ext = "tar.gz"
		binName = "cos"
	default:
		return "", fmt.Errorf("no prebuilt binary for %s/%s — run: go install github.com/%s/cmd/cos@latest", runtime.GOOS, runtime.GOARCH, releaseRepo)
	}

	base := fmt.Sprintf("https://github.com/%s/releases/download/%s", releaseRepo, tag)
	asset := fmt.Sprintf("cos_%s_%s_%s.%s", tag, runtime.GOOS, runtime.GOARCH, ext)
	shaURL := fmt.Sprintf("%s/cos_%s_%s_%s.sha256", base, tag, runtime.GOOS, runtime.GOARCH)

	tmpDir, err := os.MkdirTemp("", "cos-update-*")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(tmpDir)

	archivePath := filepath.Join(tmpDir, asset)
	if err := downloadFile(ctx, base+"/"+asset, archivePath); err != nil {
		return "", fmt.Errorf("download %s: %w", asset, err)
	}

	if expected, serr := fetchExpectedSHA256(ctx, shaURL); serr == nil && expected != "" {
		actual, herr := fileSHA256(archivePath)
		if herr != nil {
			return "", herr
		}
		if !strings.EqualFold(expected, actual) {
			return "", fmt.Errorf("SHA256 mismatch: expected %s, got %s", expected, actual)
		}
	}

	newBinPath := filepath.Join(tmpDir, binName)
	if ext == "zip" {
		err = extractFromZip(archivePath, binName, newBinPath)
	} else {
		err = extractFromTarGz(archivePath, binName, newBinPath)
	}
	if err != nil {
		return "", err
	}

	exePath, err := os.Executable()
	if err != nil {
		return "", err
	}
	if resolved, rerr := filepath.EvalSymlinks(exePath); rerr == nil {
		exePath = resolved
	}

	if err := replaceBinaryInPlace(newBinPath, exePath); err != nil {
		return "", fmt.Errorf("replace %s: %w", exePath, err)
	}
	skillNote := refreshInstalledSkills(ctx, exePath)
	msg := fmt.Sprintf("Updated ContextOS %s → %s (%s). Restart cos / your IDE to use the new version.", current, tag, exePath)
	if skillNote != "" {
		msg += "\n" + skillNote
	}
	return msg, nil
}

// refreshInstalledSkills runs the newly installed binary's skill installer ONLY
// when at least one detected AI tool folder already has a ContextOS skill.
func refreshInstalledSkills(ctx context.Context, exePath string) string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	hasAny := false
	for _, t := range detectedSkillTargets(home) {
		for _, name := range []string{"cos", "cos-web", "cos-orchestrator"} {
			if _, serr := os.Stat(filepath.Join(t.dir, name, "SKILL.md")); serr == nil {
				hasAny = true
				break
			}
		}
		if hasAny {
			break
		}
	}
	if !hasAny {
		return ""
	}
	runCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if err := exec.CommandContext(runCtx, exePath, "skill", "install", "--global").Run(); err != nil {
		return "Tip: run 'cos skill install --global' to refresh your slash-command skills."
	}
	return "Refreshed installed ContextOS slash-command skills (/cos, /cos-web, /cos-orchestrator)."
}

func downloadFile(ctx context.Context, url, dest string) error {
	reqCtx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "cos-cli/"+Version)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	f, err := os.Create(dest)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = io.Copy(f, resp.Body)
	return err
}

func fetchExpectedSHA256(ctx context.Context, url string) (string, error) {
	reqCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, url, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "cos-cli/"+Version)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if err != nil {
		return "", err
	}
	fields := strings.Fields(string(data))
	if len(fields) == 0 {
		return "", nil
	}
	return strings.ToLower(strings.TrimSpace(fields[0])), nil
}

func fileSHA256(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func extractFromZip(zipPath, targetName, destPath string) error {
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		return err
	}
	defer zr.Close()
	for _, f := range zr.File {
		if !strings.EqualFold(filepath.Base(f.Name), targetName) {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return err
		}
		defer rc.Close()
		out, err := os.OpenFile(destPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
		if err != nil {
			return err
		}
		_, err = io.Copy(out, rc)
		cerr := out.Close()
		if err != nil {
			return err
		}
		return cerr
	}
	return fmt.Errorf("%s not found in zip archive", targetName)
}

func extractFromTarGz(tgzPath, targetName, destPath string) error {
	f, err := os.Open(tgzPath)
	if err != nil {
		return err
	}
	defer f.Close()
	gzr, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	defer gzr.Close()
	tr := tar.NewReader(gzr)
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		if filepath.Base(hdr.Name) != targetName || hdr.Typeflag != tar.TypeReg {
			continue
		}
		out, err := os.OpenFile(destPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
		if err != nil {
			return err
		}
		_, err = io.Copy(out, tr)
		cerr := out.Close()
		if err != nil {
			return err
		}
		return cerr
	}
	return fmt.Errorf("%s not found in tar.gz archive", targetName)
}

func replaceBinaryInPlace(srcPath, targetPath string) error {
	backupPath := targetPath + ".old"
	_ = os.Remove(backupPath)

	// Stage beside target first so final rename is atomic on the same volume.
	stagePath := targetPath + ".new"
	_ = os.Remove(stagePath)
	if err := copyFile(srcPath, stagePath, 0o755); err != nil {
		return err
	}

	if err := os.Rename(targetPath, backupPath); err != nil {
		// If target doesn't exist yet, just rename staged file in place.
		if !os.IsNotExist(err) {
			_ = os.Remove(stagePath)
			return err
		}
	}
	if err := os.Rename(stagePath, targetPath); err != nil {
		_ = os.Rename(backupPath, targetPath)
		_ = os.Remove(stagePath)
		return err
	}
	_ = os.Remove(backupPath) // May remain on Windows until current process exits.
	return nil
}

func copyFile(src, dst string, mode os.FileMode) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

func newUpdateCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "update",
		Short: "Download and cleanly install the latest ContextOS release",
		RunE: func(cmd *cobra.Command, args []string) error {
			msg, err := RunSelfUpdate(cmd.Context(), Version)
			if err != nil {
				return err
			}
			fmt.Fprintln(cmd.OutOrStdout(), msg)
			return nil
		},
	}
}
