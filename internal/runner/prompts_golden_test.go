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
		"spec":       {specSystemPrompt, "ced634cde766a0a2e60a0dd6a24184ba2ae95bdeaaf80fb501121bba81b96f8c"},
		"implement":  {implementSystemPrompt, "cc175f9e7c9dd485d742f7d0075dced48ef36da808760dd05197fb855ee9d021"},
		"bugbot":     {bugbotSystemPrompt, "22853472d19cf325d2ba58ec9d5f8d5b7c1b43ef8ecf5d81b74305a116105e50"},
		"security":   {securitySystemPrompt, "9251740c21e1e3f4f12d08efbd0a08f133ad8520a515d0478c92de5631de1f69"},
		"pilot":      {pilotSystemPrompt, "35ba812f40102840a9973efcf20538f546620e883b66c9888d5403f734f42840"},
		"pilotRules": {pilotRulesPrompt, "acba6301c97a35c00ccceba25e5275d3db2e66e555005e75124be01d51aad954"},
		"retro":      {retroSystemPrompt, "4045a57f426e954ee971306d52634806668213370b3815ceafac61fa292c1167"},
		"describe":   {describeSystemPrompt, "602fe49622e80041a3e0bdce43c8d88040b51583e796d07f8c57a7b062c6bb0e"},
		"research":   {researchSystemPrompt, "e8ded9ce76bf4b15b38ebdb9313e158d4d72d26489446bd76f3f40b762b44bea"},
		"draft":      {draftSystemPrompt, "60e6df7e59924c3e7325284788a9196f6021accb7320bd31fe40ba0060366402"},
		"plan":       {planSystemPrompt, "badae1935e2a5480b03c861e323a7203d4570e4536c219daa90f076d84cfaae4"},
		"lessons":    {lessonsSystemPrompt, "c5eda5ebbc8cc2b70a4b2ee0461988a5b6c6bf61673704cba9fd18387a223792"},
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
