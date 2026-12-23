package vault

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"
	"unicode/utf8"
)

// LimitsFile sits at the top of the vault, so the limits travel with it. it's
// optional, and so is every key in it
const LimitsFile = ".aivault.json"

// Limits keep the files every tool loads small. index/ has none, it's searched
type Limits struct {
	Line  int            `json:"line"`  // characters in one saved line
	File  int            `json:"file"`  // bytes in a rules file
	Files map[string]int `json:"files"` // bytes, for one file by name
}

func LoadLimits(dir string) (Limits, error) {
	l := Limits{Line: 250, File: 32 << 10}
	b, err := os.ReadFile(filepath.Join(dir, LimitsFile))
	if errors.Is(err, os.ErrNotExist) {
		return l, nil
	}
	if err == nil {
		err = json.Unmarshal(b, &l)
	}
	if err != nil {
		return l, fmt.Errorf("can't read the vault's %s: %w", LimitsFile, err)
	}
	return l, nil
}

// For is the size limit of a rules file, by path or name
func (l Limits) For(name string) int {
	if n, ok := l.Files[noteBase(name)]; ok {
		return n
	}
	return l.File
}

func noteBase(p string) string { return strings.TrimSuffix(strings.ToLower(filepath.Base(p)), ".md") }

// Refused is a line that didn't go into a rules file because of its limits
type Refused struct {
	Reason  string
	Closest []string // the file's lines most like it, when the file is full
}

func (r *Refused) Error() string { return r.Reason }

// nil when text fits. was and now are the file's size before and after
func (l Limits) check(p, text, body string, was, now int) error {
	name := filepath.Base(p)
	if n := utf8.RuneCountInString(text); n > l.Line {
		return &Refused{Reason: fmt.Sprintf("the line is %d characters and %s takes %d at most", n, name, l.Line)}
	}
	// a file that's already over may still shrink
	if limit := l.For(p); now > limit && now >= was {
		return &Refused{
			Reason:  fmt.Sprintf("%s is full: %d of %d bytes, and this needs %d more", name, was, limit, now-was),
			Closest: closest(body, text, 3),
		}
	}
	return nil
}

func isRules(dir, p string) bool { return filepath.Dir(p) == filepath.Clean(dir) }

var stampRe = regexp.MustCompile(`\s*\(\d{4}-\d{2}-\d{2}[^()]*\)$`)

func bullet(line string) (string, bool) {
	s, ok := strings.CutPrefix(strings.TrimRight(line, " \t\r"), "- ")
	return strings.Join(strings.Fields(s), " "), ok
}

// the n lines that share the most words with text. a word that's in half the
// file says little, so each one counts less the more lines have it
func closest(body, text string, n int) []string {
	type row struct {
		text  string
		words map[string]bool
		score float64
	}
	var rows []row
	seen := map[string]int{}
	for _, l := range strings.Split(body, "\n") {
		b, ok := bullet(l)
		if !ok {
			continue
		}
		r := row{text: b, words: map[string]bool{}}
		for _, w := range words(b) {
			if !r.words[w] {
				r.words[w] = true
				seen[w]++
			}
		}
		rows = append(rows, r)
	}
	q := words(text)
	slices.Sort(q)
	for _, w := range slices.Compact(q) {
		for i := range rows {
			if rows[i].words[w] {
				rows[i].score += 1 / float64(seen[w])
			}
		}
	}
	sort.SliceStable(rows, func(i, j int) bool { return rows[i].score > rows[j].score })
	var out []string
	for _, r := range rows {
		if len(out) == n || r.score == 0 {
			break
		}
		out = append(out, r.text)
	}
	return out
}

// ReplaceNote swaps the one line of a vault file that has old in it for text.
// the old line goes to library/archive/replaced/. a line in remember.md is the
// user's own ruling, so it only goes with their newer words, in quote
func ReplaceNote(dir, name, old, text, from, quote string) (string, error) {
	text, old, quote = oneLine(text), oneLine(old), oneLine(quote)
	if text == "" {
		return "", errors.New("note text is empty")
	}
	if old == "" {
		return "", errors.New("say which line to replace")
	}
	if LooksSecret(text) || LooksSecret(quote) {
		return "", errors.New("that looks like a password or key. the vault doesn't keep those")
	}
	p, err := NoteFile(dir, name)
	if err != nil {
		return "", err
	}
	if noteBase(p) == "remember" && quote == "" {
		return "", errors.New("a line in remember.md is the user's own ruling. to replace it, pass their newer words in quote")
	}
	lim, err := LoadLimits(dir)
	if err != nil {
		return "", err
	}
	unlock, err := lock(dir)
	if err != nil {
		return "", err
	}
	defer unlock()

	b, err := os.ReadFile(p)
	if err != nil {
		return "", err
	}
	lines := strings.Split(string(b), "\n")
	at, err := findLine(lines, old)
	if err != nil {
		return "", fmt.Errorf("%s: %w", filepath.Base(p), err)
	}
	was := strings.TrimRight(lines[at], "\r")
	add := strings.TrimRight(noteLine(text, from), "\n")
	lines[at] = add + lines[at][len(was):]
	now := strings.Join(lines, "\n")
	if isRules(dir, p) {
		if err := lim.check(p, text, string(b), len(b), len(now)); err != nil {
			return "", err
		}
	}
	// the old line is safe before the file changes
	if err := keepReplaced(dir, p, was, add, quote); err != nil {
		return "", err
	}
	return p, swapFile(p, []byte(now))
}

func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }

func findLine(lines []string, old string) (int, error) {
	old = strings.TrimPrefix(old, "- ")
	var hits []int
	for i, l := range lines {
		b, ok := bullet(l)
		if !ok {
			continue
		}
		if b == old || stampRe.ReplaceAllString(b, "") == old {
			hits = []int{i}
			break
		}
		if strings.Contains(b, old) {
			hits = append(hits, i)
		}
	}
	switch {
	case len(hits) == 0:
		return 0, fmt.Errorf("no line has %q in it", old)
	case len(hits) > 1:
		return 0, fmt.Errorf("%d lines have %q in them. pass more of the one you mean", len(hits), old)
	}
	if i := hits[0] + 1; i < len(lines) && strings.HasPrefix(lines[i], "  ") {
		return 0, errors.New("that entry runs over more than one line. edit it by hand")
	}
	return hits[0], nil
}

func keepReplaced(dir, p, was, now, quote string) error {
	d := filepath.Join(dir, "library", "archive", "replaced")
	if err := os.MkdirAll(d, 0o755); err != nil {
		return err
	}
	f, err := os.OpenFile(filepath.Join(d, filepath.Base(p)), os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o644)
	if err != nil {
		return err
	}
	s := "old " + was + "\nnew " + now + "\n"
	if quote != "" {
		s += "user: " + quote + "\n"
	}
	_, err = f.WriteString(s + "\n")
	return errors.Join(err, f.Close())
}

// whole or not at all, and through a symlink instead of over it
func swapFile(p string, b []byte) error {
	if r, err := filepath.EvalSymlinks(p); err == nil {
		p = r
	}
	fi, err := os.Stat(p)
	if err != nil {
		return err
	}
	tmp := filepath.Join(filepath.Dir(p), "."+filepath.Base(p)+".tmp")
	if err := os.WriteFile(tmp, b, fi.Mode().Perm()); err != nil {
		return err
	}
	if err := os.Rename(tmp, p); err != nil {
		os.Remove(tmp)
		return err
	}
	return nil
}

// every tool runs its own mcp server, so two of them can write one file at
// once. a folder in the temp dir is the lock. a stale one is from a crash:
// nothing holds it for more than a moment
func lock(dir string) (func(), error) {
	if r, err := filepath.EvalSymlinks(dir); err == nil {
		dir = r
	}
	p := filepath.Join(os.TempDir(), fmt.Sprintf("aivault-%.8x.lock", sha256.Sum256([]byte(dir))))
	for end := time.Now().Add(20 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		err := os.Mkdir(p, 0o700)
		if err == nil {
			return func() { os.Remove(p) }, nil
		}
		if fi, serr := os.Stat(p); serr == nil && time.Since(fi.ModTime()) > 10*time.Second {
			os.Remove(p)
			continue
		}
		if time.Now().After(end) {
			return nil, fmt.Errorf("another tool is writing to the vault: %w", err)
		}
	}
}

// RememberOnce is Remember, but text that's in memory already stays one file.
// a refused line gets saved again when it's sent to another file
func RememberOnce(dir, text, from string, tags []string) (*Memory, error) {
	mems, err := Memories(dir)
	if err != nil {
		return nil, err
	}
	for i := range mems {
		if mems[i].Text == strings.TrimSpace(text) {
			return &mems[i], nil
		}
	}
	return Remember(dir, text, from, tags)
}
