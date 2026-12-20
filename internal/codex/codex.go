// Package codex adds OpenAI Codex CLI support: it finds the codex executable,
// builds the environment of a profile (a CODEX_HOME), reads the account's rate
// limits and runs codex with failover between profiles.
package codex

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

const (
	// HomeVar names the variable that selects a codex home directory.
	HomeVar = "CODEX_HOME"

	queryTimeout = 30 * time.Second
	// The shorter window is the five-hour one; anything longer than a day is the weekly one.
	dayMinutes = 24 * 60
)

// SharedEntries are linked from the default codex home into every profile.
var SharedEntries = []string{"sessions", "archived_sessions", "skills", "rules", "AGENTS.md", "config.toml", "hooks.json"}

// scrubbed lists variables that override the login of a codex home.
var scrubbed = []string{HomeVar, "OPENAI_API_KEY", "CODEX_API_KEY", "CODEX_ACCESS_TOKEN"}

// Environ returns base without credential variables and with CODEX_HOME set to
// home. Names are matched case-insensitively because Windows treats them that way.
func Environ(base []string, home string) []string {
	env := make([]string, 0, len(base)+1)
	for _, entry := range base {
		name, _, _ := strings.Cut(entry, "=")
		if !isScrubbed(name) {
			env = append(env, entry)
		}
	}
	return append(env, HomeVar+"="+home)
}

func isScrubbed(name string) bool {
	for _, v := range scrubbed {
		if strings.EqualFold(name, v) {
			return true
		}
	}
	return false
}

// Find returns the codex executable. The npm install puts a script on the PATH
// that starts a native binary; that binary is returned when it is there, since
// a batch script mangles arguments and killing it leaves codex running.
func Find() (string, error) {
	path, err := exec.LookPath("codex")
	if err != nil {
		return "", errors.New("codex executable not found in PATH")
	}
	if ext := strings.ToLower(filepath.Ext(path)); ext == ".cmd" || ext == ".bat" || ext == ".ps1" {
		pattern := filepath.Join(filepath.Dir(path), "node_modules", "@openai", "codex", "node_modules", "@openai", "codex-*", "vendor", "*", "bin", "codex.exe")
		if found, err := filepath.Glob(pattern); err == nil && len(found) > 0 {
			return found[0], nil
		}
	}
	return path, nil
}

// Window is one rate limit window of an account.
type Window struct {
	UsedPercent float64
	ResetsAt    time.Time
}

// Limits is the usage of an account; an unknown window is nil.
type Limits struct {
	FiveHour *Window
	SevenDay *Window
	// Exhausted reports that codex cannot be used until a reset.
	Exhausted bool
}

type wireWindow struct {
	UsedPercent        float64 `json:"usedPercent"`
	WindowDurationMins int     `json:"windowDurationMins"`
	ResetsAt           int64   `json:"resetsAt"`
}

type wireLimits struct {
	RateLimits struct {
		Primary     *wireWindow `json:"primary"`
		Secondary   *wireWindow `json:"secondary"`
		ReachedType *string     `json:"rateLimitReachedType"`
	} `json:"rateLimits"`
}

func (w wireLimits) limits() Limits {
	out := Limits{Exhausted: w.RateLimits.ReachedType != nil}
	for _, in := range []*wireWindow{w.RateLimits.Primary, w.RateLimits.Secondary} {
		if in == nil {
			continue
		}
		window := &Window{UsedPercent: in.UsedPercent}
		if in.ResetsAt > 0 {
			window.ResetsAt = time.Unix(in.ResetsAt, 0).UTC()
		}
		if in.UsedPercent >= 100 {
			out.Exhausted = true
		}
		if in.WindowDurationMins > dayMinutes {
			out.SevenDay = window
		} else {
			out.FiveHour = window
		}
	}
	return out
}

// ReadLimits asks `codex app-server` for the rate limits of the account logged
// in at home. It costs no usage.
func ReadLimits(ctx context.Context, bin string, environ []string, home string) (Limits, error) {
	ctx, cancel := context.WithTimeout(ctx, queryTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, "app-server")
	cmd.Env = Environ(environ, home)
	cmd.WaitDelay = time.Second
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return Limits{}, fmt.Errorf("codex app-server: %w", err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return Limits{}, fmt.Errorf("codex app-server: %w", err)
	}
	if err := cmd.Start(); err != nil {
		return Limits{}, fmt.Errorf("start codex app-server: %w", err)
	}
	// The server exits when its input ends.
	defer func() {
		_ = stdin.Close()
		_ = cmd.Wait()
	}()

	requests := `{"id":1,"method":"initialize","params":{"clientInfo":{"name":"switchyard","version":"1"}}}
{"method":"initialized"}
{"id":2,"method":"account/rateLimits/read"}
`
	if _, err := io.WriteString(stdin, requests); err != nil {
		return Limits{}, fmt.Errorf("codex app-server: %w", err)
	}
	lines := bufio.NewReader(stdout)
	for {
		line, err := lines.ReadBytes('\n')
		var reply struct {
			ID     int             `json:"id"`
			Result json.RawMessage `json:"result"`
			Error  *struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		if json.Unmarshal(line, &reply) == nil && reply.ID == 2 {
			if reply.Error != nil {
				return Limits{}, fmt.Errorf("read codex rate limits: %s", reply.Error.Message)
			}
			var w wireLimits
			if err := json.Unmarshal(reply.Result, &w); err != nil {
				return Limits{}, fmt.Errorf("read codex rate limits: %w", err)
			}
			return w.limits(), nil
		}
		if err != nil {
			return Limits{}, errors.New("read codex rate limits: codex app-server ended without an answer")
		}
	}
}

// LoggedIn reports whether home holds a ChatGPT login. Only the wording of
// `codex login status` is looked at; no credential is read.
func LoggedIn(ctx context.Context, bin string, environ []string, home string) (bool, error) {
	cmd := exec.CommandContext(ctx, bin, "login", "status")
	cmd.Env = Environ(environ, home)
	out, err := cmd.CombinedOutput()
	var exitErr *exec.ExitError
	if err != nil && !errors.As(err, &exitErr) {
		return false, fmt.Errorf("codex login status: %w", err)
	}
	return err == nil && bytes.Contains(out, []byte("ChatGPT")), nil
}

// LatestSession returns the ID of the session of directory cwd that was written
// last, at or after since, or "" if there is none. sessions is the sessions
// directory of a codex home.
func LatestSession(sessions, cwd string, since time.Time) string {
	var id string
	var newest time.Time
	// A trailing separator makes WalkDir follow a sessions directory that is a link.
	_ = filepath.WalkDir(sessions+string(filepath.Separator), func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || filepath.Ext(path) != ".jsonl" {
			return nil
		}
		info, err := d.Info()
		if err != nil || info.ModTime().Before(since) || !info.ModTime().After(newest) {
			return nil
		}
		if found := sessionIn(path, cwd); found != "" {
			id, newest = found, info.ModTime()
		}
		return nil
	})
	return id
}

// sessionIn returns the session ID of the rollout file if it belongs to cwd.
func sessionIn(path, cwd string) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer func() { _ = f.Close() }()
	line, err := bufio.NewReader(f).ReadBytes('\n')
	if err != nil {
		return ""
	}
	var meta struct {
		Type    string `json:"type"`
		Payload struct {
			ID  string `json:"id"`
			Cwd string `json:"cwd"`
		} `json:"payload"`
	}
	if json.Unmarshal(line, &meta) != nil || meta.Type != "session_meta" || !sameDir(meta.Payload.Cwd, cwd) {
		return ""
	}
	return meta.Payload.ID
}

func sameDir(a, b string) bool {
	x, errX := os.Stat(a)
	y, errY := os.Stat(b)
	return errX == nil && errY == nil && os.SameFile(x, y)
}
