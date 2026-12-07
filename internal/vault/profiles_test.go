package vault

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func profileVault(t *testing.T) string {
	d := t.TempDir()
	Create(d)
	files := map[string]string{
		"profiles/consulting/profile.md":     "base line\n",
		"profiles/consulting/about.md":       "about\n",
		"profiles/consulting/remember.md":    "# remember\n- shared\n",
		"profiles/consulting/notes.txt":      "not markdown\n",
		"profiles/consulting/.draft.md":      "hidden\n",
		"profiles/consulting/gpt/profile.md": "you're the big catfish\n",
		"profiles/consulting/gpt/extra.md":   "  \n",
		"profiles/consulting/pi/profile.md":  "pi\n",
		"profiles/stray.md":                  "not a profile\n",
	}
	for n, body := range files {
		p := filepath.Join(d, n)
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte(body), 0o644)
	}
	return d
}

func TestProfileShow(t *testing.T) {
	d := profileVault(t)
	base := "base line\n\nabout\n\n# remember\n- shared"
	for name, want := range map[string]string{
		"consulting":      base,
		"consulting/gpt":  base + "\n\nyou're the big catfish",
		" Consulting/PI/": base + "\n\npi",
	} {
		got, err := Profile(d, name)
		if err != nil {
			t.Fatalf("%q: %v", name, err)
		}
		if got != want {
			t.Fatalf("%q:\n%q\nwant\n%q", name, got, want)
		}
	}
}

func TestProfileMissing(t *testing.T) {
	d := profileVault(t)
	_, err := Profile(d, "consulting/gtp")
	if err == nil || !strings.Contains(err.Error(), "no profile consulting/gtp") || !strings.Contains(err.Error(), "consulting/gpt") {
		t.Fatalf("typo: %v", err)
	}
	for _, name := range []string{"", "nope", "consulting/gpt/deeper", "../consulting", "consulting/..", "stray.md"} {
		if _, err := Profile(d, name); err == nil {
			t.Fatalf("%q should fail", name)
		}
	}
	if _, err := Profile(t.TempDir(), "consulting"); err == nil || !strings.Contains(err.Error(), "no profiles yet") {
		t.Fatalf("empty vault: %v", err)
	}
}

func TestProfilesList(t *testing.T) {
	d := profileVault(t)
	got, err := Profiles(d)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(got, " ") != "consulting consulting/gpt consulting/pi" {
		t.Fatalf("list: %v", got)
	}
	if got, err := Profiles(t.TempDir()); err != nil || len(got) != 0 {
		t.Fatalf("no profiles folder: %v %v", got, err)
	}
}

func TestAddToProfile(t *testing.T) {
	d := profileVault(t)
	day := time.Now().Format("2006-01-02")
	p, err := AddToProfile(d, "consulting/gpt", "  eric's exam\n is friday ", "")
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(d, "profiles", "consulting", "gpt", "remember.md"); p != want {
		t.Fatalf("path %s", p)
	}
	AddToProfile(d, "consulting/gpt", "- likes tabs", "")
	b, _ := os.ReadFile(p)
	if want := "# remember\n- eric's exam is friday (" + day + ")\n- - likes tabs (" + day + ")\n"; string(b) != want {
		t.Fatalf("remember.md:\n%q\nwant\n%q", b, want)
	}
	// the base's file has no trailing newline: the new line still starts on its own
	os.WriteFile(filepath.Join(d, "profiles", "consulting", "remember.md"), []byte("# remember\n- shared"), 0o644)
	AddToProfile(d, "consulting", "group fact", "consult")
	b, _ = os.ReadFile(filepath.Join(d, "profiles", "consulting", "remember.md"))
	if want := "# remember\n- shared\n- group fact (" + day + ", consult)\n"; string(b) != want {
		t.Fatalf("base remember.md: %q", b)
	}
	got, _ := Profile(d, "consulting/gpt")
	if !strings.HasSuffix(got, "you're the big catfish\n\n# remember\n- eric's exam is friday ("+day+")\n- - likes tabs ("+day+")") {
		t.Fatalf("show after add: %q", got)
	}

	if _, err := AddToProfile(d, "consulting/gtp", "x", ""); err == nil {
		t.Fatal("typo profile should fail")
	}
	if _, err := os.Stat(filepath.Join(d, "profiles", "consulting", "gtp")); !os.IsNotExist(err) {
		t.Fatal("typo made a folder")
	}
	if _, err := AddToProfile(d, "consulting/pi", "api_key = sk-abcdefgh12345678", ""); err == nil {
		t.Fatal("secret saved")
	}
	if _, err := AddToProfile(d, "consulting/pi", " \n ", ""); err == nil {
		t.Fatal("empty saved")
	}
	if _, err := os.Stat(filepath.Join(d, "profiles", "consulting", "pi", "remember.md")); !os.IsNotExist(err) {
		t.Fatal("refused add still made remember.md")
	}
	left, _ := filepath.Glob(filepath.Join(d, "profiles", "*", "*", ".*.tmp"))
	if len(left) > 0 {
		t.Fatalf("temp files left: %v", left)
	}
}

// profiles are for other agents: the user's tools never load them, and the
// user's own files never end up in one
func TestProfilesStayApart(t *testing.T) {
	d := profileVault(t)
	os.WriteFile(filepath.Join(d, "remember.md"), []byte("# remember\n- the user's own rule\n"), 0o644)
	for _, p := range RulesFiles(d) {
		if strings.Contains(p, "profiles") {
			t.Fatalf("rules files load %s", p)
		}
	}
	rules, _ := Rules(d)
	if strings.Contains(rules, "catfish") {
		t.Fatal("rules text has a profile in it")
	}
	hits, _ := Search(d, "catfish", 10)
	if len(hits) > 0 {
		t.Fatalf("search found a profile: %v", hits)
	}
	got, _ := Profile(d, "consulting/gpt")
	if strings.Contains(got, "the user's own rule") || strings.Contains(got, "write your preferences") {
		t.Fatalf("profile has the user's files: %q", got)
	}
}
