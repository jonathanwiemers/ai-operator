package runner

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"

	"github.com/jonathanwiemers/ai-operator/internal/planarea"
)

// The areas file (.ai-operator/areas.yaml) in an implement run: agents that
// can change it are told its limits, and the review loop checks a changed one.

// areasReviewer is the reviewer of the check's findings. No reviewer found
// them: they are not stored as review findings.
const areasReviewer = "areas-file"

// maxAreaFindings bounds the findings of one file, which go into the fix
// prompt and the report; the last one counts the rest.
const maxAreaFindings = 50

// HasAreasFile is whether origin/<base> has the areas file.
func (m *Mirror) HasAreasFile(ctx context.Context, base string) bool {
	out, err := m.run(ctx, false, "ls-tree", "--name-only", "--end-of-options", "refs/remotes/origin/"+base, "--", planarea.File)
	return err == nil && out != ""
}

// areasNote tells the implementer the limits of the areas file on base.
func areasNote(base string) string {
	return "The default branch " + base + " has an areas file, which names the parts of the project a plan can be about. " +
		"When you change it, keep to its rules.\n\n" + planarea.Rules
}

// ChangedAreasFile returns the areas file at head when head adds or edits it
// compared with where it branched off origin/<base>. changed is false when
// head leaves or deletes it. A file over the limit is not read:
// planarea.ErrTooLarge.
func (m *Mirror) ChangedAreasFile(ctx context.Context, base, head string) (body string, changed bool, err error) {
	out, err := m.run(ctx, false, "diff", "--raw", "-z", "--no-renames", "--no-abbrev", "--end-of-options",
		"refs/remotes/origin/"+base+"..."+head, "--", planarea.File)
	if err != nil {
		return "", false, err
	}
	changes, err := parseRawDiff(out)
	if err != nil {
		return "", false, err
	}
	for _, c := range changes {
		if c.path != planarea.File || c.status == "D" {
			continue
		}
		size, err := m.run(ctx, false, "cat-file", "-s", c.newSHA)
		if err != nil {
			return "", false, err
		}
		if n, err := strconv.Atoi(size); err != nil {
			return "", false, fmt.Errorf("size of %s: %w", c.newSHA, err)
		} else if n > planarea.MaxBytes {
			return "", true, planarea.ErrTooLarge
		}
		body, err = m.run(ctx, false, "cat-file", "blob", c.newSHA)
		return body, err == nil, err
	}
	return "", false, nil
}

// checkAreas checks the committed areas file of the home tree and of every
// companion, where this branch changes it, and returns a blocking finding
// for each broken rule. It brings the agent's commits into the mirrors for
// that, without pushing. A check that cannot run fails the run: it decides
// on merging, so it must not pass silently.
func (run *implementRun) checkAreas(ctx context.Context) ([]Finding, error) {
	findings, err := run.r.checkAreasOf(ctx, run.r.Mirror, homeTree, run.glProject, run.branch, run.base)
	if err != nil {
		return nil, err
	}
	for _, c := range run.companions {
		more, err := run.r.checkAreasOf(ctx, c.mirror, c.slug, c.spec.Project, c.spec.Branch, c.base)
		if err != nil {
			return nil, err
		}
		findings = append(findings, more...)
	}
	return findings, nil
}

// checkAreasOf checks the areas file of one tree. Only a changed file gets a
// step in the run log.
func (r *Runner) checkAreasOf(ctx context.Context, m *Mirror, repo, project, branch, base string) ([]Finding, error) {
	fail := func(err error) error {
		return r.step(ctx, "check areas file", "project", project).fail(fmt.Errorf("checking the areas file of %s: %w", project, err))
	}
	imported, err := r.importTree(ctx, m, repo, branch, base)
	if err != nil {
		return nil, fail(err)
	}
	// Without an import, a refs/heads/<branch> is left from an earlier run.
	head := "refs/remotes/origin/" + branch
	if imported {
		head = "refs/heads/" + branch
	}
	if _, ok := m.resolve(ctx, head); !ok {
		if imported {
			return nil, fail(fmt.Errorf("%s is missing after the import", head))
		}
		return nil, nil // the branch has no commit yet
	}
	body, changed, err := m.ChangedAreasFile(ctx, base, head)
	tooLarge := errors.Is(err, planarea.ErrTooLarge)
	if err != nil && !tooLarge {
		return nil, fail(err)
	}
	if !changed {
		return nil, nil
	}
	s := r.step(ctx, "check areas file", "project", project)
	var problems []planarea.Problem
	if !tooLarge {
		_, problems, err = planarea.Parse([]byte(body))
	}
	if err != nil {
		problems = []planarea.Problem{{Message: err.Error()}}
	}
	findings := areaFindings(project, problems)
	s.done(fmt.Sprintf("%d problems", len(problems)), "problems", len(problems))
	return findings, nil
}

// areaFindings are the problems of a project's areas file as blocking
// findings.
func areaFindings(project string, problems []planarea.Problem) []Finding {
	var out []Finding
	for i, p := range problems {
		title := p.String()
		if rest := len(problems) - i; len(problems) > maxAreaFindings && i == maxAreaFindings-1 {
			title = fmt.Sprintf("%d more broken rules", rest)
		}
		out = append(out, Finding{Reviewer: areasReviewer, Severity: "major", File: planarea.File, Title: title,
			Detail: fmt.Sprintf("In the repository %s. The file must not break any of its rules.", project)})
		if len(out) == maxAreaFindings {
			break
		}
	}
	return out
}

// withoutAreas returns the reviewers' findings only.
func withoutAreas(findings []Finding) []Finding {
	return slices.DeleteFunc(findings, func(f Finding) bool { return f.Reviewer == areasReviewer })
}
