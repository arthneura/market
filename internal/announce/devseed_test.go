package announce

import (
	"bytes"
	"testing"

	"github.com/vedhavyas/go-subkey/v2"
	"github.com/vedhavyas/go-subkey/v2/sr25519"
)

func TestDevSeedsMatchTheSubstrateDevKeys(t *testing.T) {
	for name, uri := range map[string]string{"alice": "//Alice", "bob": "//Bob"} {
		t.Run(name, func(t *testing.T) {
			seed, ok := DevSeed(name)
			if !ok {
				t.Fatal("seed missing")
			}
			_, pub, err := Sign(seed, []byte("x"))
			if err != nil {
				t.Fatal(err)
			}
			kp, err := subkey.DeriveKeyPair(sr25519.Scheme{}, uri)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(pub[:], kp.Public()) {
				t.Fatalf("seed for %s does not give the %s key", name, uri)
			}
		})
	}
}

func TestDevSeedUnknownName(t *testing.T) {
	for _, name := range []string{"", "carol", "ALICE", " alice"} {
		if _, ok := DevSeed(name); ok {
			t.Errorf("%q must not be a dev seed", name)
		}
	}
}
