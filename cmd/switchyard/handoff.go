package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/LuGG000/switchyard/internal/claudeenv"
	"github.com/LuGG000/switchyard/internal/config"
	"github.com/LuGG000/switchyard/internal/profiles"
	"github.com/LuGG000/switchyard/internal/state"
)

func newHandoffCmd() *cobra.Command {
	var resume, fresh bool
	var sessionID string
	cmd := &cobra.Command{
		Use:   "handoff <name>",
		Short: "Ask the running session to continue in another profile",
		Long: "Ask a switchyard session to end claude and continue in the named profile: the session\n" +
			"this command runs in, else the one of the active profile, without asking. It only has an effect while claude was started with\n" +
			"switchyard run or switch. --resume continues the conversation in the new profile (name\n" +
			"its session with --session, else the most recent one of the directory), --fresh starts\n" +
			"a new one; without either, carry_context from the config decides.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, err := loadConfig()
			if err != nil {
				return err
			}
			dataDir, err := config.DataDir()
			if err != nil {
				return err
			}
			// Handoff must not depend on claude being in PATH, so no full manager is built.
			m := &profiles.Manager{Root: filepath.Join(dataDir, profilesSubdir)}
			store, err := newStateStore()
			if err != nil {
				return err
			}
			target, err := m.Get(args[0])
			if err != nil {
				return err
			}
			carry := cfg.CarryContext
			if resume || fresh {
				carry = resume
			}
			own := sessionProfile(m.Root)
			err = store.Update(func(st *state.State) error {
				current := own
				if current == "" {
					current = st.Active
				}
				if current == "" {
					return fmt.Errorf("no profile is active; there is no session to hand off")
				}
				if current == target.Name {
					return fmt.Errorf("%s is already the active profile", target.Name)
				}
				st.SwitchRequest = &state.SwitchRequest{
					Profile:     current,
					Reason:      state.ReasonManual,
					SessionID:   sessionID,
					Target:      target.Name,
					Carry:       &carry,
					RequestedAt: time.Now().UTC(),
					Run:         os.Getenv(state.RunVar),
				}
				return nil
			})
			if err != nil {
				return err
			}
			printf(cmd, "Handoff to %s requested\n", target.Name)
			return nil
		},
	}
	cmd.Flags().BoolVar(&resume, "resume", false, "continue the conversation in the new profile")
	cmd.Flags().BoolVar(&fresh, "fresh", false, "start a new conversation")
	cmd.Flags().StringVar(&sessionID, "session", "", "ID of the session to continue (default: the most recent one)")
	cmd.MarkFlagsMutuallyExclusive("resume", "fresh")
	return cmd
}

// sessionProfile is the profile of the claude session this command runs in, such as for the mod;
// empty outside of one. With two sessions open the active profile is only the newest one's.
func sessionProfile(root string) string {
	dir := os.Getenv(claudeenv.ConfigDirVar)
	if dir == "" || !strings.EqualFold(filepath.Clean(filepath.Dir(dir)), filepath.Clean(root)) {
		return ""
	}
	return filepath.Base(dir)
}
