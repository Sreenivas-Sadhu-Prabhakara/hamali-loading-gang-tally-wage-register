package main

import (
	"os"
	"path/filepath"
	"testing"
)

// Trap 23: an empty, cut-off or empty-object file is refused, never opened as
// a new register that would then overwrite it.
func TestDamagedDataFileIsRefused(t *testing.T) {
	for name, body := range map[string]string{"empty": "", "cut": `{"entries":[{"v":"hamali-entry-v1","seq":1`, "nothing": `{}`} {
		path := filepath.Join(t.TempDir(), "data.json")
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := OpenStore(path); err == nil {
			t.Errorf("%s file opened", name)
		}
		if got, _ := os.ReadFile(path); string(got) != body {
			t.Errorf("%s file was changed", name)
		}
	}
	if _, err := OpenStore(filepath.Join(t.TempDir(), "new.json")); err != nil {
		t.Fatal("a missing file should start an empty register")
	}
}
