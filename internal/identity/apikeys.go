package identity

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"regexp"
	"slices"
	"strings"

	"github.com/VVivid/TrackApplyEasy/internal/store"
)

// apiKeyFormat is "tae_" and 32 random bytes in unpadded base64url. The fixed
// length rules out keys that a person made up, so an unsalted hash is enough.
var apiKeyFormat = regexp.MustCompile(`^tae_[A-Za-z0-9_-]{43}$`)

// APIKey lets one program use /api/v1 for one enrolled owner. The server holds
// only the SHA-256 of the key.
type APIKey struct {
	Name    string   `json:"name"`
	Subject string   `json:"subject"`
	Scopes  []string `json:"scopes"`
	SHA256  string   `json:"sha256"`
}

func loadAPIKeys(path string) ([]APIKey, error) {
	if path == "" {
		return nil, nil
	}
	if _, err := os.Stat(path); errors.Is(err, fs.ErrNotExist) {
		return nil, nil // API keys are optional.
	}
	raw, err := PrivateFile(path)
	if err != nil {
		return nil, err
	}
	var keys []APIKey
	if json.Unmarshal(raw, &keys) != nil {
		return nil, fmt.Errorf("a JSON list is required")
	}
	return keys, nil
}

func validateAPIKeys(keys []APIKey) error {
	if len(keys) > 16 {
		return fmt.Errorf("at most 16 API keys are allowed")
	}
	for i, k := range keys {
		sum, err := hex.DecodeString(k.SHA256)
		if err != nil || len(sum) != sha256.Size || strings.ToLower(k.SHA256) != k.SHA256 ||
			!identifier(k.Name) || !identifier(k.Subject) || len(k.Scopes) == 0 ||
			!validScopes(strings.Join(k.Scopes, " "), false) {
			return fmt.Errorf("API key %d requires a name, subject, known scopes and a lowercase hex SHA-256", i+1)
		}
		if slices.ContainsFunc(keys[:i], func(o APIKey) bool { return o.Name == k.Name || o.SHA256 == k.SHA256 }) {
			return fmt.Errorf("API key names and hashes must be distinct")
		}
	}
	return nil
}

// apiKey authenticates a program by its Authorization header.
func (m *Manager) apiKey(ctx context.Context, headers []string) (Principal, error) {
	if len(headers) != 1 {
		return Principal{}, ErrUnauthenticated
	}
	key, ok := strings.CutPrefix(headers[0], "Bearer ")
	if !ok || !apiKeyFormat.MatchString(key) {
		return Principal{}, ErrUnauthenticated
	}
	digest := sha256.Sum256([]byte(key))
	sum := []byte(hex.EncodeToString(digest[:]))
	for _, k := range m.cfg.APIKeys {
		if subtle.ConstantTimeCompare(sum, []byte(k.SHA256)) != 1 {
			continue
		}
		o, err := m.store.Owner(ctx, m.cfg.Issuer, k.Subject)
		if errors.Is(err, store.ErrNotFound) {
			return Principal{}, ErrUnauthenticated
		}
		if err != nil {
			return Principal{}, ErrUnavailable
		}
		return Principal{Actor: store.Actor{Owner: o.ID, Scopes: slices.Clone(k.Scopes)}, Issuer: m.cfg.Issuer, Subject: k.Subject, Client: k.Name, Label: o.Label}, nil
	}
	return Principal{}, ErrUnauthenticated
}
