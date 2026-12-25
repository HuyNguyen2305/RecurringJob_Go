package auth_test

import (
	"crypto/sha256"
	"strings"
	"testing"

	"recurringjob/internal/common/auth"
)

func TestNewKeyRoundTrip(t *testing.T) {
	key, entry, err := auth.NewKey("anna", "tenant_a", auth.AccessFull)
	if err != nil {
		t.Fatal(err)
	}
	other, second, err := auth.NewKey("portal", "tenant_b", auth.AccessVisits)
	if err != nil {
		t.Fatal(err)
	}
	if key == other || len(key) < 43 || strings.Contains(entry, key) {
		t.Fatalf("keys %q %q entry %q", key, other, entry)
	}
	keys, err := auth.ParseKeys(" " + entry + " , " + second + ",")
	if err != nil || len(keys) != 2 {
		t.Fatalf("%v %v", keys, err)
	}
	if keys[0] != (auth.Key{Name: "anna", Schema: "tenant_a", Access: auth.AccessFull, Hash: sha256.Sum256([]byte(key))}) {
		t.Fatalf("got %+v", keys[0])
	}
	if keys[1].Name != "portal" || keys[1].Schema != "tenant_b" || keys[1].Access != auth.AccessVisits {
		t.Fatalf("got %+v", keys[1])
	}
	for _, bad := range [][3]string{{"", "tenant_a", "full"}, {"a:b", "tenant_a", "full"}, {"a\nb", "tenant_a", "full"}, {"anna", "Tenant", "full"}, {"anna", "tenant_a", "admin"}} {
		if _, _, err := auth.NewKey(bad[0], bad[1], bad[2]); err == nil {
			t.Errorf("%q: no error", bad)
		}
	}
}

func TestParseKeysRefuses(t *testing.T) {
	hash, hash2 := strings.Repeat("ab", 32), strings.Repeat("cd", 32)
	for name, value := range map[string]string{
		"nothing":            "",
		"only separators":    " , ,",
		"a missing part":     "anna:tenant_a:" + hash,
		"an unknown access":  "anna:tenant_a:admin:" + hash,
		"a bad business":     `anna:x";drop:full:` + hash,
		"no name":            ":tenant_a:full:" + hash,
		"a short hash":       "anna:tenant_a:full:abcd",
		"the key, not hash":  "anna:tenant_a:full:super-secret-key",
		"the same name":      "anna:tenant_a:full:" + hash + ",anna:tenant_b:full:" + hash2,
		"the same key twice": "anna:tenant_a:full:" + hash + ",bob:tenant_b:full:" + hash,
	} {
		_, err := auth.ParseKeys(value)
		if err == nil {
			t.Errorf("%s: no error", name)
		} else if strings.Contains(err.Error(), "super-secret-key") {
			t.Errorf("%s: the error shows the key: %v", name, err)
		}
	}
}
