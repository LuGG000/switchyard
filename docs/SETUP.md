# Setup guide

A complete walk-through from nothing to a working failover. The README has the five-line version.

Using the OpenAI Codex CLI? Install switchyard ([step 1](#1-install-switchyard)), then follow
[Codex CLI](#codex-cli); steps 2 to 8 are for Claude Code.

## What you need

- **Claude Code** (`claude`) installed and on your `PATH`. Tested with 2.1.296; switchyard uses its
  `--settings` option, hooks and status line, so very old versions may not work.
- **Subscription logins** (Pro or Max), one per account. API keys, Console, Bedrock, Vertex and Foundry
  accounts are not supported.
- **Windows, Linux or macOS.** Windows is verified by hand, Linux and macOS are built and tested in CI
  (see [Scope](../README.md#scope)).
- **Go 1.26 or newer, only to build from source.** The release binaries need nothing else: one
  executable, no runtime dependencies.
- The optional mod needs a Claude Code version that supports mods (an early-access feature; tested with 2.1.296).

## 1. Install switchyard

Pick one:

- **Release archive** (all systems): download the file for your system from the
  [releases page](https://github.com/LuGG000/switchyard/releases), unpack it and put `switchyard`
  (`switchyard.exe` on Windows) in a folder that is on your `PATH`, for example `~/.local/bin` or
  `%USERPROFILE%\.local\bin`. To check the download, see "Verify a download" in the README.
- **deb / rpm** (Linux): install the package from the releases page with your package manager.
- **From source**: `go install github.com/LuGG000/switchyard/cmd/switchyard@latest`.
- **Arch**: the recipes are in `packaging/aur` and `packaging/aur-bin`; they are not on the AUR yet.

Open a new terminal and check both programs are found:

```
switchyard --version
claude --version
```

## 2. Create the config and the first profile

```
switchyard init
```

This writes `config.toml` (Windows `%AppData%\switchyard`, Linux `~/.config/switchyard`, macOS
`~/Library/Application Support/switchyard`). If you already use claude, `init` finds your subscription
login in `~/.claude` and offers it as the first profile, without a new login. You can also do it later:

```
switchyard add main --existing
```

## 3. Add the other accounts

```
switchyard add second
```

This creates a profile and runs claude's login for it; follow the browser prompt and sign in with the **other**
account. If the browser stays signed in to the first account, sign out there or use a private window. Repeat for
every further account (profile names: 1-32 lowercase letters, digits, `-` or `_`).

## 4. Check it

```
switchyard list       # every profile and its login ("pro", "max")
switchyard doctor     # logins, settings that could override them, shared links
```

`doctor` prints `ok`, `warn` or `error` per check and exits with 1 when it finds an error. Each profile shares
your sessions, settings, skills and plugins with `~/.claude`, so a conversation can continue in another account.

## 5. Start claude through switchyard

```
switchyard run
```

Options for claude go after `--` (`switchyard run -- --model opus`). To make a plain `claude` do this, add
the function from `switchyard shell-init <bash|zsh|fish|powershell>` to your shell startup file. The line
for each shell is in the README under "Start it every time"; in PowerShell it is
`switchyard shell-init powershell | Out-String | Invoke-Expression` in `$PROFILE`.

## 6. Decide what happens at a limit

```
switchyard config                      # show the settings
switchyard config set mode auto        # auto (default) switches without asking, ask asks first
switchyard config set carry_context true
switchyard config set ask_timeout_seconds 30   # the question continues by itself after this long, 0 = wait for you
switchyard config set continue_prompt "Continue where you left off."   # default: go on working after a switch, "" = off
switchyard config set strategy sequential
switchyard config set proactive_threshold 90   # switch at 90 % of the five-hour window, 0 = off
switchyard config set proactive_threshold_weekly 80   # the same for the seven-day window, 0 = off
switchyard config set min_switch_interval_minutes 0    # wait this long after an automatic switch, 0 = off (default)
switchyard config set max_auto_switches_per_day 0      # at most this many automatic switches in 24 hours, 0 = off (default)
```

`carry_context` continues the conversation in the next account; that account then reads the whole conversation
again, which counts against its own limit. A running session picks up a change at its next limit.

## 7. Optional: the mod

```
switchyard mod install
```

Restart claude and type `/switchyard`: usage per account, buttons to switch, the "limit reached" question as
buttons while claude keeps running (mode `ask`), the failover settings and the colors. See `mod/README.md`.
To have the pane open whenever claude starts: `switchyard config set mod_autostart true` (or `/switchyard autostart on`).
The mod only shows and controls things; failover works without it, but only for claude started through
`switchyard run`.

## 8. Optional: VS Code

To use the profiles in the Claude Code extension for VS Code, set **Claude Code: Claude Process Wrapper** in the
VS Code user settings to the path of the switchyard executable (`where switchyard` or `which switchyard`) and
reload the window. Conversations then run in the active profile and move to the next one at a limit; see the
README section "VS Code". The Claude desktop app cannot be used with switchyard.

## 9. Updates

`switchyard update` checks for a newer release and `switchyard update --install` installs it; a running claude
session is not interrupted. The mod is updated with `claude plugin update switchyard-mod@switchyard`.

## Codex CLI

Needs switchyard 0.4.0 or newer, the Codex CLI (`codex`) on your `PATH` (tested with 0.180.0) and one ChatGPT
login per account. Claude Code is not needed.

1. Create the profiles. If codex is already logged in with a ChatGPT account, use that login as the first one:

   ```
   switchyard codex add main --existing   # or, without a login yet: switchyard codex add main
   switchyard codex add second
   ```

   `add` opens the browser login. Sign in with the **other** account for the second profile, in a private
   window if the browser is still signed in to the first.
2. Check that both profiles show `ChatGPT`, with their five-hour and seven-day usage:

   ```
   switchyard codex list
   ```

3. Decide what happens at a limit:

   ```
   switchyard config set mode auto   # switch while codex runs
   switchyard config set mode ask    # default: ask after you quit codex
   ```

4. Start codex through switchyard, in your project folder. A plain `codex` does not fail over.

   ```
   switchyard codex run                        # new session
   switchyard codex run -- resume              # pick an earlier session
   switchyard codex run -- resume --last       # continue the last one
   switchyard codex run -p second              # start with a particular profile
   switchyard codex run -- exec "prompt"       # headless, moves to the next profile by itself
   ```

A real usage limit and resuming a session under a different account are not verified. If resuming fails after a
switch, run `switchyard config set carry_context false`; the next account then starts a new session.

To remove a profile, run `switchyard codex remove <name>`.

## Removing switchyard

1. Remove every profile: `switchyard remove <name>` and `switchyard codex remove <name>` (a profile made with
   `--existing` loses only its link).
2. Remove the mod: `claude plugin uninstall switchyard-mod@switchyard`.
3. Remove the `switchyard shell-init` line from your shell startup file, if you added it (PowerShell:
   `notepad $PROFILE`; bash `~/.bashrc`; zsh `~/.zshrc`; fish `~/.config/fish/config.fish`), then open a
   new terminal. The README section "Start it every time" also shows how to turn it off for one
   terminal or one start.
4. In VS Code, clear the Claude Process Wrapper setting if you set it. Then delete the `switchyard` binary.
5. On Windows, if a desktop notification was ever shown: `Remove-Item HKCU:\Software\Classes\AppUserModelId\switchyard` (the name switchyard registered for its notifications).
6. Delete the profile folder (`%LocalAppData%\switchyard` on Windows, `~/.local/share/switchyard` on
   Linux and macOS) and the config folder from step 2.

   **Careful:** a profile made with `--existing` is a link to your real `~/.claude`. `switchyard remove` handles it
   safely; if you delete by hand instead, remove such a link alone first (Windows: `rmdir <data folder>\profiles\<name>`; Linux/macOS: `rm <data folder>/profiles/<name>`, no
   trailing slash and no `-r`). Deleting the folder recursively while the link exists can delete your
   sessions.

switchyard never changes your own Claude settings; it adds hooks and the status line per run only.

If something does not work, see [TROUBLESHOOTING.md](TROUBLESHOOTING.md).
