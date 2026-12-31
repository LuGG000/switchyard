package codex

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/LuGG000/switchyard/internal/config"
	"github.com/LuGG000/switchyard/internal/launcher"
	"github.com/LuGG000/switchyard/internal/profiles"
	"github.com/LuGG000/switchyard/internal/state"
)

// fakeLog makes the test binary act as codex: it appends its CODEX_HOME and
// arguments to this file and exits.
const fakeLog = "SWITCHYARD_FAKE_CODEX_LOG"

func TestMain(m *testing.M) {
	if log := os.Getenv(fakeLog); log != "" {
		f, err := os.OpenFile(log, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
		if err != nil {
			os.Exit(2)
		}
		home := os.Getenv(HomeVar)
		_, _ = fmt.Fprintf(f, "%s|%s\n", filepath.Base(home), strings.Join(os.Args[1:], " "))
		_ = f.Close()
		// The first profile writes a session and fails as codex does at a limit.
		if filepath.Base(home) == "a" {
			cwd, _ := os.Getwd()
			meta, _ := json.Marshal(map[string]any{"type": "session_meta", "payload": map[string]string{"id": "sess-1", "cwd": cwd}})
			_ = os.WriteFile(filepath.Join(home, "sessions", "rollout.jsonl"), append(meta, '\n'), 0o600)
			os.Exit(1)
		}
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func TestEnviron(t *testing.T) {
	got := Environ([]string{"PATH=x", "openai_api_key=secret", "CODEX_HOME=old", "CODEX_API_KEY=s"}, "new")
	if want := []string{"PATH=x", "CODEX_HOME=new"}; !slices.Equal(got, want) {
		t.Errorf("Environ = %v, want %v", got, want)
	}
}

func TestResumeArgs(t *testing.T) {
	tests := []struct{ in, want string }{
		{"exec --json -s read-only hello", "exec --json -s read-only resume id go"},
		{"-m gpt-6-luna exec --skip-git-repo-check hello", "-m gpt-6-luna exec --skip-git-repo-check resume id go"},
		{"exec resume --last hello", "exec resume id go"},
		{"-m gpt-6-luna fix-it", "-m gpt-6-luna resume id go"},
		{"resume old --model=x", "--model=x resume id go"},
	}
	for _, tt := range tests {
		got := strings.Join(parse(strings.Fields(tt.in)).resume("id", "go"), " ")
		if got != tt.want {
			t.Errorf("resume(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
}

func TestLimits(t *testing.T) {
	var w wireLimits
	data := `{"rateLimits":{"primary":{"usedPercent":100,"windowDurationMins":300,"resetsAt":1797810960},"secondary":{"usedPercent":1,"windowDurationMins":10080},"rateLimitReachedType":null}}`
	if err := json.Unmarshal([]byte(data), &w); err != nil {
		t.Fatal(err)
	}
	got := w.limits()
	if !got.Exhausted || got.FiveHour.UsedPercent != 100 || got.SevenDay.UsedPercent != 1 || got.FiveHour.ResetsAt.Unix() != 1797810960 {
		t.Errorf("limits = %+v", got)
	}
}

// run runs the fake codex over the profiles a and b, with a limit for a
// according to aFull, which gets the number of the read. It returns the codex calls.
func run(t *testing.T, cfg config.Config, aFull func(read int) bool, args ...string) (string, int) {
	t.Helper()
	root := t.TempDir()
	var list []profiles.Profile
	for _, name := range []string{"a", "b"} {
		p := profiles.Profile{Name: name, Dir: filepath.Join(root, name)}
		if err := os.MkdirAll(filepath.Join(p.Dir, "sessions"), 0o700); err != nil {
			t.Fatal(err)
		}
		list = append(list, p)
	}
	log := filepath.Join(root, "log")
	cwd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	reads := 0
	var notice bytes.Buffer
	r := &Runner{
		Launcher: launcher.Launcher{Claude: self, Environ: append(os.Environ(), fakeLog+"="+log), Env: Environ},
		Store:    state.NewStore(filepath.Join(root, "state.json")),
		Profiles: list,
		Config:   cfg,
		Dir:      cwd,
		ReadLimits: func(_ context.Context, p profiles.Profile) (Limits, error) {
			full := false
			if p.Name == "a" {
				reads++
				full = aFull(reads)
			}
			return Limits{Exhausted: full, FiveHour: &Window{UsedPercent: 50, ResetsAt: time.Now().Add(time.Hour)}}, nil
		},
		Prepare: func(profiles.Profile) error { return nil },
		Poll:    time.Minute,
		Now:     time.Now,
		Notice:  &notice,
	}
	code, err := r.Run(context.Background(), list[0], args)
	if err != nil {
		t.Fatalf("Run: %v (%s)", err, notice.String())
	}
	data, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	return string(data), code
}

func TestRun(t *testing.T) {
	cfg := config.Default()
	cfg.Mode, cfg.ContinuePrompt = config.ModeAsk, "go"
	afterRun := func(read int) bool { return read > 1 }
	tests := []struct {
		name  string
		full  func(int) bool
		args  []string
		calls string
		code  int
	}{
		{"headless fails over and resumes", afterRun, []string{"exec", "--json", "hello"}, "a|exec --json hello\nb|exec --json resume sess-1 go\n", 0},
		{"full profile is skipped", func(int) bool { return true }, []string{"exec", "hello"}, "b|exec hello\n", 0},
		{"ask mode without an answer stays", afterRun, []string{"hello"}, "a|hello\n", 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			calls, code := run(t, cfg, tt.full, tt.args...)
			if calls != tt.calls || code != tt.code {
				t.Errorf("calls = %q, code %d; want %q, %d", calls, code, tt.calls, tt.code)
			}
		})
	}
}
