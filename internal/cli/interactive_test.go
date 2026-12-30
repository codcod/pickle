package cli

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/codcod/pickle/internal/config"
)

// interactive runs `pickle install <args>` in the current directory with input
// as stdin.
func interactive(t *testing.T, input string, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	withStdin(t, input)
	stderr = captureStderr(t, func() {
		stdout = captureStdout(t, func() {
			code = Run(os.DirFS(repoRoot), "test", append([]string{"install"}, args...))
		})
	})
	return code, stdout, stderr
}

// shownCommands returns the lines printed between "This will run:" and the
// confirmation.
func shownCommands(t *testing.T, stdout string) []string {
	t.Helper()
	_, rest, ok := strings.Cut(stdout, "This will run:\n")
	if !ok {
		t.Fatalf("no commands shown:\n%s", stdout)
	}
	list, _, _ := strings.Cut(rest, "Run this?")
	var cmds []string
	for _, l := range strings.Split(strings.TrimSpace(list), "\n") {
		cmds = append(cmds, strings.TrimSpace(l))
	}
	return cmds
}

func loadInstalled(t *testing.T) *config.Config {
	t.Helper()
	cfg, err := config.Load(config.FileName)
	if err != nil {
		t.Fatal(err)
	}
	return cfg
}

func assertEmptyDir(t *testing.T) {
	t.Helper()
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Errorf("directory is not empty: %v", entries)
	}
}

func chdirNew(t *testing.T, dirs ...string) string {
	t.Helper()
	root := filepath.Join(t.TempDir(), "demo")
	for _, d := range append([]string{"."}, dirs...) {
		if err := os.MkdirAll(filepath.Join(root, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Chdir(root)
	return root
}

func TestInteractiveOneRepoDefaults(t *testing.T) {
	for _, flag := range []string{"-i", "--interactive"} {
		chdirNew(t)
		code, out, errOut := interactive(t, "1\n"+strings.Repeat("\n", 9), flag)
		if code != exitOK {
			t.Fatalf("%s: exit %d\n%s%s", flag, code, out, errOut)
		}
		if got, want := shownCommands(t, out), []string{"pickle install --in-tree"}; !slices.Equal(got, want) {
			t.Errorf("%s: shown %q, want %q", flag, got, want)
		}
		cfg := loadInstalled(t)
		if cfg.ResolvedLayout() != config.LayoutInTree || len(cfg.Projects) != 1 || cfg.Projects[0].Name != "demo" {
			t.Errorf("%s: layout %q, projects %+v", flag, cfg.ResolvedLayout(), cfg.Projects)
		}
	}
}

func TestInteractiveOneRepoEveryAnswer(t *testing.T) {
	chdirNew(t)
	code, out, errOut := interactive(t, "1\napp\nABC\njust build\necho 'it'\n-lint\nmake docs\nclaude,pi\ny\nyes\n", "-i")
	if code != exitOK {
		t.Fatalf("exit %d\n%s%s", code, out, errOut)
	}
	want := `pickle install --in-tree --project app --ticket-prefix ABC --build 'just build' --test 'echo '\''it'\''' --lint -lint --docs 'make docs' --agent 'claude,pi' --hooks`
	if got := shownCommands(t, out); !slices.Equal(got, []string{want}) {
		t.Errorf("shown %q\nwant  %q", got, want)
	}
	p := loadInstalled(t).Projects[0]
	if p.Name != "app" || p.TicketPrefix != "ABC" || p.Build != "just build" || p.Test != "echo 'it'" || p.Lint != "-lint" || p.Docs != "make docs" {
		t.Errorf("registered %+v", p)
	}
}

func TestInteractiveSeveralRepos(t *testing.T) {
	chdirNew(t, "api", "web")
	code, out, errOut := interactive(t, "2\napi\n\nweb\nfront\n\n\n\n\n", "-i")
	if code != exitOK {
		t.Fatalf("exit %d\n%s%s", code, out, errOut)
	}
	want := []string{"pickle install", "pickle project add api api", "pickle project add front web"}
	if got := shownCommands(t, out); !slices.Equal(got, want) {
		t.Errorf("shown %q, want %q", got, want)
	}
	cfg := loadInstalled(t)
	if cfg.ResolvedLayout() != config.LayoutUmbrella || len(cfg.Projects) != 2 ||
		cfg.Projects[0].Name != "api" || cfg.Projects[0].Path != "api" ||
		cfg.Projects[1].Name != "front" || cfg.Projects[1].Path != "web" {
		t.Errorf("layout %q, projects %+v", cfg.ResolvedLayout(), cfg.Projects)
	}
}

func TestInteractiveAsksAgain(t *testing.T) {
	t.Run("one repository", func(t *testing.T) {
		chdirNew(t)
		code, out, errOut := interactive(t, "\n3\n1\nde\x1b[Dmo\n\nabc\nABC\njust\x1b[A\n\n\n\n\nfoo\npi\nmaybe\nn\nhm\ny\n", "-i")
		if code != exitOK {
			t.Fatalf("exit %d\n%s%s", code, out, errOut)
		}
		if got, want := shownCommands(t, out), []string{"pickle install --in-tree --ticket-prefix ABC --agent pi"}; !slices.Equal(got, want) {
			t.Errorf("shown %q, want %q", got, want)
		}
	})
	t.Run("several repositories", func(t *testing.T) {
		chdirNew(t, "api", "web")
		// Refused paths: missing, the root spelled two ways, a flag. Refused
		// names: a flag, then a duplicate.
		code, out, errOut := interactive(t, "2\nnope\n.\n/\n-x\napi\n-n\n\nweb\napi\nweb\n\n\n\ny\n", "-i")
		if code != exitOK {
			t.Fatalf("exit %d\n%s%s", code, out, errOut)
		}
		want := []string{"pickle install", "pickle project add api api", "pickle project add web web"}
		if got := shownCommands(t, out); !slices.Equal(got, want) {
			t.Errorf("shown %q, want %q", got, want)
		}
	})
}

// TestInteractiveWritesNothingUnlessConfirmed ends the input after every line in
// turn, then declines.
func TestInteractiveWritesNothingUnlessConfirmed(t *testing.T) {
	one := strings.SplitAfter("1\napp\nABC\nb\nt\nl\nd\npi\ny\n", "\n")
	several := strings.SplitAfter("2\n..\nup\n\npi\ny\n", "\n")
	for _, answers := range [][]string{one, several} {
		all := strings.Join(answers, "")
		inputs := []string{all + "n\n"}
		for i := range answers {
			inputs = append(inputs, strings.Join(answers[:i], ""))
		}
		for _, input := range append(inputs, all) {
			chdirNew(t)
			if code, out, _ := interactive(t, input, "-i"); code != exitError {
				t.Errorf("input %q: exit %d, want %d\n%s", input, code, exitError, out)
			}
			assertEmptyDir(t)
		}
	}
}

func TestInteractiveRefusesExistingConfig(t *testing.T) {
	chdirNew(t)
	if err := os.WriteFile(config.FileName, []byte("# mine\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	code, out, errOut := interactive(t, "1\n", "-i")
	if code != exitUsage || out != "" || !strings.Contains(errOut, "already exists") {
		t.Errorf("exit %d, stdout %q, stderr %q", code, out, errOut)
	}
	if b, _ := os.ReadFile(config.FileName); string(b) != "# mine\n" {
		t.Errorf("pickle.toml changed: %q", b)
	}
}

func TestInteractiveTakesNoOtherFlag(t *testing.T) {
	for _, args := range [][]string{{"-i", "--agent", "pi"}, {"--in-tree", "-i"}, {"-i", "extra"}} {
		chdirNew(t)
		if code, out, _ := interactive(t, "1\n"+strings.Repeat("\n", 9), args...); code != exitUsage || out != "" {
			t.Errorf("%v: exit %d, stdout %q", args, code, out)
		}
		assertEmptyDir(t)
	}
}

func TestRunStepsStopsAtFailure(t *testing.T) {
	chdirNew(t, "web")
	Payload = os.DirFS(repoRoot)
	var code int
	errOut := captureStderr(t, func() {
		captureStdout(t, func() {
			code = runSteps([][]string{{"install"}, {"project", "add", "api", "gone"}, {"project", "add", "my web", "web"}})
		})
	})
	if code != exitError || !strings.Contains(errOut, "not run:\n  pickle project add 'my web' web\n") {
		t.Errorf("exit %d, stderr:\n%s", code, errOut)
	}
	if n := len(loadInstalled(t).Projects); n != 0 {
		t.Errorf("%d children registered after the failure, want 0", n)
	}
}
