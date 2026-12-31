package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/spf13/cobra"

	"github.com/LuGG000/switchyard/internal/codex"
	"github.com/LuGG000/switchyard/internal/config"
	"github.com/LuGG000/switchyard/internal/launcher"
	"github.com/LuGG000/switchyard/internal/linker"
	"github.com/LuGG000/switchyard/internal/profiles"
	"github.com/LuGG000/switchyard/internal/question"
)

const (
	codexProfilesSubdir = "codex-profiles"
	codexStateFile      = "codex-state.json"
	// codexPoll is how often a running interactive codex is checked for a limit.
	codexPoll = 30 * time.Second
)

func newCodexCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "codex",
		Short: "Profiles and limit failover for the OpenAI Codex CLI",
		Long: "Profiles and limit failover for the OpenAI Codex CLI. A codex profile is a CODEX_HOME with\n" +
			"its own ChatGPT login; it shares sessions and settings with ~/.codex. Codex profiles are\n" +
			"separate from the claude profiles; the failover settings in the config apply to both.",
	}
	cmd.AddCommand(newCodexAddCmd(), newCodexRunCmd(), newCodexListCmd(), newCodexRemoveCmd())
	return cmd
}

func codexManager() (*profiles.Manager, error) {
	dataDir, err := config.DataDir()
	if err != nil {
		return nil, err
	}
	return &profiles.Manager{Root: filepath.Join(dataDir, codexProfilesSubdir)}, nil
}

// codexSource is the default codex home, whose sessions and settings the profiles share.
func codexSource() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("locate home dir: %w", err)
	}
	return filepath.Join(home, ".codex"), nil
}

// linkCodex shares the entries of the default codex home with p.
func linkCodex(p profiles.Profile) ([]linker.Result, error) {
	source, err := codexSource()
	if err != nil {
		return nil, err
	}
	// Sessions must be shared even if codex has not written any yet.
	if err := os.MkdirAll(filepath.Join(source, "sessions"), 0o700); err != nil {
		return nil, fmt.Errorf("create sessions dir: %w", err)
	}
	return linker.Link(source, p.Dir, codex.SharedEntries)
}

func newCodexAddCmd() *cobra.Command {
	var existing bool
	cmd := &cobra.Command{
		Use:   "add <name>",
		Short: "Create a codex profile and log it in with ChatGPT",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			bin, err := codex.Find()
			if err != nil {
				return err
			}
			m, err := codexManager()
			if err != nil {
				return err
			}
			var p profiles.Profile
			if existing {
				source, err := codexSource()
				if err != nil {
					return err
				}
				if p, err = m.Adopt(args[0], source); err != nil {
					return err
				}
			} else {
				if p, err = m.Create(args[0]); err != nil {
					return err
				}
				if _, err := linkCodex(p); err != nil {
					return err
				}
				login := exec.CommandContext(cmd.Context(), bin, "login")
				login.Env = codex.Environ(os.Environ(), p.Dir)
				login.Stdin, login.Stdout, login.Stderr = cmd.InOrStdin(), cmd.OutOrStdout(), cmd.ErrOrStderr()
				if err := login.Run(); err != nil {
					return fmt.Errorf("codex login: %w (remove the profile with: switchyard codex remove %s)", err, p.Name)
				}
			}
			ok, err := codex.LoggedIn(cmd.Context(), bin, os.Environ(), p.Dir)
			if err != nil {
				return err
			}
			if !ok {
				return fmt.Errorf("profile %s has no ChatGPT login", p.Name)
			}
			printf(cmd, "Codex profile %s is logged in\n", p.Name)
			return nil
		},
	}
	cmd.Flags().BoolVar(&existing, "existing", false, "use the existing login in ~/.codex as the profile")
	return cmd
}

func newCodexRunCmd() *cobra.Command {
	var profileName string
	cmd := &cobra.Command{
		Use:   "run [flags] [-- codex args...]",
		Short: "Run codex with the active profile and fail over at a limit",
		Long: "Run codex with the login of a profile. Arguments after -- are passed to codex.\n\n" +
			"A profile at its limit is skipped. A headless run (run -- exec \"prompt\") continues in the\n" +
			"next profile by itself. An interactive run does so while running (mode auto) or asks after\n" +
			"you quit codex (mode ask).",
		RunE: func(cmd *cobra.Command, args []string) error {
			return runCodex(cmd, profileName, args)
		},
	}
	cmd.Flags().StringVarP(&profileName, "profile", "p", "", "profile to use instead of the active one")
	return cmd
}

func runCodex(cmd *cobra.Command, profileName string, args []string) error {
	bin, err := codex.Find()
	if err != nil {
		return err
	}
	cfg, err := loadConfig()
	if err != nil {
		return err
	}
	m, err := codexManager()
	if err != nil {
		return err
	}
	dataDir, err := config.DataDir()
	if err != nil {
		return err
	}
	store := newStore(dataDir, codexStateFile)
	start, err := resolveProfile(m, store, profileName)
	if err != nil {
		if profileName == "" {
			return errors.New("no codex profiles yet; create one with: switchyard codex add <name>")
		}
		return err
	}
	list, err := m.List()
	if err != nil {
		return err
	}
	dir, err := os.Getwd()
	if err != nil {
		return fmt.Errorf("locate working directory: %w", err)
	}
	environ := os.Environ()
	r := &codex.Runner{
		Launcher: launcher.Launcher{
			Claude:  bin,
			Environ: environ,
			Env:     codex.Environ,
			Stdin:   cmd.InOrStdin(),
			Stdout:  cmd.OutOrStdout(),
			Stderr:  cmd.ErrOrStderr(),
		},
		Store:    store,
		Profiles: list,
		Config:   cfg,
		Dir:      dir,
		ReadLimits: func(ctx context.Context, p profiles.Profile) (codex.Limits, error) {
			return codex.ReadLimits(ctx, bin, environ, p.Dir)
		},
		Prepare: func(p profiles.Profile) error {
			// Best effort: a conflicting entry stays as it is.
			_, _ = linkCodex(p)
			return markUsed(store, p)
		},
		Ask: func(_, to string, timeout time.Duration) (bool, bool) {
			return askSwitch(cmd, to, timeout)
		},
		Poll:   codexPoll,
		Now:    time.Now,
		Notice: cmd.ErrOrStderr(),
	}
	code, err := r.Run(cmd.Context(), start, args)
	if err != nil {
		return err
	}
	if code != 0 {
		return exitError{code: code, program: "codex"}
	}
	return nil
}

func newCodexListCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "list",
		Short: "List codex profiles, their login and their usage",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			bin, err := codex.Find()
			if err != nil {
				return err
			}
			m, err := codexManager()
			if err != nil {
				return err
			}
			list, err := m.List()
			if err != nil {
				return err
			}
			if len(list) == 0 {
				println(cmd, "No codex profiles yet. Create one with: switchyard codex add <name>")
				return nil
			}
			tw := tabwriter.NewWriter(cmd.OutOrStdout(), 0, 4, 2, ' ', 0)
			_, _ = fmt.Fprintln(tw, "NAME\tLOGIN\t5H\t7D")
			for _, p := range list {
				login, fiveHour, sevenDay := "logged out", "-", "-"
				if ok, err := codex.LoggedIn(cmd.Context(), bin, os.Environ(), p.Dir); err != nil {
					login = "unknown"
				} else if ok {
					login = "ChatGPT"
					if limits, err := codex.ReadLimits(cmd.Context(), bin, os.Environ(), p.Dir); err == nil {
						fiveHour, sevenDay = percent(limits.FiveHour), percent(limits.SevenDay)
					}
				}
				_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n", p.Name, login, fiveHour, sevenDay)
			}
			return tw.Flush()
		},
	}
}

func percent(w *codex.Window) string {
	if w == nil {
		return "-"
	}
	return fmt.Sprintf("%.0f%%", w.UsedPercent)
}

func newCodexRemoveCmd() *cobra.Command {
	var yes bool
	cmd := &cobra.Command{
		Use:     "remove <name>",
		Aliases: []string{"rm"},
		Short:   "Remove a codex profile and its login on this computer",
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			m, err := codexManager()
			if err != nil {
				return err
			}
			p, err := m.Get(args[0])
			if err != nil {
				return err
			}
			if !yes && !confirm(cmd, fmt.Sprintf("Remove codex profile %s?", p.Name)) {
				return errors.New("not removed (pass --yes to remove without asking)")
			}
			// Shared entries are links and are never followed.
			if err := m.Remove(p.Name); err != nil {
				return err
			}
			printf(cmd, "Removed codex profile %s\n", p.Name)
			return nil
		},
	}
	cmd.Flags().BoolVarP(&yes, "yes", "y", false, "remove without asking")
	return cmd
}

// askSwitch asks whether to continue in profile to; Enter and, with a timeout, no answer mean yes.
// Without a terminal there is nobody to ask and nothing happens.
func askSwitch(cmd *cobra.Command, to string, timeout time.Duration) (yes, expired bool) {
	in, ok := cmd.InOrStdin().(*os.File)
	if !ok || !isTerminal(in) {
		return false, false
	}
	hint := ""
	if timeout > 0 {
		hint = fmt.Sprintf(" [yes in %d s]", int(timeout.Seconds()))
	}
	printf(cmd, "Continue this session with profile %s? [Y/n]%s ", to, hint)
	line, err := question.Read(cmd.Context(), in, cmd.OutOrStdout(), timeout)
	if errors.Is(err, question.ErrTimeout) {
		printf(cmd, "\n")
		return true, true
	}
	answer := strings.ToLower(strings.TrimSpace(line))
	return err == nil && strings.HasSuffix(line, "\n") && (answer == "" || answer == "y" || answer == "yes"), false
}
