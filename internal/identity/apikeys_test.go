package identity

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/VVivid/TrackApplyEasy/internal/store"
)

func TestAPIKeyFile(t *testing.T) {
	file := filepath.Join(t.TempDir(), "api-keys.json")
	if keys, err := loadAPIKeys(file); err != nil || len(keys) != 0 {
		t.Fatalf("a missing file means no keys: %v %v", keys, err)
	}
	if err := os.WriteFile(file, []byte(`[{"name":"a","subject":"s","scopes":["trackapplyeasy:read"],"sha256":"`+strings.Repeat("ab", 32)+`"}]`), 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := loadAPIKeys(file); err == nil {
		t.Fatal("a file that others can read was accepted")
	}
	if err := os.Chmod(file, 0600); err != nil {
		t.Fatal(err)
	}
	keys, err := loadAPIKeys(file)
	if err != nil || len(keys) != 1 || validateAPIKeys(keys) != nil {
		t.Fatalf("valid file: %v %v", keys, err)
	}
	if err := os.WriteFile(file, []byte(`{"name":"a"}`), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := loadAPIKeys(file); err == nil {
		t.Fatal("a malformed file was accepted")
	}
}

func TestAPIKeyValidation(t *testing.T) {
	valid := APIKey{Name: "a", Subject: "s", Scopes: []string{store.Read}, SHA256: strings.Repeat("ab", 32)}
	for name, change := range map[string]func(*APIKey){
		"no name":       func(k *APIKey) { k.Name = "" },
		"no subject":    func(k *APIKey) { k.Subject = "" },
		"no scope":      func(k *APIKey) { k.Scopes = nil },
		"unknown scope": func(k *APIKey) { k.Scopes = []string{"openid"} },
		"short hash":    func(k *APIKey) { k.SHA256 = "ab" },
		"upper case":    func(k *APIKey) { k.SHA256 = strings.Repeat("AB", 32) },
	} {
		k := valid
		change(&k)
		if validateAPIKeys([]APIKey{k}) == nil {
			t.Errorf("%s was accepted", name)
		}
	}
	if validateAPIKeys([]APIKey{valid, valid}) == nil {
		t.Error("the same key twice was accepted")
	}
}
