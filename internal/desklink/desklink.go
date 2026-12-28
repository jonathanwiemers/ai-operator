// Package desklink builds links to the Desk (the web UI). The routes match
// web/src/main.ts. Every helper returns "" when the Desk's URL is not known.
package desklink

import (
	"net/url"
	"strconv"
	"strings"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
)

func project(base, ns, project string) string {
	base = strings.TrimRight(base, "/")
	if base == "" {
		return ""
	}
	return base + projectPath(ns, project)
}

func projectPath(ns, project string) string {
	return "/projects/" + url.PathEscape(ns) + "/" + url.PathEscape(project)
}

// Milestone is the Desk page of a milestone.
func Milestone(base, ns, proj string, iid int64) string {
	p := project(base, ns, proj)
	if p == "" {
		return ""
	}
	return p + "/milestones/" + strconv.FormatInt(iid, 10)
}

// MilestonePath is the Desk route of a milestone without the Desk's URL,
// for the Desk's own links (the UI API): never "".
func MilestonePath(ns, proj string, iid int64) string {
	return projectPath(ns, proj) + "/milestones/" + strconv.FormatInt(iid, 10)
}

// IssuePath is the Desk route of an issue of a milestone, without the
// Desk's URL: never "".
func IssuePath(ns, proj string, milestone, issue int64) string {
	return MilestonePath(ns, proj, milestone) + "/issues/" + strconv.FormatInt(issue, 10)
}

// TaskPath is the Desk route of an AgentTask without the Desk's URL: never
// "".
func TaskPath(ns, proj, task string) string {
	return projectPath(ns, proj) + "/tasks/" + url.PathEscape(task)
}

// Task is the Desk page of an AgentTask.
func Task(base, ns, proj, task string) string {
	p := project(base, ns, proj)
	if p == "" {
		return ""
	}
	return p + "/tasks/" + url.PathEscape(task)
}

// Prompt links to a prompt held by a task: the milestone page for the tasks of
// a milestone (Spec, Coordinate), the task page for an Implement task. The
// page scrolls to the prompt's card.
func Prompt(base string, holder *aiv1.AgentTask, promptID string) string {
	if holder == nil {
		return ""
	}
	var link string
	switch {
	case holder.Spec.Type == aiv1.TaskTypeImplement:
		link = Task(base, holder.Namespace, holder.Spec.ProjectRef, holder.Name)
	case holder.Spec.Milestone != nil:
		link = Milestone(base, holder.Namespace, holder.Spec.ProjectRef, holder.Spec.Milestone.IID)
	}
	if link == "" {
		return ""
	}
	return link + "#prompt-" + url.PathEscape(promptID)
}

// Problem links to the card of a problem of issue iid (0: of all) of holder, a
// milestone's Spec task or the Queue task: on the milestone's page or on the
// project's Loose issues tab.
func Problem(base string, holder *aiv1.AgentTask, iid int64) string {
	id := strconv.FormatInt(iid, 10)
	if m := holder.Spec.Milestone; m != nil {
		link := Milestone(base, holder.Namespace, holder.Spec.ProjectRef, m.IID)
		if link == "" {
			return ""
		}
		return link + "#problem-" + id
	}
	link := project(base, holder.Namespace, holder.Spec.ProjectRef)
	if link == "" {
		return ""
	}
	link += "?tab=loose"
	if iid != 0 {
		link += "#loose-" + id
	}
	return link
}

// Markdown is the link text for comments: a link to the Desk, or plain text
// when there is no URL.
func Markdown(u string) string {
	if u == "" {
		return "in the Desk"
	}
	return "[Answer in the Desk](" + u + ")"
}
