package main

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// runs aivault profile ... against a temp vault, returns what it printed
func runProfile(t *testing.T, args ...string) (string, error) {
	t.Helper()
	f, _ := os.Create(filepath.Join(t.TempDir(), "out"))
	old := os.Stdout
	os.Stdout = f
	err := cmdProfile(args)
	os.Stdout = old
	f.Close()
	b, _ := os.ReadFile(f.Name())
	return string(b), err
}

func TestCmdProfile(t *testing.T) {
	d := t.TempDir()
	for n, body := range map[string]string{
		"profiles/consulting/profile.md":     "base\n",
		"profiles/consulting/gpt/profile.md": "gpt\n",
	} {
		p := filepath.Join(d, n)
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte(body), 0o644)
	}

	out, err := runProfile(t, "show", "--vault", d, "consulting/gpt")
	if err != nil || out != "base\n\ngpt\n" {
		t.Fatalf("show: %q %v", out, err)
	}
	if out, err = runProfile(t, "show", "--vault", d, "consulting"); err != nil || out != "base\n" {
		t.Fatalf("show base: %q %v", out, err)
	}
	if _, err = runProfile(t, "show", "--vault", d, "consulting/gtp"); err == nil {
		t.Fatal("missing profile should fail")
	}

	// text that starts with "-" is text, not a flag
	if _, err = runProfile(t, "add", "--vault", d, "consulting/gpt", "-5 degrees", "outside"); err != nil {
		t.Fatalf("add: %v", err)
	}
	b, _ := os.ReadFile(filepath.Join(d, "profiles", "consulting", "gpt", "remember.md"))
	if !strings.HasPrefix(string(b), "# remember\n- -5 degrees outside (") {
		t.Fatalf("remember.md: %q", b)
	}

	out, err = runProfile(t, "list", "--vault", d)
	lines := strings.Split(strings.TrimSpace(out), "\n")
	if err != nil || len(lines) != 2 || !strings.HasPrefix(lines[0], "consulting ") || !strings.HasPrefix(lines[1], "consulting/gpt ") {
		t.Fatalf("list: %q %v", out, err)
	}
	show, _ := runProfile(t, "show", "--vault", d, "consulting/gpt")
	if want := len(show); !strings.HasSuffix(strings.TrimSpace(lines[1]), " "+strconv.Itoa(want)+" bytes") {
		t.Fatalf("list size %q, show prints %d bytes", lines[1], want)
	}

	if _, err = runProfile(t, "shwo"); err == nil || !strings.Contains(err.Error(), "did you mean show") {
		t.Fatalf("typo command: %v", err)
	}
}
