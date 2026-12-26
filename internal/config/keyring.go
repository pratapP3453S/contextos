package config

import (
	"fmt"
	"sync"

	keyring "github.com/zalando/go-keyring"
)

// SecretStore is the tiny interface for reading/writing secrets. It wraps the
// OS keyring in production and a simple in-memory map in tests.
type SecretStore interface {
	Set(account, secret string) error
	Get(account string) (string, error)
	Delete(account string) error
}

// ServiceName is the keyring service name used by cos.
const ServiceName = "contextos-cos"

// OSKeyring wraps github.com/zalando/go-keyring.
type OSKeyring struct{}

// Set stores a secret in the OS keyring.
func (OSKeyring) Set(account, secret string) error {
	return keyring.Set(ServiceName, account, secret)
}

// Get reads a secret from the OS keyring.
func (OSKeyring) Get(account string) (string, error) {
	return keyring.Get(ServiceName, account)
}

// Delete removes a secret from the OS keyring.
func (OSKeyring) Delete(account string) error {
	return keyring.Delete(ServiceName, account)
}

// MemoryKeyring is an in-memory SecretStore for offline tests.
type MemoryKeyring struct {
	mu      sync.Mutex
	secrets map[string]string
}

// NewMemoryKeyring creates an empty in-memory keyring.
func NewMemoryKeyring() *MemoryKeyring {
	return &MemoryKeyring{secrets: map[string]string{}}
}

// Set stores a secret in memory.
func (m *MemoryKeyring) Set(account, secret string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.secrets[account] = secret
	return nil
}

// Get reads a secret from memory.
func (m *MemoryKeyring) Get(account string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	v, ok := m.secrets[account]
	if !ok {
		return "", fmt.Errorf("secret not found: %s", account)
	}
	return v, nil
}

// Delete removes a secret from memory.
func (m *MemoryKeyring) Delete(account string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.secrets, account)
	return nil
}