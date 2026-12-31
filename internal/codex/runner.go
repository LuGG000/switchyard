package codex

import (
	"context"
	"fmt"
	"io"
	"path/filepath"
	"time"

	"github.com/LuGG000/switchyard/internal/breaker"
	"github.com/LuGG000/switchyard/internal/config"
	"github.com/LuGG000/switchyard/internal/hooks"
	"github.com/LuGG000/switchyard/internal/launcher"
	"github.com/LuGG000/switchyard/internal/profiles"
	"github.com/LuGG000/switchyard/internal/selector"
	"github.com/LuGG000/switchyard/internal/state"
)

// headlessPrompt is sent to a resumed headless run when no continue prompt is configured.
const headlessPrompt = "Continue where you stopped."

// Runner runs codex over a set of profiles and moves on at a limit.
type Runner struct {
	// Launcher starts codex; its Claude field holds the codex executable.
	Launcher launcher.Launcher
	Store    *state.Store
	Profiles []profiles.Profile
	Config   config.Config
	// Dir is the working directory codex runs in unless -C says otherwise.
	Dir string
	// ReadLimits returns the limits of a profile.
	ReadLimits func(ctx context.Context, p profiles.Profile) (Limits, error)
	// Prepare is called before codex is started with p.
	Prepare func(p profiles.Profile) error
	// Ask decides about a switch in ask mode; nil never switches. With a positive timeout an
	// unanswered question switches, which expired reports.
	Ask func(from, to string, timeout time.Duration) (yes, expired bool)
	// Poll is how often a running interactive codex is checked for a limit.
	Poll   time.Duration
	Now    func() time.Time
	Notice io.Writer
}

// Run runs codex with args for start and returns its exit code. A profile at
// its limit is skipped before the start. A run that hits a limit continues in
// the next profile: a headless run once codex exits, an interactive one while it
// runs (mode auto) or after the user quits it (mode ask).
func (r *Runner) Run(ctx context.Context, start profiles.Profile, args []string) (int, error) {
	cmd := parse(args)
	dir := r.Dir
	if cmd.dir != "" {
		dir = cmd.dir
		if !filepath.IsAbs(dir) {
			dir = filepath.Join(r.Dir, dir)
		}
	}
	current, attempt, session, code := start, args, "", 0
	for {
		// ran tells a limit hit by a run from a profile that is skipped because it is full.
		ran := false
		if !r.exhausted(ctx, current) {
			if err := r.Prepare(current); err != nil {
				return code, err
			}
			started := r.Now()
			var stopped bool
			var err error
			code, stopped, err = r.launch(ctx, current, attempt, cmd.headless)
			if err != nil {
				return code, err
			}
			ran = true
			if !stopped && (cmd.headless && code == 0 || !r.exhausted(ctx, current)) {
				return code, nil
			}
			// The file time is coarser than the clock, so allow for it.
			if id := LatestSession(filepath.Join(current.Dir, "sessions"), dir, started.Add(-time.Second)); id != "" {
				session = id
			}
		}

		if err := r.markLimited(current); err != nil {
			return code, err
		}
		next, err := selector.NextProfile(r.Store, r.Profiles, r.Config.Strategy, selector.ThresholdsFromConfig(r.Config), current.Name, r.Now())
		if err != nil {
			return code, err
		}
		switch {
		case !ran:
		case !cmd.headless && r.Config.Mode == config.ModeAsk:
			if r.Ask == nil {
				return code, nil
			}
			// Without an answer a switch is automatic, so it has to be within the limits for those.
			timeout := time.Duration(r.Config.AskTimeout) * time.Second
			if breaker.Allowed(r.Store, breaker.FromConfig(r.Config), r.Now()) != nil {
				timeout = 0
			}
			yes, expired := r.Ask(current.Name, next.Name, timeout)
			if !yes {
				return code, nil
			}
			if expired {
				if err := breaker.Record(r.Store, r.Now()); err != nil {
					return code, err
				}
			}
		default:
			if err := breaker.Allowed(r.Store, breaker.FromConfig(r.Config), r.Now()); err != nil {
				return code, fmt.Errorf("profile %s reached its limit; automatic switching is paused: %w", current.Name, err)
			}
			if err := breaker.Record(r.Store, r.Now()); err != nil {
				return code, err
			}
		}
		_, _ = fmt.Fprintf(r.Notice, "switchyard: profile %s reached its limit, continuing with %s\n", current.Name, next.Name)
		current = next

		if session != "" && r.Config.CarryContext {
			prompt := r.Config.ContinuePrompt
			if prompt == "" && cmd.headless {
				prompt = headlessPrompt
			}
			attempt = cmd.resume(session, prompt)
		}
	}
}

// exhausted reads the limits of p, records them and reports whether p is at its
// limit. Limits that cannot be read count as available: codex reports the
// reason itself, for example a missing login.
func (r *Runner) exhausted(ctx context.Context, p profiles.Profile) bool {
	limits, err := r.ReadLimits(ctx, p)
	if err != nil {
		return false
	}
	if err := Record(r.Store, p.Name, limits, r.Now()); err != nil {
		_, _ = fmt.Fprintf(r.Notice, "switchyard: %v\n", err)
	}
	return limits.Exhausted
}

func (r *Runner) markLimited(p profiles.Profile) error {
	h := hooks.Handler{Store: r.Store, Profile: p.Name, Now: r.Now}
	return h.MarkLimited()
}

// launch runs codex once. An interactive run in auto mode is ended when the
// profile hits its limit, which stopped reports.
func (r *Runner) launch(ctx context.Context, p profiles.Profile, args []string, headless bool) (code int, stopped bool, err error) {
	l := r.Launcher
	if headless || r.Config.Mode != config.ModeAuto {
		code, err = l.Run(ctx, p, args)
		return code, false, err
	}
	stop := make(chan struct{})
	done := make(chan struct{})
	watched := make(chan bool, 1)
	l.Stop = stop
	go func() {
		ticker := time.NewTicker(r.Poll)
		defer ticker.Stop()
		for {
			select {
			case <-done:
				watched <- false
				return
			case <-ticker.C:
				if r.exhausted(ctx, p) {
					close(stop)
					watched <- true
					return
				}
			}
		}
	}()
	code, err = l.Run(ctx, p, args)
	close(done)
	return code, <-watched, err
}

// Record stores the usage of the named profile.
func Record(store *state.Store, name string, limits Limits, now time.Time) error {
	usage := func(w *Window) *state.Usage {
		if w == nil {
			return nil
		}
		return &state.Usage{UsedPercent: w.UsedPercent, ResetsAt: w.ResetsAt, UpdatedAt: now.UTC()}
	}
	return store.Update(func(st *state.State) error {
		entry := st.Profiles[name]
		entry.FiveHour, entry.SevenDay = usage(limits.FiveHour), usage(limits.SevenDay)
		if !limits.Exhausted {
			entry.CooldownUntil = time.Time{}
		}
		st.Profiles[name] = entry
		return nil
	})
}
