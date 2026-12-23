package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/jxherc/aivault/internal/vault"
	"github.com/jxherc/aivault/internal/wire"
)

type searchIn struct {
	Query string `json:"query" jsonschema:"a few words about the task or topic. empty returns the newest memories"`
	Limit int    `json:"limit,omitempty" jsonschema:"max results, default 8"`
}

type searchOut struct {
	Results []vault.Hit `json:"results"`
}

type rememberIn struct {
	Text    string   `json:"text" jsonschema:"one lasting fact, preference or correction, in plain words. with file it becomes a rule: one short line, no story"`
	Story   string   `json:"story,omitempty" jsonschema:"what happened, when text is only the rule. kept in memory, where vault_search finds it, never in the file"`
	Tags    []string `json:"tags,omitempty" jsonschema:"a few short topic words, like git or writing"`
	File    string   `json:"file,omitempty" jsonschema:"also add it as a line to this vault file, like remember or mistakes. the vault's AGENTS.md says which file fits"`
	Replace string   `json:"replace,omitempty" jsonschema:"swap this line of file for text instead of adding one: enough of the old line to match only it. for a sharper rule, or one line that covers both. the old line is archived"`
	Quote   string   `json:"quote,omitempty" jsonschema:"the user's own newer words, exactly. needed to replace a line in remember"`
}

type rememberOut struct {
	ID       string   `json:"id"`
	Path     string   `json:"path"`
	File     string   `json:"file,omitempty"`
	NotAdded string   `json:"not_added,omitempty"`
	Closest  []string `json:"closest,omitempty"`
}

// save is vault_remember and aivault add. a line that breaks the file's limits
// still lands in memory, and out.NotAdded says so
func save(dir string, in rememberIn, from string) (rememberOut, error) {
	var out rememberOut
	file, text := noteTarget(dir, in.File, in.Text)
	if vault.LooksSecret(text) || vault.LooksSecret(in.Story) {
		return out, errors.New("that looks like a password or key. the vault doesn't keep those")
	}
	if in.Replace != "" && file == "" {
		return out, errors.New("replace needs file: which vault file the old line is in")
	}
	tags := in.Tags
	if file != "" {
		p, err := "", error(nil)
		if in.Replace != "" {
			p, err = vault.ReplaceNote(dir, file, in.Replace, text, from, in.Quote)
		} else {
			p, err = vault.AddNote(dir, file, text, from)
		}
		var no *vault.Refused
		switch {
		case errors.As(err, &no):
			out.NotAdded, out.Closest = notAdded(no, file), no.Closest
		case err != nil:
			return out, err
		default:
			out.File = p
			// a top-level file is part of every tool's rules. tools that keep a
			// copy would miss the new line until the next sync
			if filepath.Dir(p) == filepath.Clean(dir) {
				refresh(dir)
			}
		}
		tags = append(tags, file)
	}
	if st := strings.TrimSpace(in.Story); st != "" {
		text = strings.TrimSpace(text) + "\n\n" + st
	}
	m, err := vault.RememberOnce(dir, text, from, tags)
	if err != nil {
		return out, err
	}
	out.ID, out.Path = m.ID, m.Path
	return out, nil
}

func notAdded(no *vault.Refused, file string) string {
	s := "this isn't a rule yet, it's only in memory: " + no.Reason + ". "
	if len(no.Closest) == 0 {
		return s + "call vault_remember again with the rule alone in text, in one short line. the story is kept already"
	}
	s += "call vault_remember again with replace set to the closest line, if text can sharpen it or cover both, or with another file, if this only applies to one project. don't drop a rule to make room"
	if file == "remember" {
		s += ". replacing a line there needs the user's own words in quote"
	}
	return s + ". if nothing fits, tell the user the file is full"
}

// "gemini-cli-mcp-client" -> "gemini", "qwen-cli-mcp-client-ai-vault" -> "qwen",
// "codex-mcp-client" -> "codex", "pi-mcp-ai-vault" -> "pi". anything else
// stays as the client sent it
func clientName(n string) string {
	n = strings.ToLower(n)
	if i := strings.Index(n, "-mcp"); i > 0 {
		n = n[:i]
	}
	return strings.TrimSuffix(n, "-cli")
}

func serveMCP(ctx context.Context, dir string) error {
	s := mcp.NewServer(&mcp.Implementation{Name: "ai-vault", Version: version}, nil)

	mcp.AddTool(s, &mcp.Tool{
		Name:        "vault_search",
		Description: "search what the user told other ai tools: their projects, servers, preferences and past decisions, plus their skills. call this first for any question about the user or their work, before searching files or saying you don't know.",
	}, func(ctx context.Context, req *mcp.CallToolRequest, in searchIn) (*mcp.CallToolResult, searchOut, error) {
		hits, err := vault.Search(dir, in.Query, in.Limit)
		if hits == nil {
			hits = []vault.Hit{}
		}
		return nil, searchOut{Results: hits}, err
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "vault_remember",
		Description: "save one lasting fact, preference or correction so every ai tool the user has can find it later. call it whenever the user says remember, from now on, i prefer, always or never, or corrects you. pass file (like remember or mistakes) when the vault's rules say the fact belongs in one. those files are size limited: put the short rule in text and what happened in story. if the answer has not_added, the line isn't in the file yet, and it says what to do. never save secrets.",
	}, func(ctx context.Context, req *mcp.CallToolRequest, in rememberIn) (*mcp.CallToolResult, rememberOut, error) {
		from := ""
		if p := req.Session.InitializeParams(); p != nil && p.ClientInfo != nil {
			from = clientName(p.ClientInfo.Name)
		}
		out, err := save(dir, in, from)
		return nil, out, err
	})

	return s.Run(ctx, &mcp.StdioTransport{})
}

// tools that can't pass `file` are told to write "remember: ..." instead
func noteTarget(dir, file, text string) (string, string) {
	if file != "" {
		return file, text
	}
	if name, rest, ok := strings.Cut(text, ":"); ok && slices.Contains(vault.NoteFiles(dir), strings.ToLower(strings.TrimSpace(name))) {
		return strings.ToLower(strings.TrimSpace(name)), strings.TrimSpace(rest)
	}
	return "", text
}

// best effort: the note is saved either way, and `aivault sync` fixes copies
func refresh(dir string) {
	e, s, err := load()
	if err == nil && filepath.Clean(s.Vault) == filepath.Clean(dir) {
		err = wire.RefreshRules(e, s)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "ai-vault: saved, but couldn't update the tools' copies of the rules:", err)
	}
}
