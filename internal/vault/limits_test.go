package vault

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func limitVault(t *testing.T, cfg string, files map[string]string) string {
	t.Helper()
	d := t.TempDir()
	Create(d)
	os.MkdirAll(filepath.Join(d, "index"), 0o755)
	if cfg != "" {
		os.WriteFile(filepath.Join(d, LimitsFile), []byte(cfg), 0o644)
	}
	for n, body := range files {
		os.WriteFile(filepath.Join(d, n), []byte(body), 0o644)
	}
	return d
}

func read(t *testing.T, p ...string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(p...))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestLongLineRefusedOnlyInRulesFiles(t *testing.T) {
	d := limitVault(t, `{"line": 20}`, map[string]string{"index/files.md": "# files\n"})
	before := read(t, d, "mistakes.md")
	_, err := AddNote(d, "mistakes", strings.Repeat("字", 21), "")
	var r *Refused
	if !errors.As(err, &r) || !strings.Contains(r.Reason, "21 characters") {
		t.Fatalf("21 characters over a limit of 20: %v", err)
	}
	if read(t, d, "mistakes.md") != before {
		t.Fatal("a refused line was written")
	}
	// characters, not bytes: 20 chinese ones are 60 bytes
	if _, err := AddNote(d, "mistakes", strings.Repeat("字", 20), ""); err != nil {
		t.Fatalf("20 characters: %v", err)
	}
	if _, err := AddNote(d, "files", strings.Repeat("x", 500), ""); err != nil {
		t.Fatalf("index files have no limit: %v", err)
	}
}

func TestFullFileRefusesAndShowsClosest(t *testing.T) {
	d := limitVault(t, `{"files": {"mistakes": 150}}`, map[string]string{
		"mistakes.md": "# mistakes\n\n- never kill a server by name\n- quote every heredoc that has code\n- the readme ships with the change\n",
	})
	before := read(t, d, "mistakes.md")
	_, err := AddNote(d, "mistakes", "a heredoc needs the quote marks or the shell eats it", "")
	var r *Refused
	if !errors.As(err, &r) || !strings.Contains(r.Reason, "full") {
		t.Fatalf("full file: %v", err)
	}
	if len(r.Closest) == 0 || r.Closest[0] != "quote every heredoc that has code" {
		t.Fatalf("closest: %q", r.Closest)
	}
	if read(t, d, "mistakes.md") != before {
		t.Fatal("a refused line was written")
	}
}

func TestBrokenLimitsFileIsAnError(t *testing.T) {
	d := limitVault(t, `{"line": `, nil)
	if _, err := AddNote(d, "mistakes", "x", ""); err == nil || !strings.Contains(err.Error(), LimitsFile) {
		t.Fatalf("a broken limits file must not turn into the defaults: %v", err)
	}
}

func TestReplaceSwapsOneLineAndKeepsTheOld(t *testing.T) {
	d := limitVault(t, "", map[string]string{
		"mistakes.md": "# mistakes\n\n## shell\n\n- quote every heredoc (2026-12-01)\n- quote urls\n\n## git\n\n- read the diff\n",
	})
	if _, err := ReplaceNote(d, "mistakes", "quote every heredoc", "quote a heredoc that has code", "claude", ""); err != nil {
		t.Fatal(err)
	}
	got := read(t, d, "mistakes.md")
	if !strings.HasPrefix(got, "# mistakes\n\n## shell\n\n- quote a heredoc that has code (") || !strings.HasSuffix(got, "- quote urls\n\n## git\n\n- read the diff\n") {
		t.Fatalf("not swapped in place:\n%s", got)
	}
	if old := read(t, d, "library", "archive", "replaced", "mistakes.md"); !strings.Contains(old, "quote every heredoc (2026-12-01)") || !strings.Contains(old, "quote a heredoc that has code") {
		t.Fatalf("archive: %s", old)
	}
}

func TestReplaceNeedsExactlyOneLine(t *testing.T) {
	d := limitVault(t, "", map[string]string{"mistakes.md": "# mistakes\n- quote urls\n- quote heredocs\n"})
	before := read(t, d, "mistakes.md")
	for old, want := range map[string]string{
		"quote":             "2 lines have",
		"nothing like this": "no line has",
		"# mistakes":        "no line has",
		"":                  "which line",
	} {
		if _, err := ReplaceNote(d, "mistakes", old, "new", "", ""); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v", old, err)
		}
	}
	if read(t, d, "mistakes.md") != before {
		t.Fatal("file changed")
	}
}

func TestReplaceHoldsToTheLimits(t *testing.T) {
	d := limitVault(t, `{"line": 80, "files": {"mistakes": 60}}`, map[string]string{
		"mistakes.md": "# mistakes\n- " + strings.Repeat("a", 70) + "\n- short\n- " + strings.Repeat("c", 70) + "\n",
	})
	var r *Refused
	if _, err := ReplaceNote(d, "mistakes", "short", strings.Repeat("b", 60), "", ""); !errors.As(err, &r) {
		t.Fatalf("grew a full file: %v", err)
	}
	if _, err := ReplaceNote(d, "mistakes", "short", strings.Repeat("b", 81), "", ""); !errors.As(err, &r) {
		t.Fatalf("long line: %v", err)
	}
	// still over the limit after, but smaller than before: that's the way out
	if _, err := ReplaceNote(d, "mistakes", "aaaa", "sharp", "", ""); err != nil {
		t.Fatalf("shrinking a file that's over its limit: %v", err)
	}
}

func TestReplaceInRememberNeedsTheUsersWords(t *testing.T) {
	d := limitVault(t, "", map[string]string{"remember.md": "# remember\n- tabs in go\n"})
	if _, err := ReplaceNote(d, "remember", "tabs in go", "spaces in go", "", ""); err == nil || !strings.Contains(err.Error(), "quote") {
		t.Fatalf("no quote: %v", err)
	}
	if _, err := ReplaceNote(d, "remember", "tabs in go", "spaces in go", "", "use spaces from now on"); err != nil {
		t.Fatal(err)
	}
	if old := read(t, d, "library", "archive", "replaced", "remember.md"); !strings.Contains(old, "use spaces from now on") {
		t.Fatalf("quote not kept: %s", old)
	}
}

func TestAddsAndReplacesAtOnceLoseNothing(t *testing.T) {
	body := "# mistakes\n"
	for i := range 20 {
		body += fmt.Sprintf("- old%02d\n", i)
	}
	d := limitVault(t, "", map[string]string{"mistakes.md": body})
	var wg sync.WaitGroup
	for i := range 20 {
		wg.Add(2)
		go func() {
			defer wg.Done()
			if _, err := AddNote(d, "mistakes", fmt.Sprintf("added%02d", i), ""); err != nil {
				t.Error(err)
			}
		}()
		go func() {
			defer wg.Done()
			if _, err := ReplaceNote(d, "mistakes", fmt.Sprintf("old%02d", i), fmt.Sprintf("new%02d", i), "", ""); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	got := read(t, d, "mistakes.md")
	for i := range 20 {
		if !strings.Contains(got, fmt.Sprintf("added%02d", i)) || !strings.Contains(got, fmt.Sprintf("new%02d", i)) || strings.Contains(got, fmt.Sprintf("old%02d", i)) {
			t.Fatalf("line %d lost:\n%s", i, got)
		}
	}
}

func TestRememberOnceKeepsOneCopy(t *testing.T) {
	d := limitVault(t, "", nil)
	a, _ := RememberOnce(d, "same", "x", nil)
	b, err := RememberOnce(d, "same", "x", nil)
	if err != nil || a.ID != b.ID {
		t.Fatalf("%v %v %v", a, b, err)
	}
	if m, _ := Memories(d); len(m) != 1 {
		t.Fatalf("%d memories", len(m))
	}
}
