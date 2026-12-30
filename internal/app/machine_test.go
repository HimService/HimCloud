package app

import (
	"os"
	"path/filepath"
	"testing"
)

func TestMachineRoundTrip(t *testing.T) {
	root := t.TempDir()
	src := filepath.Join(root, "live")
	snap := filepath.Join(root, "snapshot")
	dst := filepath.Join(root, "recover")
	if e := os.MkdirAll(filepath.Join(src, "data"), 0700); e != nil {
		t.Fatal(e)
	}
	if e := os.WriteFile(filepath.Join(src, "data", "panel.db"), []byte("snapshot"), 0600); e != nil {
		t.Fatal(e)
	}
	if e := MachineCopy(src, snap, false); e != nil {
		t.Fatal(e)
	}
	if e := MachineCopy(snap, dst, true); e != nil {
		t.Fatal(e)
	}
	b, e := os.ReadFile(filepath.Join(dst, "data", "panel.db"))
	if e != nil || string(b) != "snapshot" {
		t.Fatal(e)
	}
	if MachineCopy(snap, dst, true) == nil {
		t.Fatal("overwrote live tree")
	}
	if e = os.WriteFile(filepath.Join(snap, "payload", "data", "panel.db"), []byte("wrong"), 0600); e != nil {
		t.Fatal(e)
	}
	if MachineCopy(snap, filepath.Join(root, "bad"), true) == nil {
		t.Fatal("accepted corruption")
	}
}
