package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jxherc/aivault/internal/vault"
)

func TestOverLimit(t *testing.T) {
	d := t.TempDir()
	vault.Create(d)
	os.WriteFile(filepath.Join(d, vault.LimitsFile), []byte(`{"files": {"mistakes": 2000}}`), 0o644)
	if got, err := overLimit(d); err != nil || len(got) != 0 {
		t.Fatalf("small files: %v %v", got, err)
	}
	os.WriteFile(filepath.Join(d, "mistakes.md"), []byte(strings.Repeat("x", 2001)), 0o644)
	if got, err := overLimit(d); err != nil || strings.Join(got, " ") != "mistakes.md is 2001 of 2000 bytes" {
		t.Fatalf("big mistakes.md: %v %v", got, err)
	}
	os.WriteFile(filepath.Join(d, vault.LimitsFile), []byte(`{`), 0o644)
	if _, err := overLimit(d); err == nil {
		t.Fatal("broken limits file not reported")
	}
}
