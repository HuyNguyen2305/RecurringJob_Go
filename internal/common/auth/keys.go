package auth

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"regexp"
	"strings"
)

// What a key may do.
const (
	AccessFull   = "full"   // every route
	AccessVisits = "visits" // GET /visits only
)

var (
	keyName    = regexp.MustCompile(`^[A-Za-z0-9._-]{1,64}$`)
	schemaName = regexp.MustCompile(`^[a-z_][a-z0-9_]{0,62}$`)
)

// Key is one person's or program's access to one tenant. Only the hash of the
// secret is kept.
type Key struct {
	Name   string
	Schema string
	Access string
	Hash   [sha256.Size]byte
}

func (k Key) validate() error {
	switch {
	case !keyName.MatchString(k.Name):
		return errors.New("the name must be 1-64 letters, digits, dots, dashes or underscores")
	case !schemaName.MatchString(k.Schema):
		return errors.New("the business must be a lowercase schema name")
	case k.Access != AccessFull && k.Access != AccessVisits:
		return errors.New("the access must be full or visits")
	}
	return nil
}

// ParseKeys reads API_KEYS: comma-separated name:schema:access:hash entries,
// the hash being the SHA-256 of the key in hex. No key at all is an error, so
// a forgotten setting cannot leave the API open. Errors never quote an entry,
// which may hold a key pasted in place of its hash.
func ParseKeys(s string) ([]Key, error) {
	var keys []Key
	names, hashes := map[string]bool{}, map[[sha256.Size]byte]bool{}
	for i, entry := range strings.Split(s, ",") {
		if entry = strings.TrimSpace(entry); entry == "" {
			continue
		}
		parts := strings.Split(entry, ":")
		if len(parts) != 4 {
			return nil, fmt.Errorf("API_KEYS entry %d: want name:schema:access:hash", i+1)
		}
		k := Key{Name: parts[0], Schema: parts[1], Access: parts[2]}
		if err := k.validate(); err != nil {
			return nil, fmt.Errorf("API_KEYS entry %d: %w", i+1, err)
		}
		hash, err := hex.DecodeString(parts[3])
		if err != nil || len(hash) != sha256.Size {
			return nil, fmt.Errorf("API_KEYS entry %d: the hash must be 64 hex digits", i+1)
		}
		copy(k.Hash[:], hash)
		if names[k.Name] || hashes[k.Hash] {
			return nil, fmt.Errorf("API_KEYS entry %d: its name or key is already used", i+1)
		}
		names[k.Name], hashes[k.Hash] = true, true
		keys = append(keys, k)
	}
	if len(keys) == 0 {
		return nil, errors.New("API_KEYS is required; make a key with: go run ./cmd/apikey -name NAME -schema SCHEMA")
	}
	return keys, nil
}

// NewKey makes a random key and the API_KEYS entry that admits it.
func NewKey(name, schema, access string) (key, entry string, err error) {
	if err := (Key{Name: name, Schema: schema, Access: access}).validate(); err != nil {
		return "", "", err
	}
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", "", err
	}
	key = base64.RawURLEncoding.EncodeToString(raw)
	return key, fmt.Sprintf("%s:%s:%s:%x", name, schema, access, sha256.Sum256([]byte(key))), nil
}
