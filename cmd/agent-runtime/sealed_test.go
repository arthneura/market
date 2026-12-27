package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSealedState(t *testing.T) {
	path := sealedPath(t.TempDir(), 7)
	if _, ok, err := loadSealed(path); ok || err != nil {
		t.Fatalf("missing file: ok=%v err=%v", ok, err)
	}
	want := sealedState{KeyHash: "aa", EncRoot: "bb", TotalChunks: 3}
	if err := saveSealed(path, want); err != nil {
		t.Fatal(err)
	}
	got, ok, err := loadSealed(path)
	if !ok || err != nil || got != want {
		t.Fatalf("got %+v ok=%v err=%v", got, ok, err)
	}
	if left, _ := filepath.Glob(filepath.Join(filepath.Dir(path), "tmp-*")); len(left) != 0 {
		t.Fatalf("temp files left: %v", left)
	}
	if err := os.WriteFile(path, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, ok, err := loadSealed(path); !ok || err == nil {
		t.Fatal("a broken file must be an error, not a plain deal")
	}
}

func TestOutputValue(t *testing.T) {
	out := "WARNING: x\nENC_ROOT=ab\nKEY_HASH=cd\n"
	if outputValue(out, "KEY_HASH") != "cd" || outputValue(out, "ROOT") != "" {
		t.Fatal("wrong value")
	}
}
