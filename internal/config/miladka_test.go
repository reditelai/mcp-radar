// Copyright 2026 Evermind Technologies s.r.o. Licensed under the PolyForm Shield License 1.0.0.

package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestOutsideMiladka(t *testing.T) {
	root := t.TempDir()
	bin := filepath.Join(root, ".doplnky", "mcp-radar")
	if err := os.MkdirAll(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	if outsideMiladka(bin) == "" {
		t.Fatal("without .miladka/VERSION it must refuse")
	}
	os.MkdirAll(filepath.Join(root, ".miladka"), 0o755)
	os.WriteFile(filepath.Join(root, ".miladka", "VERSION"), []byte("2.1.1\n"), 0o644)
	if why := outsideMiladka(bin); why != "" {
		t.Fatalf("inside Miládka: %s", why)
	}
	if outsideMiladka(filepath.Join(root, "jinde", "mcp-radar")) == "" {
		t.Fatal("outside the add-on folder it must refuse")
	}
}
