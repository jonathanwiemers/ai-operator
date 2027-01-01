// Package command reads the "/agent use" and "/agent effort" comments that
// pick the engine, model and effort of an issue's implementer, and turns
// them into the issue's model and effort labels, and the "/agent budget"
// comments that set the issue's budget, and the "/agent repo" comments that
// give the issue a companion repository (its agent-repo label).
package command

import (
	"fmt"
	"slices"
	"strings"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/gitlab"
	"github.com/jonathanwiemers/ai-operator/internal/marker"
	"github.com/jonathanwiemers/ai-operator/internal/rules"
)

// Routing is "/agent use …", "/agent effort …", "/agent budget …" or
// "/agent repo …".
type Routing struct {
	Verb string // "use", "effort", "budget" or "repo"
	// Args are the arguments; for "repo" the projects' normalized paths or
	// "none".
	Args []string
	// Only: the comment is nothing but the command. It starts no run and is
	// no input for the agent.
	Only bool
}

// ParseRouting reads a routing command from the first line of a comment.
func ParseRouting(body, prefix string) (Routing, bool) {
	rest, ok := strings.CutPrefix(strings.TrimSpace(body), prefix)
	if !ok || prefix == "" {
		return Routing{}, false
	}
	first, more, _ := strings.Cut(rest, "\n")
	if first != "" && first[0] != ' ' && first[0] != '\t' && first[0] != ':' {
		return Routing{}, false // "/agents …"
	}
	// Backticks would break out of the code spans of the answer.
	fields := strings.Fields(strings.ReplaceAll(strings.TrimLeft(first, ": \t"), "`", ""))
	if len(fields) == 0 {
		return Routing{}, false
	}
	verb := strings.ToLower(strings.TrimSuffix(fields[0], ":"))
	args := fields[1:]
	// Only the exact shapes are routing commands: "/agent use the existing
	// logger" is an instruction for the agent.
	switch {
	case verb == "use" && len(args) == 1 && strings.EqualFold(args[0], "default"):
	case verb == "use" && (len(args) == 2 || len(args) == 3) && knownEngine(args[0]):
	case verb == "effort" && len(args) == 1 && (strings.EqualFold(args[0], "default") || aiv1.ValidEffort(strings.ToLower(args[0]))):
	case verb == "budget" && len(args) == 1:
	case verb == "repo" && len(args) == 1 && strings.EqualFold(args[0], "none"):
		args[0] = "none"
	case verb == "repo" && len(args) > 0:
		// Each a path or a GitLab URL, kept as the path: a URL may be longer
		// than an echoed argument.
		for i, a := range args {
			p, ok := rules.ProjectPath(a)
			if !ok || len(p) > maxProject {
				return Routing{}, false // "/agent repo cleanup" is an instruction
			}
			args[i] = p
		}
	default:
		return Routing{}, false
	}
	for i, a := range args {
		if len(a) > maxArg && verb != "repo" {
			args[i] = a[:maxArg] + "…"
		}
	}
	return Routing{Verb: verb, Args: args, Only: strings.TrimSpace(more) == ""}, true
}

// maxArg bounds an argument echoed in the answer; maxProject a project
// path, which is not cut.
const (
	maxArg     = 64
	maxProject = 255
)

func knownEngine(s string) bool {
	e := aiv1.Engine(strings.ToLower(s))
	return e.ClaudeCLI() || e == aiv1.EngineCursor || e == aiv1.EngineVibe
}

// IsRoutingOnly reports whether a comment is nothing but a routing command.
func IsRoutingOnly(body, prefix string) bool {
	r, ok := ParseRouting(body, prefix)
	return ok && r.Only
}

// IsReview reports whether a comment is nothing but "/agent review": review
// the pushed head again, without the implementer.
func IsReview(body, prefix string) bool {
	rest, ok := strings.CutPrefix(strings.TrimSpace(body), prefix)
	return ok && prefix != "" && strings.EqualFold(strings.TrimSpace(strings.TrimPrefix(rest, ":")), "review")
}

// WithoutRouting drops the comments that are nothing but a routing command
// or "/agent review": the operator handles them, the agent has nothing to do
// with them.
func WithoutRouting(notes []gitlab.Note, prefix string) []gitlab.Note {
	return slices.DeleteFunc(slices.Clone(notes), func(n gitlab.Note) bool { return IsRoutingOnly(n.Body, prefix) || IsReview(n.Body, prefix) })
}

// Change is what routing commands do to an issue's labels and budget.
type Change struct {
	Add, Remove []string
	// Budget is the issue's new budget (spec.budgetUSD of its task), ""
	// back to the project's budget.perIssueUSD; nil: unchanged.
	Budget *string
	// Applied are the indexes of the commands that were valid.
	Applied []int
	// Lines tell the human what was done, or why a command was not.
	Lines []string
}

// Resolver decides whether "/agent repo" may name project: granted, it
// returns the project's normalized path and ""; refused, the reason. The
// controller builds it from the cluster's lists (aiv1.ResolveCompanion).
type Resolver func(project string) (string, string)

// Apply works out the label change of routing commands, oldest first, on an
// issue with the given labels. The last valid command per setting wins;
// invalid ones change nothing and say why. resolve decides which projects
// "/agent repo" may name.
func Apply(spec aiv1.AgentProjectSpec, resolve Resolver, labels []string, cmds []Routing) Change {
	prefix := spec.Workflow.CommandPrefix
	efforts := strings.Join(aiv1.Efforts, "|")
	usage := fmt.Sprintf("`%s use <engine> <model> [effort]`, `%s use default` or `%s effort <%s|default>`", prefix, prefix, prefix, efforts)
	// nil: unchanged, "": back to the profile.
	var model, effort *string
	// nil: unchanged, empty: no companion.
	var repo *[]string
	var ch Change
	for i, c := range cmds {
		text := strings.TrimSpace(fmt.Sprintf("%s %s %s", prefix, c.Verb, strings.Join(c.Args, " ")))
		switch {
		case c.Verb == "use" && len(c.Args) == 1 && strings.EqualFold(c.Args[0], "default"):
			v := ""
			model = &v
		case c.Verb == "use" && (len(c.Args) == 2 || len(c.Args) == 3):
			o, ok := spec.FindModel(aiv1.Engine(strings.ToLower(c.Args[0])), c.Args[1])
			if !ok {
				ch.Lines = append(ch.Lines, fmt.Sprintf("`%s` names no allowed model; allowed: %s.", text, allowed(spec)))
				continue
			}
			if len(c.Args) == 3 && !aiv1.ValidEffort(strings.ToLower(c.Args[2])) {
				ch.Lines = append(ch.Lines, fmt.Sprintf("`%s`: `%s` is no effort level (%s).", text, c.Args[2], efforts))
				continue
			}
			v := o.String()
			model = &v
			if len(c.Args) == 3 {
				e := strings.ToLower(c.Args[2])
				effort = &e
			}
		case c.Verb == "effort" && len(c.Args) == 1 && strings.EqualFold(c.Args[0], "default"):
			e := ""
			effort = &e
		case c.Verb == "effort" && len(c.Args) == 1 && aiv1.ValidEffort(strings.ToLower(c.Args[0])):
			e := strings.ToLower(c.Args[0])
			effort = &e
		case c.Verb == "budget" && len(c.Args) == 1:
			b := ""
			if !strings.EqualFold(c.Args[0], "default") {
				usd, err := aiv1.ParseBudget(c.Args[0])
				if err != nil {
					ch.Lines = append(ch.Lines, fmt.Sprintf("`%s`: %v; or `%s budget default` for the project's.", text, err, prefix))
					continue
				}
				b = usd
			}
			ch.Budget = &b
		case c.Verb == "repo" && len(c.Args) == 1 && c.Args[0] == "none":
			repo = &[]string{}
		case c.Verb == "repo" && len(c.Args) > 0:
			granted := resolveRepos(prefix, resolve, c.Args, &ch)
			if len(granted) == 0 {
				continue
			}
			repo = &granted
		default:
			ch.Lines = append(ch.Lines, fmt.Sprintf("`%s` is not understood; use %s.", text, usage))
			continue
		}
		ch.Applied = append(ch.Applied, i)
	}

	wf := spec.Workflow
	swap := func(prefix, value string) {
		label := prefix + value
		for _, l := range labels {
			if strings.HasPrefix(l, prefix) && (value == "" || l != label) {
				ch.Remove = append(ch.Remove, l)
			}
		}
		if value != "" && !slices.Contains(labels, label) {
			ch.Add = append(ch.Add, label)
		}
	}
	if model != nil {
		swap(wf.ModelLabelPrefix, *model)
		if *model == "" {
			ch.Lines = append(ch.Lines, "The implementer is back to the issue's profile.")
		} else {
			ch.Lines = append(ch.Lines, fmt.Sprintf("The implementer runs on `%s` from the next run on.", *model))
		}
	}
	if effort != nil {
		if *effort != "" {
			if capped, lowered := spec.CapEffort(*effort); lowered {
				ch.Lines = append(ch.Lines, fmt.Sprintf("The effort `%s` is above the project's maximum, so it is `%s`.", *effort, capped))
				*effort = capped
			}
		}
		swap(wf.EffortLabelPrefix, *effort)
		switch role, _, _ := spec.IssueRole(after(labels, ch)); {
		case *effort == "":
			ch.Lines = append(ch.Lines, "The effort is back to the profile's.")
		case !role.Engine.ClaudeCLI():
			ch.Lines = append(ch.Lines, fmt.Sprintf("The effort `%s` is set, but the implementer runs on %s, which has no effort setting, so it only counts once it runs on claude.", *effort, role.Engine))
		default:
			ch.Lines = append(ch.Lines, fmt.Sprintf("The implementer works with effort `%s` from the next run on.", *effort))
		}
	}
	switch {
	case ch.Budget == nil:
	case *ch.Budget == "":
		ch.Lines = append(ch.Lines, "The issue's budget is back to the project's (`budget.perIssueUSD`).")
	default:
		ch.Lines = append(ch.Lines, fmt.Sprintf("The issue's budget is $%s; on an autopilot milestone, autopilot pauses once its calls cost that much.", aiv1.ShowCost(aiv1.CostOf(*ch.Budget))))
	}
	switch {
	case repo == nil:
	case len(*repo) == 0:
		setRepoLabels(labels, nil, &ch)
		ch.Lines = append(ch.Lines, "The issue has no companion repository from the next run on.")
	case len(*repo) == 1:
		setRepoLabels(labels, *repo, &ch)
		ch.Lines = append(ch.Lines, fmt.Sprintf("The issue changes the companion repository `%s` too, from the next run on. "+
			"On an autopilot milestone, autopilot merges its merge request; otherwise the owners are asked to.", (*repo)[0]))
	default:
		setRepoLabels(labels, *repo, &ch)
		ch.Lines = append(ch.Lines, fmt.Sprintf("The issue changes the companion repositories `%s` too, from the next run on. "+
			"On an autopilot milestone, autopilot merges their merge requests; otherwise the owners are asked to.", strings.Join(*repo, "`, `")))
	}
	return ch
}

// after returns the labels once the change is made.
func after(labels []string, ch Change) []string {
	out := slices.DeleteFunc(slices.Clone(labels), func(l string) bool { return slices.Contains(ch.Remove, l) })
	return append(out, ch.Add...)
}

// Reply is the operator's answer to the commands.
func (ch Change) Reply() string {
	return "🤖 " + strings.Join(ch.Lines, "\n") + "\n" + marker.RoutingReply
}

func allowed(spec aiv1.AgentProjectSpec) string {
	var names []string
	for _, o := range spec.AllowedModels() {
		names = append(names, "`"+string(o.Engine)+" "+o.Name()+"`")
	}
	return strings.Join(names, ", ")
}

// companionRule explains which projects "/agent repo" may name.
func companionRule(prefix string) string {
	return fmt.Sprintf("A companion repository can be any project the cluster allows (`--cross-repo-allowed-projects`, "+
		"minus `--cross-repo-never-projects`) other than this one; `%s repo none` removes it.", prefix)
}

// resolveRepos resolves each project of "/agent repo A B …" and returns the
// granted ones, normalized, without duplicates, in the given order. Each
// refused project is named in ch.Lines with the reason.
func resolveRepos(prefix string, resolve Resolver, projects []string, ch *Change) []string {
	var granted []string
	for _, a := range projects {
		p, why := "", "cross-repo changes are off"
		if resolve != nil {
			p, why = resolve(a)
		}
		if why != "" {
			text := fmt.Sprintf("%s repo %s", prefix, a)
			ch.Lines = append(ch.Lines, fmt.Sprintf("`%s` is refused: %s. %s", strings.ReplaceAll(text, "`", ""), why, companionRule(prefix)))
			continue
		}
		if !slices.Contains(granted, p) {
			granted = append(granted, p)
		}
	}
	return granted
}

// setRepoLabels makes the issue's companion labels exactly the unscoped
// "agent-repo:<project>" of each of projects: every agent-repo label (either
// form) not among them goes, a legacy scoped one of a kept project too, and
// each missing one is added.
func setRepoLabels(labels, projects []string, ch *Change) {
	want := make([]string, len(projects))
	for i, p := range projects {
		want[i] = aiv1.RepoLabel(p)
	}
	for _, l := range labels {
		if _, ok := aiv1.RepoLabelProject(l); ok && !slices.Contains(want, l) {
			ch.Remove = append(ch.Remove, l)
		}
	}
	for _, l := range want {
		if !slices.Contains(labels, l) {
			ch.Add = append(ch.Add, l)
		}
	}
}
