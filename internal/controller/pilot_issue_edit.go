package controller

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/pmezard/go-difflib/difflib"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/gitlab"
	"github.com/jonathanwiemers/ai-operator/internal/notify"
)

// The pilot proposes an edit of an issue's description (editIssue) as the
// whole new text, made from the version it read. The owners see the diff in
// the option and choose exactly that.

// operatorMark starts a marker of the operator. An issue's description keeps
// the lines that have one.
const operatorMark = "<!-- ai-operator:"

// fence is a line that opens or closes a code block.
var fence = regexp.MustCompile("^ {0,3}(`{3,}|~{3,})(.*)$")

// inCode says for each line whether it is within a fenced code block, whose
// text GitLab takes for no mention or quick action. A block without an end
// is none.
func inCode(lines []string) []bool {
	out := make([]bool, len(lines))
	start, mark := -1, ""
	for i, l := range lines {
		m := fence.FindStringSubmatch(l)
		switch {
		case m == nil:
		case start < 0 && !strings.Contains(m[2], "`"):
			start, mark = i, m[1]
		case start >= 0 && strings.HasPrefix(m[1], mark) && strings.TrimSpace(m[2]) == "":
			for j := start + 1; j < i; j++ {
				out[j] = true
			}
			start = -1
		}
	}
	return out
}

var codeSpan = regexp.MustCompile("`[^`]+`")

// defuseLine is notify.Defuse of a line outside a code block, which leaves
// code spans as they are: `@scope/name` must stay a package's name.
func defuseLine(l string) string {
	const at = "\x00"
	l = codeSpan.ReplaceAllStringFunc(strings.ReplaceAll(l, at, ""), func(s string) string { return strings.ReplaceAll(s, "@", at) })
	return strings.ReplaceAll(notify.Defuse(l), at, "@")
}

// editedDescription is the description now with the pilot's text: unchanged
// lines as they are, new ones ping nobody and run nothing, and neither does a
// line that the text takes out of a code block. A marker line that
// text lacks is added again, at the top when it was there, else at the end; one
// that now does not have is not taken over.
func editedDescription(now, text string) string {
	live := map[string]bool{} // the lines outside code blocks
	marks := map[string]int{}
	old := strings.Split(now, "\n")
	for i, code := range inCode(old) {
		l := old[i]
		if live[l] = live[l] || !code; strings.Contains(l, operatorMark) {
			marks[l]++
		}
	}
	var body []string
	lines := strings.Split(strings.Trim(text, "\n"), "\n")
	for i, code := range inCode(lines) {
		l := lines[i]
		switch {
		case marks[l] > 0:
			marks[l]--
		case strings.Contains(l, operatorMark):
			continue
		case !code && !live[l]:
			l = defuseLine(l)
		}
		body = append(body, l)
	}
	var top, end []string
	above := true
	for _, l := range old {
		mark := strings.Contains(l, operatorMark)
		above = above && (mark || strings.TrimSpace(l) == "")
		if !mark || marks[l] == 0 {
			continue
		}
		if marks[l]--; above {
			top = append(top, l)
		} else {
			end = append(end, l)
		}
	}
	var parts []string
	for _, p := range [][]string{top, body, end} {
		if t := strings.Trim(strings.Join(p, "\n"), "\n"); t != "" {
			parts = append(parts, t)
		}
	}
	return strings.Join(parts, "\n\n")
}

// issueEdit is the description of is with the text of a and the diff, or why
// the edit cannot be made: the description is not the one the pilot read, or
// the edit has no text, changes nothing or is too large to show.
func issueEdit(is *gitlab.Issue, a aiv1.PilotAction) (description, diff string, err error) {
	switch {
	case a.Version == "":
		return "", "", fmt.Errorf("the pilot did not read the description of #%d", a.IssueIID)
	case a.Version != aiv1.DescriptionVersion(is.Description):
		return "", "", fmt.Errorf("the description of #%d changed since the pilot read it", a.IssueIID)
	case strings.TrimSpace(a.Spec) == "":
		return "", "", errors.New("the new description has no text")
	}
	now := strings.ReplaceAll(is.Description, "\r\n", "\n")
	description = editedDescription(now, strings.ReplaceAll(a.Spec, "\r\n", "\n"))
	diff, err = difflib.GetUnifiedDiffString(difflib.UnifiedDiff{
		A: difflib.SplitLines(strings.Trim(now, "\n")), B: difflib.SplitLines(description), FromFile: fmt.Sprintf("#%d", a.IssueIID), ToFile: "proposed", Context: 3,
	})
	switch {
	case err != nil:
		return "", "", err
	case diff == "":
		return "", "", errors.New("it changes nothing")
	case len(diff) > aiv1.MaxPromptOptionChanges:
		return "", "", errors.New("the diff is too large to show; edit the issue by hand")
	}
	return description, diff, nil
}

// readIssueEdit is issueEdit on the issue as it is in GitLab now.
func readIssueEdit(ctx context.Context, gl gitlab.API, spec aiv1.AgentProjectSpec, a aiv1.PilotAction) (description, diff string, err error) {
	is, err := gl.GetIssue(ctx, spec.GitLab.Project, a.IssueIID)
	if err != nil {
		return "", "", fmt.Errorf("getting issue #%d: %w", a.IssueIID, err)
	}
	return issueEdit(is, a)
}

// editIssue writes the edit an owner chose.
func editIssue(ctx context.Context, gl gitlab.API, spec aiv1.AgentProjectSpec, a aiv1.PilotAction) (string, error) {
	desc, _, err := readIssueEdit(ctx, gl, spec, a)
	if err != nil {
		return "", err
	}
	_, err = gl.UpdateIssue(ctx, spec.GitLab.Project, a.IssueIID, gitlab.UpdateIssueOptions{Description: desc})
	return "", err
}
