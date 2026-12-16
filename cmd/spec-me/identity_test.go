package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/arthneura/arthneura-market/internal/announce"
)

func env(m map[string]string) func(string) string { return func(k string) string { return m[k] } }

func files(m map[string]string) func(string) ([]byte, error) {
	return func(p string) ([]byte, error) {
		if v, ok := m[p]; ok {
			return []byte(v), nil
		}
		return nil, os.ErrNotExist
	}
}

var (
	seedHex = strings.Repeat("ab", 32)
	didHex  = strings.Repeat("c3", 32)
)

func TestLoadIdentityNothingConfigured(t *testing.T) {
	id, err := loadIdentity(env(nil), files(nil), "/home/x")
	if err != nil || id != nil {
		t.Fatalf("want nil, nil: %v %v", id, err)
	}
}

func TestLoadIdentityFromTheEnvironment(t *testing.T) {
	id, err := loadIdentity(env(map[string]string{"OWNER_DID": "0x" + didHex, "CONTROLLER_SEED": seedHex}), files(nil), "")
	if err != nil {
		t.Fatal(err)
	}
	if id.DID != didHex || id.Seed[0] != 0xab {
		t.Fatalf("unexpected identity: %+v", id)
	}
}

func TestLoadIdentityWithADevSigner(t *testing.T) {
	id, err := loadIdentity(env(map[string]string{"OWNER_DID": didHex, "SIGNER": "alice"}), files(nil), "")
	if err != nil {
		t.Fatal(err)
	}
	want, _ := announce.DevSeed("alice")
	if id.Seed != want {
		t.Fatal("SIGNER=alice must use the alice dev seed")
	}
}

func TestLoadIdentityFromTheOwnerDirectory(t *testing.T) {
	dir := "/owner"
	id, err := loadIdentity(
		env(map[string]string{"OWNER_DIR": dir}),
		files(map[string]string{
			filepath.Join(dir, "owner.did"):       "0x" + didHex + "\n",
			filepath.Join(dir, "controller.seed"): seedHex + "\n",
		}), "")
	if err != nil {
		t.Fatal(err)
	}
	if id.DID != didHex || id.Seed[31] != 0xab {
		t.Fatalf("unexpected identity: %+v", id)
	}
}

func TestLoadIdentityFollowsThePointerFile(t *testing.T) {
	id, err := loadIdentity(env(nil), files(map[string]string{
		"/home/x/.arthneura/owner.dir": "/owner\n",
		"/owner/owner.did":             didHex,
		"/owner/controller.seed":       seedHex,
	}), "/home/x")
	if err != nil {
		t.Fatal(err)
	}
	if id.DID != didHex {
		t.Fatalf("unexpected identity: %+v", id)
	}
}

func TestLoadIdentityEnvironmentBeatsFiles(t *testing.T) {
	other := strings.Repeat("cd", 32)
	id, err := loadIdentity(
		env(map[string]string{"OWNER_DIR": "/owner", "CONTROLLER_SEED": other, "OWNER_DID": didHex}),
		files(map[string]string{"/owner/owner.did": strings.Repeat("11", 32), "/owner/controller.seed": seedHex}), "")
	if err != nil {
		t.Fatal(err)
	}
	if id.DID != didHex || id.Seed[0] != 0xcd {
		t.Fatalf("the environment must win: %+v", id)
	}
}

func TestLoadIdentityHalfAnIdentityIsAnError(t *testing.T) {
	if _, err := loadIdentity(env(map[string]string{"OWNER_DID": didHex}), files(nil), ""); err == nil {
		t.Fatal("a DID without a seed must be an error")
	}
	if _, err := loadIdentity(env(map[string]string{"SIGNER": "bob"}), files(nil), ""); err == nil {
		t.Fatal("a seed without a DID must be an error")
	}
}

func TestLoadIdentityBadSeeds(t *testing.T) {
	if _, err := loadIdentity(env(map[string]string{"OWNER_DID": didHex, "CONTROLLER_SEED": "zz"}), files(nil), ""); err == nil {
		t.Fatal("a bad seed in the environment must be an error")
	}
	if _, err := loadIdentity(
		env(map[string]string{"OWNER_DIR": "/owner"}),
		files(map[string]string{"/owner/owner.did": didHex, "/owner/controller.seed": "abcd"}), ""); err == nil {
		t.Fatal("a bad seed file must be an error")
	}
}
