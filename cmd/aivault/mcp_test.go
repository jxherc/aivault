package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jxherc/aivault/internal/vault"
)

func TestClientName(t *testing.T) {
	for in, want := range map[string]string{
		"gemini-cli-mcp-client":        "gemini",
		"qwen-cli-mcp-client-ai-vault": "qwen",
		"codex-mcp-client":             "codex",
		"claude-code":                  "claude-code",
		"opencode":                     "opencode",
		"pi-mcp-ai-vault":              "pi",
		"dsh":                          "dsh",
	} {
		if got := clientName(in); got != want {
			t.Errorf("%s: got %s, want %s", in, got, want)
		}
	}
}

func TestNoteTarget(t *testing.T) {
	d := t.TempDir()
	os.WriteFile(filepath.Join(d, "remember.md"), []byte("# remember\n"), 0o644)
	for _, c := range [][4]string{
		{"", "Remember: tabs in go", "remember", "tabs in go"},
		{"", "note: tabs", "", "note: tabs"},
		{"mistakes", "x: y", "mistakes", "x: y"},
		{"", "plain fact", "", "plain fact"},
	} {
		f, txt := noteTarget(d, c[0], c[1])
		if f != c[2] || txt != c[3] {
			t.Errorf("%q %q: got %q %q", c[0], c[1], f, txt)
		}
	}
}

func TestSaveKeepsARefusedLineInMemory(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	d := t.TempDir()
	vault.Create(d)
	os.WriteFile(filepath.Join(d, vault.LimitsFile), []byte(`{"line": 30, "files": {"mistakes": 170}}`), 0o644)
	os.WriteFile(filepath.Join(d, "mistakes.md"), []byte("# mistakes\n\n- quote every heredoc\n"), 0o644)
	rules := func() string { b, _ := os.ReadFile(filepath.Join(d, "mistakes.md")); return string(b) }
	mems := func() []vault.Memory { m, _ := vault.Memories(d); return m }

	long := "the whole story of what went wrong and the rule"
	out, err := save(d, rememberIn{Text: long, File: "mistakes"}, "x")
	if err != nil || !strings.Contains(out.NotAdded, "isn't a rule yet") || out.File != "" {
		t.Fatalf("long line: %+v %v", out, err)
	}
	if m := mems(); len(m) != 1 || m[0].Text != long || strings.Contains(rules(), long) {
		t.Fatalf("story should be in memory only: %+v\n%s", m, rules())
	}

	// the short rule goes to the file, the story only to memory
	out, err = save(d, rememberIn{Text: "short rule", Story: "how it broke", File: "mistakes"}, "x")
	if err != nil || out.NotAdded != "" || filepath.Base(out.File) != "mistakes.md" {
		t.Fatalf("short: %+v %v", out, err)
	}
	if !strings.Contains(rules(), "- short rule (") || strings.Contains(rules(), "how it broke") {
		t.Fatalf("rules: %s", rules())
	}

	for range 5 {
		if out, err = save(d, rememberIn{Text: "a heredoc needs quotes", File: "mistakes"}, "x"); err != nil {
			t.Fatal(err)
		}
	}
	if out.NotAdded == "" || len(out.Closest) == 0 || !strings.Contains(out.NotAdded, "replace") {
		t.Fatalf("full file: %+v", out)
	}
	n := len(mems())
	out, err = save(d, rememberIn{Text: "quote heredocs", Replace: "quote every heredoc", File: "mistakes"}, "x")
	if err != nil || out.NotAdded != "" || strings.Contains(rules(), "quote every heredoc") || !strings.Contains(rules(), "quote heredocs") {
		t.Fatalf("replace: %+v %v\n%s", out, err, rules())
	}
	if len(mems()) != n+1 {
		t.Fatal("the new line isn't in memory")
	}
	if _, err := save(d, rememberIn{Text: "x", Replace: "y"}, "x"); err == nil {
		t.Fatal("replace without a file was accepted")
	}
	if _, err := save(d, rememberIn{Text: "x", Story: "password: hunter2xx", File: "mistakes"}, "x"); err == nil {
		t.Fatal("secret in the story was accepted")
	}
}
