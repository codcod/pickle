package cli

import (
	"bufio"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"unicode"

	"github.com/codcod/pickle/internal/config"
	"github.com/codcod/pickle/internal/install"
	"github.com/codcod/pickle/internal/run"
)

// asker reads one answer per line. Once input ends it asks nothing more, so the
// caller checks ended once, before acting on the answers.
type asker struct {
	in    *bufio.Scanner
	ended bool
}

// ask repeats question until the answer is printable and check (if any) accepts
// it. An empty answer means def.
func (a *asker) ask(question, def string, check func(string) error) string {
	if def != "" {
		question += " [" + def + "]"
	}
	for !a.ended {
		fmt.Print(question + ": ")
		if !a.in.Scan() {
			fmt.Println()
			a.ended = true
			break
		}
		v := strings.TrimSpace(a.in.Text())
		if v == "" {
			v = def
		}
		var err error
		if strings.ContainsFunc(v, func(r rune) bool { return !unicode.IsPrint(r) }) {
			// The terminal would show a different command from the one that runs.
			err = errors.New("that contains a character that does not print, such as an arrow key; type it again")
		} else if check != nil {
			err = check(v)
		}
		if err == nil {
			return v
		}
		fmt.Printf("  %v\n", err)
	}
	return def
}

// yes asks a yes/no question; an empty answer means def.
func (a *asker) yes(question string, def bool) bool {
	hint := " [y/N]"
	if def {
		hint = " [Y/n]"
	}
	answer := def
	a.ask(question+hint, "", func(v string) error {
		switch strings.ToLower(v) {
		case "":
			answer = def
		case "y", "yes":
			answer = true
		case "n", "no":
			answer = false
		default:
			return errors.New("answer y or n")
		}
		return nil
	})
	return answer
}

// runInstallInteractive is `pickle install -i` (T-160): it turns the answers into
// ordinary pickle commands, shows them, and runs those same commands once
// confirmed. Nothing is written before that.
func runInstallInteractive() int {
	root, err := os.Getwd()
	if err != nil {
		return errf("%v", err)
	}
	if _, err := os.Stat(filepath.Join(root, config.FileName)); err == nil {
		fmt.Fprintf(os.Stderr, "pickle install: %s already exists here, so there is nothing to ask. Run `pickle install` to refresh this install, `pickle project add` to register another child, or `pickle uninstall --purge` to start over\n", config.FileName)
		return exitUsage
	} else if !errors.Is(err, fs.ErrNotExist) {
		return errf("%v", err)
	}

	a := &asker{in: bufio.NewScanner(os.Stdin)}
	installStep := []string{"install"}
	flagFor := func(flag, question, def string, check func(string) error) {
		if v := a.ask(question, def, check); v != def {
			installStep = append(installStep, flag, v)
		}
	}
	var children [][]string

	// No default: the layout is always the one the caller stated (T-108 decision 1).
	fmt.Println("Where does the project's code live?\n  1  in this repository, next to the board\n  2  in several repositories, with the board in this directory")
	layout := a.ask("1 or 2", "", func(v string) error {
		if v != "1" && v != "2" {
			return errors.New("answer 1 or 2")
		}
		return nil
	})
	if layout == "1" {
		installStep = append(installStep, "--in-tree")
		child := config.Project{Path: "."}
		set := func(field *string) func(string) error {
			return func(v string) error {
				*field = v
				return (&config.Config{}).AddProject(child)
			}
		}
		flagFor("--project", "Project name", filepath.Base(root), set(&child.Name))
		flagFor("--ticket-prefix", "Ticket prefix", config.DefaultTicketPrefix, set(&child.TicketPrefix))
		flagFor("--build", "Build command (empty for none)", "", set(&child.Build))
		flagFor("--test", "Test command (empty for none)", "", set(&child.Test))
		flagFor("--lint", "Lint command (empty for none)", "", set(&child.Lint))
		flagFor("--docs", "Docs command (empty for none)", "", set(&child.Docs))
	} else {
		registered := &config.Config{}
		for {
			path := a.ask("Path of a child repository (empty when done)", "", func(v string) error {
				return checkChildPath(root, v)
			})
			if path == "" {
				break
			}
			name := a.ask("Name of this child", filepath.Base(filepath.Join(root, path)), func(v string) error {
				if strings.HasPrefix(v, "-") {
					return errors.New("a name cannot start with -")
				}
				return registered.AddProject(config.Project{Name: v, Path: path})
			})
			children = append(children, []string{"project", "add", name, path})
		}
	}
	flagFor("--agent", "Coding agents, comma-separated (claude, opencode, pi)", "claude", func(v string) error {
		_, err := install.ParseAgents(v)
		return err
	})
	if a.yes("Install the git hooks that keep ticket changes off feature branches?", false) {
		installStep = append(installStep, "--hooks")
	}

	steps := append([][]string{installStep}, children...)
	if !a.ended {
		fmt.Println("\nThis will run:")
		for _, step := range steps {
			fmt.Println("  " + commandLine(step))
		}
	}
	confirmed := a.yes("Run this?", true)
	if a.ended {
		return errf("input ended before the confirmation; nothing was written")
	}
	if !confirmed {
		return errf("nothing was written")
	}
	return runSteps(steps)
}

// checkChildPath accepts what `project add` accepts, except the root itself:
// `project add` takes it under the umbrella layout and doctor then reports it.
func checkChildPath(root, path string) error {
	if path == "" {
		return nil
	}
	if strings.HasPrefix(path, "-") {
		return errors.New("a path cannot start with -")
	}
	abs := filepath.Join(root, path)
	if abs == filepath.Clean(root) {
		return errors.New("that is the board's own directory, not a child repository")
	}
	if fi, err := os.Stat(abs); err != nil || !fi.IsDir() {
		return fmt.Errorf("no directory %q under %s", path, root)
	}
	return nil
}

// runSteps runs each pickle command in turn. It stops at the first failure and
// prints the commands left, so they can be run by hand.
func runSteps(steps [][]string) int {
	for i, step := range steps {
		code := Run(Payload, Version, step)
		if code == exitOK {
			continue
		}
		if rest := steps[i+1:]; len(rest) > 0 {
			fmt.Fprintf(os.Stderr, "pickle install: `%s` failed; not run:\n", commandLine(step))
			for _, s := range rest {
				fmt.Fprintln(os.Stderr, "  "+commandLine(s))
			}
		}
		return code
	}
	return exitOK
}

func commandLine(args []string) string {
	line := "pickle"
	for _, arg := range args {
		line += " " + run.ShellQuote(arg)
	}
	return line
}
