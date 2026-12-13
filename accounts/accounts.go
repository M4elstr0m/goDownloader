package accounts

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/zalando/go-keyring"
)

const serviceName = "godownloader"

var ErrNotFound = errors.New("account not found")

type Account struct {
	ID       string    `json:"id"`
	Host     string    `json:"host"`
	Username string    `json:"username"`
	Created  time.Time `json:"created"`
}

type SecretStore interface {
	Set(key, secret string) error
	Get(key string) (string, error)
	Delete(key string) error
}

type KeyringStore struct{}

func (KeyringStore) Set(key, secret string) error { return keyring.Set(serviceName, key, secret) }

func (KeyringStore) Get(key string) (string, error) {
	s, err := keyring.Get(serviceName, key)
	if errors.Is(err, keyring.ErrNotFound) {
		return "", ErrNotFound
	}
	return s, err
}

func (KeyringStore) Delete(key string) error {
	err := keyring.Delete(serviceName, key)
	if errors.Is(err, keyring.ErrNotFound) {
		return nil
	}
	return err
}

type MemoryStore struct {
	mu sync.Mutex
	m  map[string]string
}

func (s *MemoryStore) Set(key, secret string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.m == nil {
		s.m = map[string]string{}
	}
	s.m[key] = secret
	return nil
}

func (s *MemoryStore) Get(key string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	v, ok := s.m[key]
	if !ok {
		return "", ErrNotFound
	}
	return v, nil
}

func (s *MemoryStore) Delete(key string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.m, key)
	return nil
}

type Manager struct {
	path  string
	store SecretStore

	mu       sync.Mutex
	accounts []Account
}

func NewManager(path string, store SecretStore) (*Manager, error) {
	m := &Manager{path: path, store: store}
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return m, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(b, &m.accounts); err != nil {
		backup := fmt.Sprintf("%s.corrupt-%d", path, time.Now().Unix())
		if os.Rename(path, backup) != nil {
			return nil, fmt.Errorf("read accounts: %w", err)
		}
		m.accounts = nil
	}
	return m, nil
}

func normalizeHost(h string) string {
	h = strings.ToLower(strings.TrimSpace(h))
	h = strings.TrimPrefix(h, "www.")
	return h
}

func secretKey(id string) string { return "account:" + id }

func (m *Manager) Add(host, username, password string) (Account, error) {
	host = normalizeHost(host)
	if host == "" || username == "" || password == "" {
		return Account{}, errors.New("host, username and password are required")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, a := range m.accounts {
		if a.Host == host && a.Username == username {
			return Account{}, errors.New("this account already exists")
		}
	}
	a := Account{ID: fmt.Sprintf("%d", time.Now().UnixNano()), Host: host, Username: username, Created: time.Now().UTC()}
	if err := m.store.Set(secretKey(a.ID), password); err != nil {
		return Account{}, fmt.Errorf("could not store the password in the system keychain: %w", err)
	}
	m.accounts = append(m.accounts, a)
	if err := m.saveLocked(); err != nil {
		m.store.Delete(secretKey(a.ID))
		m.accounts = m.accounts[:len(m.accounts)-1]
		return Account{}, err
	}
	return a, nil
}

func (m *Manager) List() []Account {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]Account(nil), m.accounts...)
}

func (m *Manager) Remove(id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i, a := range m.accounts {
		if a.ID == id {
			if err := m.store.Delete(secretKey(id)); err != nil {
				return err
			}
			m.accounts = append(m.accounts[:i], m.accounts[i+1:]...)
			return m.saveLocked()
		}
	}
	return ErrNotFound
}

func (m *Manager) Credentials(host string) (string, string, bool) {
	host = normalizeHost(host)
	m.mu.Lock()
	var found *Account
	for i := range m.accounts {
		if m.accounts[i].Host == host {
			found = &m.accounts[i]
			break
		}
	}
	m.mu.Unlock()
	if found == nil {
		return "", "", false
	}
	pw, err := m.store.Get(secretKey(found.ID))
	if err != nil {
		return "", "", false
	}
	return found.Username, pw, true
}

func (m *Manager) saveLocked() error {
	b, err := json.MarshalIndent(m.accounts, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(m.path), 0o755); err != nil {
		return err
	}
	tmp := m.path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, m.path)
}
