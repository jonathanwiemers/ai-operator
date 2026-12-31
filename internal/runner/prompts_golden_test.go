package runner

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"testing"

	"github.com/jonathanwiemers/ai-operator/internal/gitlab"
)

// The system prompts are cached by the engines: a change, also of one byte,
// costs every session its cache. They change only on purpose, together with
// these hashes (sha256 of the prompt).
func TestSystemPromptsAreUnchanged(t *testing.T) {
	for name, tc := range map[string]struct{ prompt, sha string }{
		"spec":       {specSystemPrompt, "5f8554056afcc514abae87365008b06e84a295d4183cb0ec8ce8146ee48d8508"},
		"implement":  {implementSystemPrompt, "d787792d8b9d0b6cc1816d13c456f375a69c6fc9d5239ed9fd18844f07ea2f27"},
		"bugbot":     {bugbotSystemPrompt, "22853472d19cf325d2ba58ec9d5f8d5b7c1b43ef8ecf5d81b74305a116105e50"},
		"security":   {securitySystemPrompt, "9251740c21e1e3f4f12d08efbd0a08f133ad8520a515d0478c92de5631de1f69"},
		"pilot":      {pilotSystemPrompt, "a79cef129c430bb4287616f2f038211b24d7bcdd77081f91a170c285c51cdaf5"},
		"pilotRules": {pilotRulesPrompt, "acba6301c97a35c00ccceba25e5275d3db2e66e555005e75124be01d51aad954"},
		"retro":      {retroSystemPrompt, "f2527e02ad681ebbee7db7abcb0301c87a638f19283e7d7d51303718296b8cb9"},
		"describe":   {describeSystemPrompt, "602fe49622e80041a3e0bdce43c8d88040b51583e796d07f8c57a7b062c6bb0e"},
		"research":   {researchSystemPrompt, "e8ded9ce76bf4b15b38ebdb9313e158d4d72d26489446bd76f3f40b762b44bea"},
		"draft":      {draftSystemPrompt, "60e6df7e59924c3e7325284788a9196f6021accb7320bd31fe40ba0060366402"},
		"plan":       {planSystemPrompt, "67d97f4650510c30a9284158e60d0761235b1109a464a6b61b16fc819ef0f592"},
		"lessons":    {lessonsSystemPrompt, "d685b2b3aaca8944ef387a40e2715e8f20ca5c74d2c3b106d73f6cfa15904748"},
	} {
		sum := sha256.Sum256([]byte(tc.prompt))
		if got := hex.EncodeToString(sum[:]); got != tc.sha {
			t.Errorf("the %s system prompt changed: sha256 %s, want %s", name, got, tc.sha)
		}
	}
}

// TestConflictFreshPrompt pins the prompt of a fresh conflict call byte
// for byte (golden).
func TestConflictFreshPrompt(t *testing.T) {
	issue := &gitlab.Issue{IID: 42, Title: "Add PayPal button", Description: "As a shopper I want to pay with PayPal."}
	got := buildConflictFreshPrompt(issue, "Did the button.", " a.go | 2 +-\n 1 file changed\n", "## Merge conflicts\n\nResolve.\n")
	want := "Resolve the merge conflicts of the merge request for issue #42. You start in a new session: " +
		"the work for the issue was done in another one and is committed on this branch (see `git log` and the diff " +
		"against the default branch). Resolve the conflicts only; do not continue or change the work for the issue " +
		"beyond what the merge needs.\n\n" +
		"## Add PayPal button\n\nAs a shopper I want to pay with PayPal.\n\n" +
		"## The implementer's notes\n\nCheck them against the code before relying on them. Your handoff " +
		"replaces them: keep them and add what the merge changed.\n\nDid the button.\n\n" +
		"## Changes of the merge request\n\n```\n a.go | 2 +-\n 1 file changed\n```\n\n" +
		"## Merge conflicts\n\nResolve.\n"
	if got != want {
		t.Fatalf("fresh conflict prompt changed:\n%q\nwant\n%q", got, want)
	}
	// Without notes and stat, those sections are left out.
	bare := buildConflictFreshPrompt(issue, " ", "\n", "C")
	if strings.Contains(bare, "notes") || strings.Contains(bare, "## Changes") || !strings.HasSuffix(bare, "pay with PayPal.\n\nC") {
		t.Fatalf("bare prompt: %q", bare)
	}
}
