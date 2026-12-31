package interactive

import (
	"context"
	"errors"
	"io"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/LuGG000/switchyard/internal/history"
	"github.com/LuGG000/switchyard/internal/profiles"
	"github.com/LuGG000/switchyard/internal/state"
)

func TestAutoSwitchGoesBackAndForth(t *testing.T) {
	f := newFixture(t, "", "a-limited", "b-limited")
	f.runner.CarryContext = true
	// Waiting stands for the reset itself: the account that was limited first is free again.
	f.runner.Wait = func(_ context.Context, until time.Time) error {
		return f.store.Update(func(st *state.State) error {
			for name, p := range st.Profiles {
				if p.CooldownUntil.Equal(until) {
					delete(st.Profiles, name)
				}
			}
			return nil
		})
	}
	enough := errors.New("enough launches")
	prepare := f.runner.Prepare
	f.runner.Prepare = func(p profiles.Profile, args []string) ([]string, error) {
		if len(f.launches) == 4 {
			return nil, enough
		}
		return prepare(p, args)
	}
	if _, err := f.run(t); !errors.Is(err, enough) {
		t.Fatalf("Run = %v", err)
	}
	if want := []string{"a-limited", "b-limited", "a-limited", "b-limited"}; !slices.Equal(f.launches, want) {
		t.Errorf("launches = %v, want %v", f.launches, want)
	}
}

func TestUnansweredQuestionContinuesByItself(t *testing.T) {
	f := askFixture(t, 0)
	in, w := io.Pipe()
	defer func() { _ = w.Close() }()
	f.runner.In = in
	f.runner.AskTimeout = 100 * time.Millisecond
	var recorded []history.Entry
	f.runner.History = func(e history.Entry) { recorded = append(recorded, e) }

	if code, err := f.run(t); err != nil || code != 0 {
		t.Fatalf("Run = %d, %v", code, err)
	}
	if args, _ := f.lastReport(t); !resumed(args) {
		t.Errorf("args = %v, want the conversation continued", args)
	}
	if len(recorded) != 1 || recorded[0].How != history.Auto {
		t.Errorf("history = %+v, want one automatic switch", recorded)
	}
	if st, _ := f.store.Read(); len(st.AutoSwitches) != 1 {
		t.Errorf("an unanswered switch counts against the limits, got %v", st.AutoSwitches)
	}
}

func TestUnansweredButtonsContinueWithoutTheTerminal(t *testing.T) {
	f := askFixture(t, time.Minute)
	f.runner.AskTimeout = 200 * time.Millisecond
	f.playMod(t, func(*state.Decision) *state.Answer { return nil })

	if code, err := f.run(t); err != nil || code != 0 {
		t.Fatalf("Run = %d, %v", code, err)
	}
	if !slices.Equal(f.launches, []string{"a-limited", "b"}) || strings.Contains(f.out.String(), "Switch to b?") {
		t.Errorf("launches %v, output %q", f.launches, f.out.String())
	}
}

func TestRestartArgs(t *testing.T) {
	first := []string{"--continue", "--model", "haiku", "fix the bug"}
	limit := state.SwitchRequest{SessionID: "s1", Reason: state.ReasonRateLimit}
	manual := state.SwitchRequest{SessionID: "s1", Reason: state.ReasonManual}
	tests := []struct {
		name   string
		carry  bool
		req    state.SwitchRequest
		exists bool
		want   []string
	}{
		{"new conversation", false, limit, true, []string{"--model", "haiku"}},
		{"carried after a limit", true, limit, true, []string{"go on", "--resume", "s1", "--model", "haiku"}},
		{"carried by hand", true, manual, true, []string{"--resume", "s1", "--model", "haiku"}},
		{"nothing to carry yet", true, manual, false, []string{"--model", "haiku"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := &Runner{Out: io.Discard, ContinuePrompt: "go on",
				HasConversation: func(profiles.Profile, string) bool { return tt.exists }}
			if got := r.restartArgs(profiles.Profile{}, first, tt.carry, tt.req); !slices.Equal(got, tt.want) {
				t.Errorf("got %v, want %v", got, tt.want)
			}
		})
	}
}

func TestRequestOfAnotherRunIsIgnored(t *testing.T) {
	f := newFixture(t, "", "a", "b")
	f.runner.ID = "1"
	f.runner.Poll = 10 * time.Millisecond
	since := time.Now()
	err := f.store.Update(func(st *state.State) error {
		st.SwitchRequest = &state.SwitchRequest{Profile: "a", Reason: state.ReasonManual, Target: "b", Run: "2", RequestedAt: since.Add(time.Second)}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	if out, ok := f.runner.watch(ctx, f.runner.Profiles[0], since); ok {
		t.Errorf("took the request of another run: %+v", out.req)
	}
}
