package launcher

import (
	"slices"
	"testing"
)

func TestWithoutConversation(t *testing.T) {
	tests := []struct {
		name string
		args []string
		want []string
	}{
		{"prompt", []string{"fix the bug"}, []string{}},
		{"prompt after option value", []string{"--model", "haiku", "fix"}, []string{"--model", "haiku"}},
		{"prompt after boolean option", []string{"--verbose", "fix"}, []string{"--verbose"}},
		{"prompt before option", []string{"fix", "--model", "haiku"}, []string{"--model", "haiku"}},
		{"after separator", []string{"--model", "haiku", "--", "fix"}, []string{"--model", "haiku"}},
		{"variadic values", []string{"--add-dir", "a", "b", "--verbose"}, []string{"--add-dir", "a", "b", "--verbose"}},
		{"inline value", []string{"--model=haiku", "fix"}, []string{"--model=haiku"}},
		{"continue", []string{"--continue", "--model", "haiku"}, []string{"--model", "haiku"}},
		{"resume with id", []string{"-r", "abc", "--verbose"}, []string{"--verbose"}},
		{"bare resume", []string{"--resume"}, []string{}},
		{"session id and fork", []string{"--session-id=abc", "--fork-session"}, []string{}},
		{"unknown option keeps its word", []string{"--new-option", "value"}, []string{"--new-option", "value"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := WithoutConversation(tt.args); !slices.Equal(got, tt.want) {
				t.Errorf("got %v, want %v", got, tt.want)
			}
		})
	}
}
