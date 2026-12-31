// Package claudeenv builds the environment for child claude processes.
//
// Credentials in the environment take precedence over a config dir login, so
// they are removed to make sure the subscription login of the profile is used.
package claudeenv

import "strings"

// ConfigDirVar names the variable that selects a claude config directory.
const ConfigDirVar = "CLAUDE_CONFIG_DIR"

// accountDialogVar turns off claude's question before a conversation continues under another
// account. Continuing in another account is what switchyard is for, and claude -p would stop there.
const accountDialogVar = "CLAUDE_CODE_DISABLE_ACCOUNT_DIALOG"

// scrubbed lists variables that override or redirect the subscription login.
var scrubbed = []string{
	"ANTHROPIC_API_KEY",
	"ANTHROPIC_AUTH_TOKEN",
	"CLAUDE_CODE_OAUTH_TOKEN",
	"CLAUDE_CODE_USE_BEDROCK",
	"CLAUDE_CODE_USE_VERTEX",
	"CLAUDE_CODE_USE_FOUNDRY",
	"AWS_BEARER_TOKEN_BEDROCK",
	"ANTHROPIC_BEDROCK_BASE_URL",
	"ANTHROPIC_VERTEX_PROJECT_ID",
	"ANTHROPIC_VERTEX_BASE_URL",
	"ANTHROPIC_FOUNDRY_API_KEY",
	"ANTHROPIC_FOUNDRY_RESOURCE",
	"ANTHROPIC_FOUNDRY_BASE_URL",
}

// ForProfile returns base without credential variables, with CLAUDE_CONFIG_DIR
// set to configDir and the account dialog turned off unless base sets it. Names are matched case-insensitively
// because Windows treats them that way.
func ForProfile(base []string, configDir string) []string {
	env := make([]string, 0, len(base)+2)
	dialogSet := false
	for _, entry := range base {
		name, _, _ := strings.Cut(entry, "=")
		if isDropped(name) {
			continue
		}
		dialogSet = dialogSet || strings.EqualFold(name, accountDialogVar)
		env = append(env, entry)
	}
	if !dialogSet {
		env = append(env, accountDialogVar+"=1")
	}
	return append(env, ConfigDirVar+"="+configDir)
}

func isDropped(name string) bool {
	return strings.EqualFold(name, ConfigDirVar) || IsCredentialVar(name)
}

// IsCredentialVar reports whether name is a variable that overrides or
// redirects the subscription login.
func IsCredentialVar(name string) bool {
	for _, v := range scrubbed {
		if strings.EqualFold(name, v) {
			return true
		}
	}
	return false
}
