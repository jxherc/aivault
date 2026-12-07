package main

import (
	"errors"
	"fmt"
	"strings"

	"github.com/jxherc/aivault/internal/vault"
)

var profileCmds = [][2]string{
	{"list", "every profile and subprofile, with the size of what show prints"},
	{"show <name>", "print one: consulting, or consulting/gpt for the base's files and then the sub's"},
	{"add <name> <text>", "add a dated line to that profile's own remember.md"},
}

func profileHelp() {
	fmt.Println(accent.Render("aivault profile") + dim.Render(" [--vault dir]"))
	fmt.Println("  " + wrap("rule sets for other agents, like chat bots. they live in the vault's profiles/ folder and never load into your tools", width()-2, 2))
	for _, c := range profileCmds {
		fmt.Println("  " + accent.Render(fmt.Sprintf("%-18s", c[0])) + " " + wrap(c[1], width()-21, 21))
	}
}

// aivault profile list|show|add. flags go before the name, so the text of
// add is taken as it is, even when it starts with "-"
func cmdProfile(args []string) error {
	if len(args) == 0 || args[0] == "help" || args[0] == "-h" || args[0] == "--help" {
		profileHelp()
		return nil
	}
	sub := args[0]
	if !contains([]string{"list", "ls", "show", "add"}, sub) {
		msg := fmt.Sprintf("no profile command %q.", sub)
		if m := didYouMean(sub, []string{"list", "show", "add"}); m != "" {
			msg += " did you mean " + m + "?"
		}
		return errors.New(msg + " try list, show or add")
	}
	fs := newFlags("profile " + sub)
	fs.Usage = profileHelp
	dir := fs.String("vault", "", "vault folder")
	fs.Parse(args[1:])
	rest := fs.Args()
	vd, err := vaultDir(*dir)
	if err != nil {
		return err
	}
	switch sub {
	case "list", "ls":
		if len(rest) > 0 {
			return fmt.Errorf("profile list takes no arguments, got %q", rest[0])
		}
		names, err := vault.Profiles(vd)
		if err != nil {
			return err
		}
		if len(names) == 0 {
			fmt.Println("no profiles yet. make " + tildePath(vd) + "/profiles/<name>/profile.md, and <name>/<sub>/profile.md for a subprofile")
			return nil
		}
		for _, n := range names {
			text, err := vault.Profile(vd, n)
			if err != nil {
				return err
			}
			fmt.Println(accent.Render(fmt.Sprintf("%-24s", n)) + dim.Render(fmt.Sprintf(" %5d bytes", len(text)+1)))
		}
		return nil
	case "show":
		if len(rest) != 1 {
			return errors.New("usage: aivault profile show <name>, like consulting/gpt")
		}
		text, err := vault.Profile(vd, rest[0])
		if err != nil {
			return err
		}
		fmt.Println(text)
		return nil
	case "add":
		if len(rest) < 2 {
			return errors.New(`usage: aivault profile add <name> "text"`)
		}
		p, err := vault.AddToProfile(vd, rest[0], strings.Join(rest[1:], " "), "")
		if err != nil {
			return err
		}
		fmt.Println(mark("ok") + " added to " + vaultRel(vd, p))
	}
	return nil
}
