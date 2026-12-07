package vault

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// profiles are rule sets for agents that aren't the user's own tools, like a
// group of chat bots: profiles/<name>/ with subprofiles one folder down. no
// tool loads them and search skips them; only `aivault profile` reads them.
// the main file is profile.md, not AGENTS.md or CLAUDE.md, so a tool opened
// inside the vault can't pick a bot's character up as its own rules

// ProfileFiles lists what "name" or "name/sub" loads, in order: the base
// folder's .md files, then the sub's. each folder: profile.md, then a-z
func ProfileFiles(dir, name string) ([]string, error) {
	dirs, err := profileDirs(dir, name)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, d := range dirs {
		ents, err := os.ReadDir(d)
		if err != nil {
			return nil, err
		}
		var more []string
		for _, e := range ents {
			n := e.Name()
			if e.IsDir() || strings.HasPrefix(n, ".") || !strings.HasSuffix(strings.ToLower(n), ".md") {
				continue
			}
			if n == "profile.md" {
				out = append(out, filepath.Join(d, n))
			} else {
				more = append(more, n)
			}
		}
		sort.Slice(more, func(i, j int) bool { return strings.ToLower(more[i]) < strings.ToLower(more[j]) })
		for _, n := range more {
			out = append(out, filepath.Join(d, n))
		}
	}
	return out, nil
}

// Profile glues a profile's files into the text an agent gets
func Profile(dir, name string) (string, error) {
	files, err := ProfileFiles(dir, name)
	if err != nil {
		return "", err
	}
	var parts []string
	for _, p := range files {
		b, err := os.ReadFile(p)
		if err != nil {
			return "", err
		}
		if t := strings.TrimSpace(string(b)); t != "" {
			parts = append(parts, t)
		}
	}
	return strings.Join(parts, "\n\n"), nil
}

// Profiles lists every profile and subprofile: "consulting", "consulting/gpt"
func Profiles(dir string) ([]string, error) {
	top := filepath.Join(dir, "profiles")
	ents, err := os.ReadDir(top)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []string
	for _, e := range ents {
		if !e.IsDir() || !noteName.MatchString(e.Name()) {
			continue
		}
		out = append(out, e.Name())
		subs, err := os.ReadDir(filepath.Join(top, e.Name()))
		if err != nil {
			return nil, err
		}
		for _, s := range subs {
			if s.IsDir() && noteName.MatchString(s.Name()) {
				out = append(out, e.Name()+"/"+s.Name())
			}
		}
	}
	return out, nil
}

// AddToProfile adds "- text (date)" to the profile's own remember.md, which
// it makes on first use. the profile has to exist, so a typo can't start one
func AddToProfile(dir, name, text, from string) (string, error) {
	text = strings.Join(strings.Fields(text), " ")
	if text == "" {
		return "", errors.New("note text is empty")
	}
	if LooksSecret(text) {
		return "", errors.New("that looks like a password or key. the vault doesn't keep those")
	}
	dirs, err := profileDirs(dir, name)
	if err != nil {
		return "", err
	}
	p := filepath.Join(dirs[len(dirs)-1], "remember.md")
	b, err := os.ReadFile(p)
	if errors.Is(err, os.ErrNotExist) {
		b = []byte("# remember\n")
	} else if err != nil {
		return "", err
	}
	cur := string(b)
	if !strings.HasSuffix(cur, "\n") {
		cur += "\n"
	}
	return p, writeSwap(p, cur+noteLine(text, from))
}

// "consulting/gpt" -> profiles/consulting, profiles/consulting/gpt
func profileDirs(dir, name string) ([]string, error) {
	name = strings.Trim(strings.ToLower(strings.TrimSpace(name)), "/")
	parts := strings.Split(name, "/")
	if len(parts) > 2 {
		return nil, fmt.Errorf("%q: a profile is name or name/sub", name)
	}
	for _, p := range parts {
		if !noteName.MatchString(p) {
			return nil, fmt.Errorf("%q isn't a profile name", name)
		}
	}
	d := filepath.Join(dir, "profiles")
	var out []string
	for _, p := range parts {
		d = filepath.Join(d, p)
		if fi, err := os.Stat(d); err != nil || !fi.IsDir() {
			all, _ := Profiles(dir)
			if len(all) == 0 {
				return nil, fmt.Errorf("no profile %s. there are no profiles yet", name)
			}
			return nil, fmt.Errorf("no profile %s. profiles: %s", name, strings.Join(all, ", "))
		}
		out = append(out, d)
	}
	return out, nil
}

// write next to the file and rename over it, so a synced folder (icloud)
// never sees half a file
func writeSwap(p, body string) error {
	b := make([]byte, 4)
	if _, err := rand.Read(b); err != nil {
		return err
	}
	tmp := filepath.Join(filepath.Dir(p), "."+filepath.Base(p)+"."+hex.EncodeToString(b)+".tmp")
	if err := os.WriteFile(tmp, []byte(body), 0o644); err != nil {
		return err
	}
	if err := os.Rename(tmp, p); err != nil {
		os.Remove(tmp)
		return err
	}
	return nil
}
