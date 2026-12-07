package rules

import (
	"net/url"
	"regexp"
	"strings"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/notify"
)

// The repo lines "<prefix> repo <project> [merge]" of a milestone name the
// companion repositories its issues may change (docs/specs/
// cross-repo-changes.spec.md). Unlike the owners, rules and budget lines
// they stay in the spec: changing one re-plans the milestone.

// RepoLine is one "<prefix> repo <path-or-url> [merge]" line.
type RepoLine struct {
	// Project is the companion's full path, normalized (aiv1.NormalizeProject);
	// "" for a malformed line.
	Project string
	// Merge: the line ends in "merge", autopilot may merge the companion's
	// merge request (if the milestone is on autopilot and the target allows
	// it).
	Merge bool
	// Raw is the line as written, trimmed.
	Raw string
	// Problem says why the line is malformed or repeated; "" for a line
	// that names a project. Whether the project is a valid target is the
	// operator's check.
	Problem string
}

// Repos returns the repo lines of a milestone description, in order. A
// line for a project an earlier line names already has a Problem.
func Repos(description, prefix string) []RepoLine {
	var out []RepoLine
	for _, m := range notify.KeywordLine(prefix, "repo").FindAllStringSubmatch(description, -1) {
		l := RepoLine{Raw: strings.TrimSpace(m[0])}
		fields := strings.Fields(m[1])
		switch {
		case len(fields) == 0 || len(fields) > 2:
			l.Problem = "write `" + prefix + " repo <project path or URL> [merge]`"
		case len(fields) == 2 && !strings.EqualFold(fields[1], "merge"):
			l.Problem = "only `merge` may follow the project: write `" + prefix + " repo <project path or URL> [merge]`"
		default:
			p, ok := ProjectPath(fields[0])
			if !ok {
				l.Problem = "`" + fields[0] + "` is no project path (`group/project`) or GitLab URL"
				break
			}
			l.Project, l.Merge = p, len(fields) == 2
			for _, o := range out {
				if o.Project == p {
					l.Problem = "repeats the line for `" + p + "`"
				}
			}
		}
		if l.Problem != "" {
			l.Project, l.Merge = "", false
		}
		out = append(out, l)
	}
	return out
}

var projectPathRE = regexp.MustCompile(`^[A-Za-z0-9_.][A-Za-z0-9_.-]*(/[A-Za-z0-9_.][A-Za-z0-9_.-]*)+$`)

// ProjectPath reads a project's full path, "group/sub/project", or a GitLab
// URL of it ("https://gitlab.com/group/sub/project", also with "/-/…" or
// ".git"), and returns the path normalized (aiv1.NormalizeProject).
func ProjectPath(s string) (string, bool) {
	s = strings.TrimSpace(s)
	if strings.Contains(s, "://") {
		u, err := url.Parse(s)
		if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
			return "", false
		}
		s = u.Path
		if i := strings.Index(s+"/", "/-/"); i >= 0 {
			s = s[:i]
		}
		s = strings.TrimSuffix(strings.TrimRight(s, "/"), ".git")
	}
	s = strings.Trim(s, "/")
	if !projectPathRE.MatchString(s) {
		return "", false
	}
	for _, seg := range strings.Split(s, "/") {
		if seg == "." || seg == ".." {
			return "", false
		}
	}
	return aiv1.NormalizeProject(s), true
}

// AddRepo returns description with the line "<prefix> repo <project>
// [merge]" after its leading operator lines (the lines starting with prefix
// before the first other text), or first when there are none; unchanged
// when a repo line names project already.
func AddRepo(description, prefix, project string, merge bool) string {
	for _, l := range Repos(description, prefix) {
		if l.Project == aiv1.NormalizeProject(project) {
			return description
		}
	}
	line := prefix + " repo " + project
	if merge {
		line += " merge"
	}
	lines := strings.SplitAfter(description, "\n")
	at := 0
	for i, l := range lines {
		t := strings.TrimSpace(l)
		if t == prefix || strings.HasPrefix(t, prefix+" ") {
			at = i + 1
		} else if t != "" {
			break
		}
	}
	if at == 0 {
		if strings.TrimSpace(description) == "" {
			return line
		}
		return line + "\n\n" + description
	}
	end := "\n"
	if strings.HasSuffix(lines[at-1], "\r\n") {
		end = "\r\n"
	} else if !strings.HasSuffix(lines[at-1], "\n") {
		lines[at-1] += end // the description ends with its operator lines
	}
	return strings.Join(lines[:at], "") + line + end + strings.Join(lines[at:], "")
}
