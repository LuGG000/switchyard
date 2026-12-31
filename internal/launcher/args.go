package launcher

import (
	"slices"
	"strings"
)

// booleanFlags are claude options without a value; a word after one of them is the prompt.
var booleanFlags = []string{
	"--allow-account-switch", "--allow-dangerously-skip-permissions", "--ax-screen-reader", "--bare",
	"--brief", "--chrome", "--dangerously-skip-permissions", "--disable-slash-commands",
	"--exclude-dynamic-system-prompt-sections", "--ide", "--no-chrome", "--restricted", "--safe-mode",
	"--strict-mcp-config", "--verbose", "-p", "--print",
}

// variadicFlags take every following word, so none of those is the prompt.
var variadicFlags = []string{
	"--add-dir", "--allowedTools", "--allowed-tools", "--betas", "--disallowedTools",
	"--disallowed-tools", "--file", "--mcp-config", "--tools",
}

// WithoutConversation returns args without what belongs to the first launch only: the prompt, so it
// is not sent again after a switch, and the options that choose a conversation. A word after an
// option this package does not know counts as that option's value and is kept.
func WithoutConversation(args []string) []string {
	kept := make([]string, 0, len(args))
	// taking is the option the next word belongs to: none, one that takes one word, or a variadic one.
	const none, one, many = 0, 1, 2
	taking := none
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			break
		}
		if !strings.HasPrefix(a, "-") {
			if taking != none {
				kept = append(kept, a)
			}
			if taking == one {
				taking = none
			}
			continue
		}
		taking = none
		name, _, inline := strings.Cut(a, "=")
		switch name {
		case "--continue", "-c", "--fork-session":
			continue
		case "--resume", "-r", "--session-id", "--from-pr", "--teleport":
			if !inline && i+1 < len(args) && !strings.HasPrefix(args[i+1], "-") {
				i++
			}
			continue
		}
		kept = append(kept, a)
		switch {
		case slices.Contains(variadicFlags, name):
			taking = many
		case !inline && !slices.Contains(booleanFlags, a):
			taking = one
		}
	}
	return kept
}
