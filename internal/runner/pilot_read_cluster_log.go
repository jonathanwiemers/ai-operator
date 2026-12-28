package runner

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"slices"
	"strings"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/naming"
)

const (
	podLogLines    = 200  // shown when the model names no number
	maxPodLogLines = 2000 // shown at most
	// operatorLogLines are searched for lines to show: most of the operator's
	// log is about other projects.
	operatorLogLines = 5000
	maxPodLogBytes   = 8 << 20 // kept of what the cluster sends
	// maxPodLogText stays below maxPilotReadChars: the server would cut the
	// end off, which matters most.
	maxPodLogText = 38_000
	maxPodLogLine = 8000
)

// podLog shows the end of a container's log, for this project's pods and the
// operator's.
func (c pilotCluster) podLog(ctx context.Context, project *aiv1.AgentProject, a clusterArgs) (string, error) {
	what := "the pod " + a.Name + " in " + a.Namespace
	pod, err := c.Core.CoreV1().Pods(a.Namespace).Get(ctx, a.Name, metav1.GetOptions{})
	if err != nil {
		return "", clusterReadError(what, err)
	}
	operator := !c.ownsPod(pod) && c.isOperator(pod)
	if !operator && !c.ownsPod(pod) {
		return "", fmt.Errorf("refused: %s is not this project's, so only its status and events are readable, not its log", what)
	}
	var names []string
	for _, ct := range slices.Concat(pod.Spec.InitContainers, pod.Spec.Containers) {
		names = append(names, ct.Name)
	}
	if operator {
		names = []string{operatorContainer}
	}
	if a.Container == "" && len(names) == 1 {
		a.Container = names[0]
	}
	if !slices.Contains(names, a.Container) {
		return "", fmt.Errorf("name one of the containers: %s", strings.Join(names, ", "))
	}
	if a.Lines < 1 {
		a.Lines = podLogLines
	}
	a.Lines = min(a.Lines, maxPodLogLines)

	tail := int64(a.Lines)
	var filter *projectFilter
	if operator {
		if filter, err = c.projectFilter(ctx, project); err != nil {
			return "", fmt.Errorf("the operator's log is not shown, because lines about other projects cannot be told: %w", err)
		}
		tail = operatorLogLines
	}
	stream, err := c.Core.CoreV1().Pods(a.Namespace).GetLogs(a.Name,
		&corev1.PodLogOptions{Container: a.Container, Previous: a.Previous, TailLines: &tail}).Stream(ctx)
	if err != nil {
		return "", clusterReadError("the log of "+what, err)
	}
	defer func() { _ = stream.Close() }()
	raw, err := readEnd(stream, maxPodLogBytes)
	if err != nil {
		return "", clusterReadError("the log of "+what, err)
	}

	lines := slices.Collect(strings.Lines(string(raw)))
	read := len(lines)
	if filter != nil {
		lines = slices.DeleteFunc(lines, filter.foreign)
	}
	dropped := read - len(lines)
	text, shown := logEnd(lines, a.Lines)
	head := fmt.Sprintf("the last %d lines of container %s in %s", shown, a.Container, what)
	if dropped > 0 {
		head += fmt.Sprintf("; %d of the log's last %d lines name another project and are left out", dropped, read)
	}
	return head + ":\n" + text, nil
}

// readEnd reads r to its end and returns its last whole lines, at most limit
// bytes. A line that was cut is left out: half a secret is not redacted, and
// half a line does not show whose it is.
func readEnd(r io.Reader, limit int) ([]byte, error) {
	var end []byte
	cut := false
	chunk := make([]byte, 64<<10)
	for {
		n, err := r.Read(chunk)
		end = append(end, chunk[:n]...)
		done := errors.Is(err, io.EOF)
		if err != nil && !done {
			return nil, err
		}
		if len(end) > 2*limit || done && len(end) > limit {
			end = append(end[:0], end[len(end)-limit:]...)
			cut = true
		}
		if done {
			break
		}
	}
	if cut {
		_, end, _ = bytes.Cut(end, []byte("\n"))
	}
	return end, nil
}

// logEnd joins the last lines, as many as fit. It leaves a very long line
// out instead of cutting it: a secret cut in two is not redacted any more.
func logEnd(lines []string, limit int) (string, int) {
	size, first := 0, len(lines)
	for first > 0 && len(lines)-first < limit {
		line := strings.TrimRight(lines[first-1], "\r\n")
		if len(line) > maxPodLogLine {
			line = fmt.Sprintf("[a line of %d bytes is left out]", len(line))
		}
		if size += len(line) + 1; size > maxPodLogText {
			break
		}
		first--
		lines[first] = line
	}
	return strings.Join(lines[first:], "\n"), len(lines) - first
}

// operatorContainer is the operator's container in the chart's deployment.
const operatorContainer = "manager"

// isOperator reports whether pod is the operator's own, by the chart's
// labels. The web UI has another name label.
func (c pilotCluster) isOperator(pod *corev1.Pod) bool {
	return c.OperatorNamespace != "" && pod.Namespace == c.OperatorNamespace &&
		pod.Labels["app.kubernetes.io/name"] == "ai-operator" && pod.Labels[labelProject] == "" &&
		slices.ContainsFunc(pod.Spec.Containers, func(ct corev1.Container) bool { return ct.Name == operatorContainer })
}

// projectFilter finds the lines of the operator's log that are about another
// project. In doubt a line counts as foreign.
type projectFilter struct {
	namespace, operatorNamespace string
	name, path                   string
	own, others                  []string // lower case
	// shared names belong to this project and to one in another namespace.
	shared []string
}

// projectFilter needs every readable namespace: without the names of the
// projects in one, their lines could not be left out.
// The chart does not let the pilot list AgentProjects yet, so in a cluster
// this fails and the operator's log stays withheld.
func (c pilotCluster) projectFilter(ctx context.Context, project *aiv1.AgentProject) (*projectFilter, error) {
	f := &projectFilter{namespace: project.Namespace, operatorNamespace: c.OperatorNamespace,
		name: project.Name, path: project.Spec.GitLab.Project}
	f.own = projectNames(f.name, f.path)
	for _, ns := range c.Namespaces {
		var list aiv1.AgentProjectList
		if err := c.K8s.List(ctx, &list, client.InNamespace(ns)); err != nil {
			return nil, clusterReadError("AgentProjects in "+ns, err)
		}
		for i := range list.Items {
			p := &list.Items[i]
			if p.Namespace == project.Namespace && p.Name == project.Name {
				continue
			}
			path := p.Spec.GitLab.Project
			if strings.EqualFold(path, f.path) {
				path = "" // the same GitLab project
			}
			for _, name := range projectNames(p.Name, path) {
				if slices.Contains(f.own, name) {
					f.shared = append(f.shared, name)
				} else {
					f.others = append(f.others, name)
				}
			}
		}
	}
	return f, nil
}

// projectNames are the forms a log names a project in: its name, the start
// of its tasks' names, its GitLab path, the path in a URL, its directories.
func projectNames(name, path string) []string {
	names := []string{strings.ToLower(name), naming.Slug(name), strings.ToLower(path),
		strings.ToLower(url.PathEscape(path)), naming.ProjectSlug(path)}
	slices.Sort(names)
	return slices.DeleteFunc(slices.Compact(names), func(s string) bool { return s == "" })
}

// logEscapes are escapes whose letter would hide where a name begins.
var logEscapes = strings.NewReplacer(`\n`, " ", `\r`, " ", `\t`, " ")

func (f *projectFilter) foreign(line string) bool {
	line = ansiEscape.ReplaceAllString(line, "")
	var decoded strings.Builder
	foreign, ownNamespace := false, false
	if i := strings.IndexByte(line, '{'); i >= 0 {
		dec := json.NewDecoder(strings.NewReader(line[i:]))
		// By token: zap can write a key twice, and a map keeps only one.
		err := walkJSON(dec, "", "", 0, func(parent, key string, v any) {
			s, isString := v.(string)
			decoded.WriteString("\n" + s)
			if v == nil || isString && s == "" {
				return
			}
			switch {
			case key == "namespace":
				ownNamespace = ownNamespace || s == f.namespace
				foreign = foreign || s != f.namespace && s != f.operatorNamespace
			case projectKey(key) || projectKey(parent):
				// Also a project the cluster no longer has.
				foreign = foreign || !strings.EqualFold(s, f.name) && !strings.EqualFold(s, f.path)
			case isString && (workKey(key) || workKey(parent) && key == "name"):
				foreign = foreign || !strings.HasPrefix(s, naming.Slug(f.name)+"-")
			}
		})
		if foreign || err != nil && i == 0 {
			return true
		}
	}
	text := strings.ToLower(logEscapes.Replace(line + decoded.String()))
	ownNames, others := f.own, f.others
	if !ownNamespace { // a shared name can mean the other project
		ownNames = slices.DeleteFunc(slices.Clone(f.own), func(name string) bool { return slices.Contains(f.shared, name) })
		others = slices.Concat(f.others, f.shared)
	}
	var own [][2]int
	for _, name := range ownNames {
		own = append(own, nameSpans(text, name)...)
	}
	for _, name := range others {
		for _, at := range nameSpans(text, name) {
			// "shop" in "my-shop" is no other project when my-shop is this one.
			if !slices.ContainsFunc(own, func(o [2]int) bool { return o[0] <= at[0] && at[1] <= o[1] }) {
				return true
			}
		}
	}
	return false
}

// projectKey reports whether a log field holds a project.
func projectKey(key string) bool {
	return key == "project" || key == "child" || key == "agentproject"
}

// workKey reports whether a log field holds an object that belongs to a
// project. The names of tasks and their pods begin with the project's.
func workKey(key string) bool {
	switch key {
	case "task", "agenttask", "agentplan", "agentjob", "agentresearch", "pod", "pvc":
		return true
	}
	return false
}

// walkJSON calls visit for each plain value with its key and the key of the
// object around it, in lower case. A value in a list has the list's key.
func walkJSON(dec *json.Decoder, parent, key string, depth int, visit func(parent, key string, v any)) error {
	if depth > 50 {
		return errors.New("nested too deep")
	}
	tok, err := dec.Token()
	if err != nil {
		return err
	}
	switch tok {
	case json.Delim('{'):
		for dec.More() {
			name, err := dec.Token()
			if err != nil {
				return err
			}
			s, _ := name.(string)
			if err := walkJSON(dec, key, strings.ToLower(s), depth+1, visit); err != nil {
				return err
			}
		}
	case json.Delim('['):
		for dec.More() {
			if err := walkJSON(dec, parent, key, depth+1, visit); err != nil {
				return err
			}
		}
	default:
		visit(parent, key, tok)
		return nil
	}
	_, err = dec.Token() // the closing one
	return err
}

// nameSpans finds name in text where no letter or digit touches it.
func nameSpans(text, name string) [][2]int {
	var spans [][2]int
	for from := 0; ; {
		i := strings.Index(text[from:], name)
		if i < 0 {
			return spans
		}
		start, end := from+i, from+i+len(name)
		if (start == 0 || !isAlnum(text[start-1])) && (end == len(text) || !isAlnum(text[end])) {
			spans = append(spans, [2]int{start, end})
		}
		from = start + 1
	}
}

func isAlnum(b byte) bool {
	return b >= 'a' && b <= 'z' || b >= '0' && b <= '9'
}
