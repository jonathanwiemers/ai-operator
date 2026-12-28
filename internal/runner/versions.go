package runner

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/go-logr/logr"
)

// versionOf is the first 12 hex characters of the SHA-256 of s.
func versionOf(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])[:12]
}

// promptVersion is the version of a call's system prompt as the runner sends
// it, role instructions included; "" without one. The language rule the agent
// side appends is not in it: it is the same for the whole installation.
func promptVersion(systemPrompt string) string {
	if systemPrompt == "" {
		return ""
	}
	return versionOf(systemPrompt)
}

// BuiltInPrompts is a version per role of lessons.PromptRoles, over all the
// built-in system prompts its calls start from. Role instructions, a
// milestone's rules and the notes a project's settings add are not in it, so
// it changes with an operator release only.
func BuiltInPrompts() map[string]string {
	versions := map[string]string{}
	for role, prompts := range builtInPrompts() {
		versions[role] = promptsVersion(prompts)
	}
	return versions
}

// promptsVersion is the version of several prompts together.
func promptsVersion(prompts []string) string { return versionOf(strings.Join(prompts, "\x00")) }

// builtInPrompts are the built-in system prompts of each role. The pilot's
// also cover its queue, its drafts of milestones and its assessments of
// dependency updates.
func builtInPrompts() map[string][]string {
	return map[string][]string{
		"spec":          {specSystemPrompt},
		"implement":     {implementSystemPrompt, stepsNoteText},
		"review":        {bugbotSystemPrompt, securitySystemPrompt},
		"describe":      {describeSystemPrompt},
		"pilot":         {pilotSystemPrompt, pilotRulesPrompt, pilotQueuePrompt, draftSystemPrompt, dependencyAssessSystem},
		"retrospective": {retroSystemPrompt},
		"plan":          {planSystemPrompt},
		"research":      {researchSystemPrompt},
		"lessons":       {lessonsSystemPrompt},
	}
}

// guideVersionTimeout bounds guideVersion, which runs before every call.
const guideVersionTimeout = 10 * time.Second

// guideVersion asks the agent for the guide version of the call about to
// start. It is a measurement: an error is logged and gives "".
func guideVersion(ctx context.Context, agent Agent, log logr.Logger) string {
	ctx, cancel := context.WithTimeout(ctx, guideVersionTimeout)
	defer cancel()
	v, err := agent.GuideVersion(ctx)
	if err != nil {
		log.Info("could not read the guide version, the call goes on without it", "error", err.Error())
		return ""
	}
	return v
}

// GuideVersion hashes the home checkout's guide files at HEAD.
func (a *LocalAgent) GuideVersion(ctx context.Context) (string, error) {
	return a.Workspace.GuideVersion(ctx)
}

// GuideVersion is the version of CLAUDE.md, a NUL byte and AGENTS.md as
// committed at HEAD, not as in the work tree. A missing file counts as empty;
// "" without a checkout, a commit or either file.
func (w *Workspace) GuideVersion(ctx context.Context) (string, error) {
	if !w.exists() {
		return "", nil
	}
	head, err := w.git(ctx, "rev-parse", "--verify", "--quiet", "HEAD^{commit}")
	if err != nil {
		return "", ctx.Err() // no commit yet, unless the time ran out
	}
	names := []string{"CLAUDE.md", "AGENTS.md"}
	list, err := w.git(ctx, "ls-tree", "--name-only", head, "--", names[0], names[1])
	if err != nil {
		return "", fmt.Errorf("listing the guide files: %w", err)
	}
	if list == "" {
		return "", nil
	}
	found, texts := strings.Split(list, "\n"), make([]string, len(names))
	for i, name := range names {
		if !slices.Contains(found, name) {
			continue
		}
		if texts[i], err = w.gitRaw(ctx, "cat-file", "blob", head+":"+name); err != nil {
			return "", fmt.Errorf("reading %s: %w", name, err)
		}
	}
	return versionOf(strings.Join(texts, "\x00")), nil
}
