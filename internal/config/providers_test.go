package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestProviderStoreCRUDAndKeyringIsolation(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "providers.json")
	ks := NewMemoryKeyring()
	s := NewProviderStoreAtPath(path, ks)

	rawKey1 := "sk-super-secret-gemini-key-8a2f"
	rawKey2 := "sk-ant-secret-anthropic-key-c41d"

	// Empty Roles defaults to ["default"], first profile becomes default.
	if err := s.Add(ProviderProfile{
		Name:      "work-gemini",
		Provider:  "gemini",
		Model:     "gemini-2.5-flash",
		KeySource: "keyring",
	}, rawKey1); err != nil {
		t.Fatalf("Add 1: %v", err)
	}

	if err := s.Add(ProviderProfile{
		Name:      "claude-plan",
		Provider:  "anthropic",
		Model:     "claude-sonnet-4-5",
		Roles:     []string{"plan", "review"},
		KeySource: "keyring",
	}, rawKey2); err != nil {
		t.Fatalf("Add 2: %v", err)
	}

	// Duplicate name (case-insensitive) must fail.
	if err := s.Add(ProviderProfile{
		Name:      "WORK-GEMINI",
		Provider:  "gemini",
		Model:     "gemini-2.5-pro",
		KeySource: "keyring",
	}, "other-key"); err == nil {
		t.Fatal("expected duplicate name error")
	}

	// Invalid key source must fail.
	if err := s.Add(ProviderProfile{
		Name:      "bad-src",
		Provider:  "openai",
		Model:     "gpt-4o-mini",
		KeySource: "plaintext",
	}, "x"); err == nil {
		t.Fatal("expected invalid key source error")
	}

	// Raw keys must NEVER appear in providers.json.
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read providers.json: %v", err)
	}
	jsonText := string(b)
	if strings.Contains(jsonText, rawKey1) || strings.Contains(jsonText, rawKey2) {
		t.Fatalf("plaintext API key leaked into providers.json:\n%s", jsonText)
	}

	profiles, err := s.List()
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(profiles) != 2 {
		t.Fatalf("len = %d, want 2", len(profiles))
	}
	p1 := profiles[0]
	if len(p1.Roles) != 1 || p1.Roles[0] != "default" {
		t.Fatalf("p1.Roles = %v, want [default]", p1.Roles)
	}
	if !p1.IsDefault {
		t.Fatal("first profile should be default")
	}
	if p1.MaskedHint != "...8a2f" {
		t.Fatalf("p1.MaskedHint = %q, want ...8a2f", p1.MaskedHint)
	}

	// Secret resolves from MemoryKeyring.
	got, err := ResolveSecret(p1, ks)
	if err != nil || got != rawKey1 {
		t.Fatalf("ResolveSecret = %q, err=%v", got, err)
	}

	// Deleting default removes secret from keyring and promotes remaining profile.
	if err := s.Delete("work-gemini"); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if _, err := ks.Get(p1.ID); err == nil {
		t.Fatal("expected secret to be deleted from keyring")
	}
	remaining, err := s.List()
	if err != nil || len(remaining) != 1 {
		t.Fatalf("remaining = %+v err=%v", remaining, err)
	}
	if !remaining[0].IsDefault || remaining[0].Name != "claude-plan" {
		t.Fatalf("expected claude-plan promoted to default, got %+v", remaining[0])
	}

	// Empty secret rejected on keyring Add.
	if err := s.Add(ProviderProfile{Name: "empty-key", Provider: "openai", KeySource: "keyring"}, ""); err == nil {
		t.Fatal("expected empty keyring secret error")
	}
	// Empty env var rejected on env Add.
	if err := s.Add(ProviderProfile{Name: "empty-env", Provider: "openai", KeySource: "env"}, ""); err == nil {
		t.Fatal("expected empty env var error")
	}
	// Update preserves secret when updateSecret=false.
	upd := remaining[0]
	upd.Model = "claude-opus-4"
	upd.Roles = []string{"plan", "implement"}
	if err := s.Update("claude-plan", upd, "", false); err != nil {
		t.Fatalf("Update preserve secret: %v", err)
	}
	after, found, err := s.FindByName("claude-plan")
	if err != nil || !found || after.Model != "claude-opus-4" {
		t.Fatalf("after update = %+v found=%v err=%v", after, found, err)
	}
	sec, err := ResolveSecret(after, ks)
	if err != nil || sec != rawKey2 {
		t.Fatalf("secret lost after Update: %q err=%v", sec, err)
	}
}
