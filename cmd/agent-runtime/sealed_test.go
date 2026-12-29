package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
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

func TestSellStep(t *testing.T) {
	const locked, expires, deadline = 100, 1000, 5000
	for _, c := range []struct {
		name         string
		status       byte
		block        uint32
		action, done string
	}{
		{"pending", 0, expires - 1, "", ""},
		{"lock expired", 0, expires, "", "lock_expired"},
		{"locked", 1, locked, "reveal", ""},
		{"last block of window", 1, locked + revealWindow - 1, "reveal", ""},
		{"window over", 1, locked + revealWindow, "", "missed"},
		{"buyer can check", 6, deadline, "", ""},
		{"deadline passed", 6, deadline + 1, "settle", ""},
		{"settled", 2, 1, "", "paid"},
		{"fraud", 4, 1, "", "refunded_fraud"},
		{"expired", 5, 1, "", "refunded_no_reveal"},
	} {
		a, d := sellStep(c.status, c.block, locked, expires, deadline)
		if a != c.action || d != c.done {
			t.Errorf("%s: got %q %q", c.name, a, d)
		}
	}
	if a, d := sellStep(6, 9999, locked, expires, 0); a != "" || d != "" {
		t.Errorf("revealed without a deadline: %q %q", a, d)
	}
}

func TestRunSealedTimeout(t *testing.T) {
	home, dir := t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	bin := filepath.Join(home, ".arthneura", "bin", "offchain-vector-db")
	if err := os.MkdirAll(filepath.Dir(bin), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(bin, []byte("#!/bin/sh\nexec sleep 1\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "controller.seed"), []byte("aa"), 0o600); err != nil {
		t.Fatal(err)
	}
	old := sealedTxTimeout
	sealedTxTimeout = 100 * time.Millisecond
	defer func() { sealedTxTimeout = old }()
	for _, action := range []string{"reveal", "settle"} {
		if _, err := runSealed(dir, "ws://x", action); err == nil || !strings.Contains(err.Error(), "timed out") {
			t.Errorf("%s: err=%v", action, err)
		}
	}
	if _, err := runSealed(dir, "ws://x", "register_sealed"); err != nil {
		t.Errorf("register_sealed must not be limited: %v", err)
	}
}
