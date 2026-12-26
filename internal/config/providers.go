package config

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
)

// ProviderProfile is the metadata for one saved AI provider key.
type ProviderProfile struct {
	ID         string   `json:"id"`
	Name       string   `json:"name"`
	Provider   string   `json:"provider"`
	Model      string   `json:"model"`
	Roles      []string `json:"roles"`
	KeySource  string   `json:"key_source"`
	EnvVar     string   `json:"env_var,omitempty"`
	MaskedHint string   `json:"masked_hint"`
	IsDefault  bool     `json:"is_default"`
	CreatedAt  int64    `json:"created_at"`
}

// ProviderStore manages the global providers.json file.
type ProviderStore struct {
	path string
	ks   SecretStore
}

// NewProviderStore creates a store backed by the global config dir.
func NewProviderStore(ks SecretStore) (*ProviderStore, error) {
	if ks == nil {
		ks = OSKeyring{}
	}
	dir, err := os.UserConfigDir()
	if err != nil || dir == "" {
		home, herr := os.UserHomeDir()
		if herr != nil {
			return nil, herr
		}
		dir = filepath.Join(home, ".cos")
	} else {
		dir = filepath.Join(dir, "cos")
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	return &ProviderStore{path: filepath.Join(dir, "providers.json"), ks: ks}, nil
}

// NewProviderStoreAtPath creates a store at a specific path (for tests).
func NewProviderStoreAtPath(path string, ks SecretStore) *ProviderStore {
	if ks == nil {
		ks = OSKeyring{}
	}
	return &ProviderStore{path: path, ks: ks}
}

// load reads the providers file.
func (s *ProviderStore) load() ([]ProviderProfile, error) {
	b, err := os.ReadFile(s.path)
	if err != nil {
		if os.IsNotExist(err) {
			return []ProviderProfile{}, nil
		}
		return nil, err
	}
	var profiles []ProviderProfile
	if err := json.Unmarshal(b, &profiles); err != nil {
		return nil, err
	}
	return profiles, nil
}

// save writes the providers file atomically.
func (s *ProviderStore) save(profiles []ProviderProfile) error {
	if err := os.MkdirAll(filepath.Dir(s.path), 0o700); err != nil {
		return err
	}
	b, err := json.MarshalIndent(profiles, "", "  ")
	if err != nil {
		return err
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.path)
}

// List returns all profiles.
func (s *ProviderStore) List() ([]ProviderProfile, error) {
	return s.load()
}

// Add adds a new profile. Rejects duplicate names (case-insensitive).
func (s *ProviderStore) Add(p ProviderProfile, secret string) error {
	p.Name = strings.TrimSpace(p.Name)
	if p.Name == "" {
		return fmt.Errorf("name is required")
	}
	if p.Provider == "" {
		return fmt.Errorf("provider is required")
	}
	if p.KeySource == "" {
		p.KeySource = "keyring"
	}
	if p.KeySource != "keyring" && p.KeySource != "env" {
		return fmt.Errorf("invalid key source: %s", p.KeySource)
	}
	if len(p.Roles) == 0 {
		p.Roles = []string{"default"}
	}
	if p.ID == "" {
		p.ID = uuid.NewString()
	}
	if p.CreatedAt == 0 {
		p.CreatedAt = time.Now().Unix()
	}
	// masked hint
	if p.KeySource == "keyring" {
		if strings.TrimSpace(secret) == "" {
			return fmt.Errorf("API key is required for keyring storage")
		}
		if len(secret) >= 4 {
			p.MaskedHint = "..." + secret[len(secret)-4:]
		} else {
			p.MaskedHint = "..."
		}
	} else if p.KeySource == "env" {
		p.EnvVar = strings.TrimSpace(p.EnvVar)
		if p.EnvVar == "" {
			return fmt.Errorf("environment variable name is required for env key source")
		}
		p.MaskedHint = p.EnvVar
	}
	profiles, err := s.load()
	if err != nil {
		return err
	}
	for _, existing := range profiles {
		if strings.EqualFold(existing.Name, p.Name) {
			return fmt.Errorf("duplicate profile name: %s", p.Name)
		}
	}
	// first profile becomes default
	if len(profiles) == 0 {
		p.IsDefault = true
	}
	// store secret
	if p.KeySource == "keyring" {
		if err := s.ks.Set(p.ID, secret); err != nil {
			return err
		}
	}
	profiles = append(profiles, p)
	return s.save(profiles)
}

// Update updates an existing profile by name (case-insensitive). When
// updateSecret is false and KeySource is keyring, the stored secret is kept.
func (s *ProviderStore) Update(oldName string, p ProviderProfile, secret string, updateSecret bool) error {
	p.Name = strings.TrimSpace(p.Name)
	if p.Name == "" {
		return fmt.Errorf("name is required")
	}
	if p.Provider == "" {
		return fmt.Errorf("provider is required")
	}
	if p.KeySource == "" {
		p.KeySource = "keyring"
	}
	if p.KeySource != "keyring" && p.KeySource != "env" {
		return fmt.Errorf("invalid key source: %s", p.KeySource)
	}
	if len(p.Roles) == 0 {
		p.Roles = []string{"default"}
	}
	profiles, err := s.load()
	if err != nil {
		return err
	}
	idx := -1
	for i, existing := range profiles {
		if strings.EqualFold(existing.Name, oldName) {
			idx = i
			continue
		}
		if strings.EqualFold(existing.Name, p.Name) {
			return fmt.Errorf("duplicate profile name: %s", p.Name)
		}
	}
	if idx == -1 {
		return fmt.Errorf("profile not found: %s", oldName)
	}
	old := profiles[idx]
	p.ID = old.ID
	p.IsDefault = old.IsDefault
	p.CreatedAt = old.CreatedAt

	if p.KeySource == "keyring" {
		if updateSecret || old.KeySource != "keyring" {
			if strings.TrimSpace(secret) == "" {
				return fmt.Errorf("API key is required for keyring storage")
			}
			if err := s.ks.Set(p.ID, secret); err != nil {
				return err
			}
			if len(secret) >= 4 {
				p.MaskedHint = "..." + secret[len(secret)-4:]
			} else {
				p.MaskedHint = "..."
			}
		} else {
			p.MaskedHint = old.MaskedHint
		}
	} else {
		p.EnvVar = strings.TrimSpace(p.EnvVar)
		if p.EnvVar == "" {
			return fmt.Errorf("environment variable name is required for env key source")
		}
		if old.KeySource == "keyring" {
			_ = s.ks.Delete(old.ID)
		}
		p.MaskedHint = p.EnvVar
	}
	profiles[idx] = p
	return s.save(profiles)
}

// Delete removes a profile and its secret.
func (s *ProviderStore) Delete(name string) error {
	profiles, err := s.load()
	if err != nil {
		return err
	}
	idx := -1
	for i, p := range profiles {
		if strings.EqualFold(p.Name, name) {
			idx = i
			break
		}
	}
	if idx == -1 {
		return fmt.Errorf("profile not found: %s", name)
	}
	p := profiles[idx]
	if p.KeySource == "keyring" {
		_ = s.ks.Delete(p.ID)
	}
	wasDefault := p.IsDefault
	profiles = append(profiles[:idx], profiles[idx+1:]...)
	if wasDefault && len(profiles) > 0 {
		profiles[0].IsDefault = true
	}
	return s.save(profiles)
}

// SetDefault marks a profile as default.
func (s *ProviderStore) SetDefault(name string) error {
	profiles, err := s.load()
	if err != nil {
		return err
	}
	found := false
	for i := range profiles {
		if strings.EqualFold(profiles[i].Name, name) {
			profiles[i].IsDefault = true
			found = true
		} else {
			profiles[i].IsDefault = false
		}
	}
	if !found {
		return fmt.Errorf("profile not found: %s", name)
	}
	return s.save(profiles)
}

// SetRoles sets the roles for a profile.
func (s *ProviderStore) SetRoles(name string, roles []string) error {
	if len(roles) == 0 {
		roles = []string{"default"}
	}
	profiles, err := s.load()
	if err != nil {
		return err
	}
	found := false
	for i := range profiles {
		if strings.EqualFold(profiles[i].Name, name) {
			profiles[i].Roles = roles
			found = true
		}
	}
	if !found {
		return fmt.Errorf("profile not found: %s", name)
	}
	return s.save(profiles)
}

// ResolveSecret returns the API key for a profile.
func ResolveSecret(p ProviderProfile, ks SecretStore) (string, error) {
	if p.KeySource == "env" {
		return os.Getenv(p.EnvVar), nil
	}
	if ks == nil {
		ks = OSKeyring{}
	}
	return ks.Get(p.ID)
}

// FindByName returns a profile by name.
func (s *ProviderStore) FindByName(name string) (ProviderProfile, bool, error) {
	profiles, err := s.load()
	if err != nil {
		return ProviderProfile{}, false, err
	}
	for _, p := range profiles {
		if strings.EqualFold(p.Name, name) {
			return p, true, nil
		}
	}
	return ProviderProfile{}, false, nil
}

// Sorted returns profiles sorted by name.
func Sorted(profiles []ProviderProfile) []ProviderProfile {
	out := append([]ProviderProfile{}, profiles...)
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}