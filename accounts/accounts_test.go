package accounts

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAccountsNeverWritePasswordsToDisk(t *testing.T) {
	path := filepath.Join(t.TempDir(), "accounts.json")
	store := &MemoryStore{}
	m, err := NewManager(path, store)
	if err != nil {
		t.Fatal(err)
	}
	a, err := m.Add("WWW.Example.org", "alice", "s3cret-pw")
	if err != nil {
		t.Fatal(err)
	}
	if a.Host != "example.org" {
		t.Fatalf("host not normalized: %s", a.Host)
	}
	raw, _ := os.ReadFile(path)
	if strings.Contains(string(raw), "s3cret-pw") {
		t.Fatal("password leaked into the accounts file")
	}
	u, p, ok := m.Credentials("example.org")
	if !ok || u != "alice" || p != "s3cret-pw" {
		t.Fatalf("%v %v %v", u, p, ok)
	}
	if _, _, ok := m.Credentials("other.org"); ok {
		t.Fatal("credentials are per host")
	}
	if _, err := m.Add("example.org", "alice", "x"); err == nil {
		t.Fatal("duplicates must be rejected")
	}
	if _, err := m.Add("", "a", "b"); err == nil {
		t.Fatal("incomplete accounts must be rejected")
	}

	again, err := NewManager(path, store)
	if err != nil || len(again.List()) != 1 {
		t.Fatalf("reload: %v %v", again, err)
	}
	if err := again.Remove(a.ID); err != nil {
		t.Fatal(err)
	}
	if _, _, ok := again.Credentials("example.org"); ok {
		t.Fatal("secret must be deleted with the account")
	}
	if err := again.Remove(a.ID); err != ErrNotFound {
		t.Fatalf("%v", err)
	}
}

func TestCorruptAccountsFileIsMovedAside(t *testing.T) {
	path := filepath.Join(t.TempDir(), "accounts.json")
	os.WriteFile(path, []byte("{{{"), 0o600)
	m, err := NewManager(path, &MemoryStore{})
	if err != nil || len(m.List()) != 0 {
		t.Fatalf("%v", err)
	}
	if matches, _ := filepath.Glob(path + ".corrupt-*"); len(matches) != 1 {
		t.Fatal("damaged file must be kept")
	}
	if _, err := m.Add("a.example", "u", "p"); err != nil {
		t.Fatal("must be usable afterwards:", err)
	}
}
