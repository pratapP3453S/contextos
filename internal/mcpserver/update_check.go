package mcpserver

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

const (
	updateCheckRepo     = "pratapP3453S/contextos"
	updateCheckInterval = 24 * time.Hour
)

type updateCheckCache struct {
	CheckedAt int64  `json:"checked_at"`
	LatestTag string `json:"latest_tag"`
}

func updateCachePath() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".cos", "update-check.json")
}

func isNewerSemver(latest, current string) bool {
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

// cachedUpdateAvailable returns a newer release tag when available, checking
// GitHub Releases at most once every 24h and staying silent on errors/offline.
func cachedUpdateAvailable(ctx context.Context, current string) string {
	if strings.TrimSpace(current) == "" {
		return ""
	}
	now := time.Now().Unix()
	cachePath := updateCachePath()
	if cachePath != "" {
		if raw, err := os.ReadFile(cachePath); err == nil {
			var c updateCheckCache
			if json.Unmarshal(raw, &c) == nil && now-c.CheckedAt < int64(updateCheckInterval.Seconds()) {
				if c.LatestTag != "" && isNewerSemver(c.LatestTag, current) {
					return c.LatestTag
				}
				return ""
			}
		}
	}
	reqCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet,
		"https://api.github.com/repos/"+updateCheckRepo+"/releases/latest", nil)
	if err != nil {
		return ""
	}
	req.Header.Set("User-Agent", "cos-mcp/"+current)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return ""
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return ""
	}
	var rel struct {
		TagName string `json:"tag_name"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&rel); err != nil {
		return ""
	}
	tag := strings.TrimSpace(rel.TagName)
	if tag == "" {
		return ""
	}
	if cachePath != "" {
		if err := os.MkdirAll(filepath.Dir(cachePath), 0o700); err == nil {
			if b, err := json.Marshal(updateCheckCache{CheckedAt: now, LatestTag: tag}); err == nil {
				_ = os.WriteFile(cachePath, b, 0o600)
			}
		}
	}
	if isNewerSemver(tag, current) {
		return tag
	}
	return ""
}
