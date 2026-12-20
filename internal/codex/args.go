package codex

import (
	"slices"
	"strings"
)

// valueFlags are the codex options that take their value as the next argument.
var valueFlags = []string{
	"-a", "--ask-for-approval", "--add-dir", "-C", "--cd", "-c", "--config", "--color", "--disable",
	"--enable", "--env", "-i", "--image", "--local-provider", "-m", "--model", "-o", "--output-last-message",
	"--output-schema", "-p", "--profile", "--remote", "--remote-auth-token-env", "-s", "--sandbox",
}

// command is a codex command line split into what a resumed run keeps.
type command struct {
	// global are the options before exec; all options of an interactive run.
	global []string
	// exec are the options after exec.
	exec     []string
	headless bool
	// dir is the value of -C or --cd.
	dir string
}

// parse splits args. Positional arguments other than exec (a prompt, a
// subcommand, a session ID) are dropped, since a resumed run replaces them.
func parse(args []string) command {
	var c command
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			break
		}
		if !strings.HasPrefix(a, "-") || a == "-" {
			if !c.headless && (a == "exec" || a == "e") {
				c.headless = true
			}
			continue
		}
		option := []string{a}
		name, value, attached := strings.Cut(a, "=")
		if !attached && slices.Contains(valueFlags, a) && i+1 < len(args) {
			i++
			value = args[i]
			option = append(option, value)
		}
		if name == "-C" || name == "--cd" {
			c.dir = value
		}
		if name == "--last" || name == "--all" {
			continue
		}
		if c.headless {
			c.exec = append(c.exec, option...)
		} else {
			c.global = append(c.global, option...)
		}
	}
	return c
}

// IsHeadless reports whether args run codex exec.
func IsHeadless(args []string) bool {
	return parse(args).headless
}

// resume returns the arguments continuing session id with the options of c.
// A headless run needs a prompt; an interactive one sends none if it is empty.
func (c command) resume(id, prompt string) []string {
	out := slices.Clone(c.global)
	if c.headless {
		out = append(out, "exec")
		out = append(out, c.exec...)
	}
	out = append(out, "resume", id)
	if prompt != "" {
		out = append(out, prompt)
	}
	return out
}
