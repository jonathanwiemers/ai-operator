package runner

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"regexp"
	"slices"
	"strings"
	"time"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/kubernetes"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/yaml"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/textutil"
)

// pilotCluster is what the pilot's cluster reads need. Their results can end
// up in a comment every project member reads, so each read builds its text
// from a fixed list of fields and never prints a pod, event or node as it is.
type pilotCluster struct {
	K8s  client.Reader        // the operator's own resources
	Core kubernetes.Interface // pods, logs, events and nodes
	// Namespaces are the readable ones (AI_PILOT_READ_NAMESPACES).
	Namespaces []string
	// OperatorNamespace is where the operator runs (AI_OPERATOR_NAMESPACE).
	OperatorNamespace string
	// Project is the pilot's AgentProject.
	Project types.NamespacedName
}

// reads are the operations for the read server; none without namespaces.
func (c pilotCluster) reads() []pilotRead {
	c.Namespaces = slices.DeleteFunc(slices.Clone(c.Namespaces), func(ns string) bool { return ns == "" })
	if len(c.Namespaces) == 0 {
		return nil
	}
	readable := strings.Join(c.Namespaces, ", ")
	namespace := pilotReadParam{Type: "string", Description: "One of: " + readable + ". Left out: all of them."}
	oneNamespace := pilotReadParam{Type: "string", Description: "One of: " + readable + ".", Required: true}
	return []pilotRead{
		c.read("cluster_pods", "Pods: phase, conditions, container states, restarts, last termination (such as OOMKilled), images, resources and node.",
			map[string]pilotReadParam{"namespace": namespace, "name": {Type: "string", Description: "Only this pod."}}, c.pods),
		c.read("cluster_pod_log", "The end of a container's log, for this project's pods. The operator's log is withheld unless the pilot may list all AgentProjects; lines that name another project are left out of it.",
			map[string]pilotReadParam{"namespace": oneNamespace, "name": {Type: "string", Description: "The pod.", Required: true},
				"container": {Type: "string", Description: "Needed when the pod has several."},
				"previous":  {Type: "boolean", Description: "The log of the container before its last restart."},
				"lines":     {Type: "integer", Description: fmt.Sprintf("How many lines, default %d, at most %d.", podLogLines, maxPodLogLines)}}, c.podLog),
		c.read("cluster_events", "Events of a namespace or of one object, newest first.",
			map[string]pilotReadParam{"namespace": oneNamespace,
				"kind": {Type: "string", Description: "Only objects of this kind, such as Pod."},
				"name": {Type: "string", Description: "Only objects with this name."}}, c.events),
		c.read("cluster_nodes", "Nodes: conditions, taints, allocatable resources and what the pods in the readable namespaces request on them.",
			map[string]pilotReadParam{"name": {Type: "string", Description: "Only this node."}}, c.nodes),
		c.read("cluster_tasks", "AgentTasks: a list with name, type and phase; with a name also the spec and status of a task of this project.",
			map[string]pilotReadParam{"namespace": namespace, "name": {Type: "string", Description: "Only this task."}}, c.tasks),
		c.read("cluster_project", "This AgentProject: spec and status. The variables of spec.agents.env show their names only.", nil, c.project),
	}
}

// clusterArgs are the parameters of a cluster read; what the model left out
// is empty.
type clusterArgs struct {
	Namespace, Name, Kind, Container string
	Previous                         bool
	Lines                            int
}

// read wraps an operation: it refuses a namespace outside the list before
// any request, and takes the values of the project's spec.agents.env out of
// the text and the error. An agent can print its environment, so they can
// stand in any log or message.
func (c pilotCluster) read(name, description string, params map[string]pilotReadParam,
	read func(context.Context, *aiv1.AgentProject, clusterArgs) (string, error)) pilotRead {
	return pilotRead{Name: name, Description: description, Params: params, Read: func(ctx context.Context, args map[string]any) (string, error) {
		var a clusterArgs
		a.Namespace, _ = args["namespace"].(string)
		a.Name, _ = args["name"].(string)
		a.Kind, _ = args["kind"].(string)
		a.Container, _ = args["container"].(string)
		a.Previous, _ = args["previous"].(bool)
		a.Lines, _ = args["lines"].(int)
		if _, given := args["namespace"]; given && !slices.Contains(c.Namespaces, a.Namespace) {
			return "", fmt.Errorf("refused: the namespace %q is not readable, only %s", a.Namespace, strings.Join(c.Namespaces, ", "))
		}
		var project aiv1.AgentProject
		if err := c.K8s.Get(ctx, c.Project, &project); err != nil {
			return "", clusterReadError("this AgentProject", err)
		}
		if err := resolveEnv(&project); err != nil {
			return "", err
		}
		secrets := newEnvSecrets(project.Spec.Agents.Env)
		text, err := read(ctx, &project, a)
		if err != nil {
			return "", errors.New(secrets.redact(err.Error()))
		}
		return secrets.redact(text), nil
	}}
}

// resolveEnv fills in the values project's spec.agents.env takes from
// elsewhere; the operator gave them to the runner. Without one it could not
// be redacted, so it fails. Of a pod's own fields nothing is secret.
func resolveEnv(project *aiv1.AgentProject) error {
	refs := strings.Split(os.Getenv(aiv1.EnvRedactRefs), ",")
	for i := range project.Spec.Agents.Env {
		e := &project.Spec.Agents.Env[i]
		if e.ValueFrom == nil || e.ValueFrom.FieldRef != nil || e.ValueFrom.ResourceFieldRef != nil {
			continue
		}
		ref := aiv1.EnvRef(*e)
		at := slices.Index(refs, ref)
		if ref == "" || at < 0 {
			return fmt.Errorf("not read: the operator cannot redact the value of %s from spec.agents.env yet. The pilot's next pod can", e.Name)
		}
		e.Value = os.Getenv(aiv1.EnvRedactValue(at))
	}
	return nil
}

// envReference is a variable inside another one's value, which Kubernetes
// expands: only the text around it stands in a log.
var envReference = regexp.MustCompile(`\$\([^)]*\)`)

// envSecrets are the values of spec.agents.env, to redact them.
type envSecrets struct {
	values []string
	short  *regexp.Regexp // nil without a short one
}

// minShortSecret is the shortest value from a Secret that is redacted.
// textutil.Redact leaves values under 8 bytes alone, as they would hit
// ordinary text; one from a Secret is redacted where it stands on its own.
// Shorter ones, and short plain values such as "true", are a known limit.
const minShortSecret = 4

func newEnvSecrets(env []corev1.EnvVar) envSecrets {
	s := envSecrets{values: envValues(env)}
	var short []string
	for _, e := range env {
		if e.ValueFrom == nil || e.ValueFrom.SecretKeyRef == nil {
			continue
		}
		for _, v := range envValues([]corev1.EnvVar{e}) {
			if len(v) >= minShortSecret && len(v) < 8 {
				short = append(short, regexp.QuoteMeta(v))
			}
		}
	}
	if len(short) > 0 {
		s.short = regexp.MustCompile(`(^|[^A-Za-z0-9])(?:` + strings.Join(short, "|") + `)($|[^A-Za-z0-9])`)
	}
	return s
}

// redact takes colours out first: one inside a value would hide it here, and
// the server removes them afterwards.
func (s envSecrets) redact(text string) string {
	text = textutil.Redact(ansiEscape.ReplaceAllString(text, ""), s.values...)
	if s.short != nil {
		for range 2 { // neighbours share the character between them
			text = s.short.ReplaceAllString(text, "${1}"+textutil.RedactedText+"${2}")
		}
	}
	return text
}

// envValues are the values of env in each form a log can hold them: as they
// are, escaped in JSON, and line by line.
func envValues(env []corev1.EnvVar) []string {
	var out []string
	for _, e := range env {
		out = append(out, valueForms(e.Value)...)
		if e.ValueFrom == nil && strings.Contains(e.Value, "$$") {
			// Kubernetes writes $$ in a plain value as one $.
			out = append(out, valueForms(strings.ReplaceAll(e.Value, "$$", "$"))...)
		}
	}
	return out
}

func valueForms(value string) []string {
	out := []string{value, strings.Join(strings.Fields(value), " ")}
	out = append(out, envReference.Split(value, -1)...)
	for _, html := range []bool{true, false} { // Go escapes <, > and &, zap and most others do not
		var b strings.Builder
		enc := json.NewEncoder(&b)
		enc.SetEscapeHTML(html)
		if enc.Encode(value) == nil {
			out = append(out, strings.Trim(b.String(), "\n")[1:b.Len()-2])
		}
	}
	for line := range strings.Lines(value) {
		// A message on one line has its spaces collapsed (because).
		out = append(out, strings.TrimSpace(line), strings.Join(strings.Fields(line), " "))
	}
	return out
}

// clusterReadError says why what could not be read. A denied read must not
// look like an empty one.
func clusterReadError(what string, err error) error {
	switch {
	case apierrors.IsForbidden(err), apierrors.IsUnauthorized(err):
		return fmt.Errorf("not allowed: the cluster denies the pilot reading %s. This does not mean that there is nothing", what)
	case apierrors.IsNotFound(err):
		return fmt.Errorf("%s: not found", what)
	}
	return fmt.Errorf("reading %s failed: %w", what, err)
}

// inNamespaces joins what read returns for ns, or for each readable
// namespace when ns is empty. A namespace that fails is named beside the
// others; when all fail, so does the read.
func (c pilotCluster) inNamespaces(ns string, read func(ns string) (string, error)) (string, error) {
	list := c.Namespaces
	if ns != "" {
		list = []string{ns}
	}
	var parts []string
	var errs []error
	for _, ns := range list {
		text, err := read(ns)
		if err != nil {
			errs = append(errs, err)
			text = err.Error()
		}
		parts = append(parts, "Namespace "+ns+":\n"+text)
	}
	if len(errs) == len(list) {
		return "", errors.Join(errs...)
	}
	return strings.Join(parts, "\n\n"), nil
}

// ownsPod reports whether pod is one of this project's: by the labels the
// operator sets and the namespace, as another namespace can hold a project of
// the same name.
func (c pilotCluster) ownsPod(pod *corev1.Pod) bool {
	return pod.Namespace == c.Project.Namespace && pod.Labels[labelProject] == c.Project.Name &&
		pod.Labels["app.kubernetes.io/managed-by"] == "ai-operator"
}

func (c pilotCluster) pods(ctx context.Context, _ *aiv1.AgentProject, a clusterArgs) (string, error) {
	return c.inNamespaces(a.Namespace, func(ns string) (string, error) {
		list, err := c.Core.CoreV1().Pods(ns).List(ctx, metav1.ListOptions{})
		if err != nil {
			return "", clusterReadError("pods in "+ns, err)
		}
		pods := slices.DeleteFunc(list.Items, func(p corev1.Pod) bool { return a.Name != "" && p.Name != a.Name })
		if len(pods) == 0 {
			return "no such pod", nil
		}
		slices.SortStableFunc(pods, func(x, y corev1.Pod) int { // newest first
			return y.CreationTimestamp.Compare(x.CreationTimestamp.Time)
		})
		var b strings.Builder
		for i := range pods {
			writePod(&b, &pods[i], c.ownsPod(&pods[i]))
		}
		return b.String(), nil
	})
}

// writePod writes the shown fields of a pod. Environment, volumes,
// annotations, commands and probes are left out on purpose.
func writePod(b *strings.Builder, pod *corev1.Pod, own bool) {
	fmt.Fprintf(b, "pod %s (%s): %s, node %s, created %s", pod.Name, ownerText(own), pod.Status.Phase,
		cmp.Or(pod.Spec.NodeName, "none"), clusterTime(pod.CreationTimestamp))
	if pod.DeletionTimestamp != nil {
		fmt.Fprintf(b, ", being deleted since %s", clusterTime(*pod.DeletionTimestamp))
	}
	b.WriteString(because(pod.Status.Reason, pod.Status.Message) + "\n")
	for _, cond := range pod.Status.Conditions {
		fmt.Fprintf(b, "  condition %s=%s%s\n", cond.Type, cond.Status, because(cond.Reason, cond.Message))
	}
	statuses := map[string]corev1.ContainerStatus{}
	for _, s := range slices.Concat(pod.Status.InitContainerStatuses, pod.Status.ContainerStatuses) {
		statuses[s.Name] = s
	}
	write := func(kind string, containers []corev1.Container) {
		for _, ct := range containers {
			fmt.Fprintf(b, "  %s %s: image %s, requests %s, limits %s\n", kind, ct.Name, ct.Image,
				resourceText(ct.Resources.Requests), resourceText(ct.Resources.Limits))
			s, ok := statuses[ct.Name]
			if !ok {
				b.WriteString("    no state yet\n")
				continue
			}
			fmt.Fprintf(b, "    %s, ready %t, restarts %d\n", containerState(s.State, own), s.Ready, s.RestartCount)
			if s.LastTerminationState.Terminated != nil {
				fmt.Fprintf(b, "    last termination: %s\n", containerState(s.LastTerminationState, own))
			}
		}
	}
	write("init container", pod.Spec.InitContainers)
	write("container", pod.Spec.Containers)
}

// containerState describes a state. The message of a termination can be the
// end of the container's log, so only this project's pods show it.
func containerState(s corev1.ContainerState, own bool) string {
	switch {
	case s.Running != nil:
		return "running since " + clusterTime(s.Running.StartedAt)
	case s.Terminated != nil:
		t := s.Terminated
		message := ""
		if own {
			message = t.Message
		}
		return fmt.Sprintf("terminated, exit code %d, signal %d, from %s to %s%s", t.ExitCode, t.Signal,
			clusterTime(t.StartedAt), clusterTime(t.FinishedAt), because(t.Reason, message))
	case s.Waiting != nil:
		return "waiting" + because(s.Waiting.Reason, s.Waiting.Message)
	}
	return "waiting"
}

func (c pilotCluster) events(ctx context.Context, _ *aiv1.AgentProject, a clusterArgs) (string, error) {
	list, err := c.Core.CoreV1().Events(a.Namespace).List(ctx, metav1.ListOptions{})
	if err != nil {
		return "", clusterReadError("events in "+a.Namespace, err)
	}
	events := slices.DeleteFunc(list.Items, func(e corev1.Event) bool {
		return a.Kind != "" && !strings.EqualFold(e.InvolvedObject.Kind, a.Kind) || a.Name != "" && e.InvolvedObject.Name != a.Name
	})
	if len(events) == 0 {
		return "no such event; the cluster keeps events for a short time only, often an hour", nil
	}
	slices.SortStableFunc(events, func(x, y corev1.Event) int { return eventTime(&y).Compare(eventTime(&x).Time) })
	var b strings.Builder
	for i := range events {
		e := &events[i]
		count := e.Count
		if e.Series != nil {
			count = e.Series.Count
		}
		fmt.Fprintf(&b, "%s %s %s/%s, %d times%s\n", clusterTime(eventTime(e)), e.Type,
			e.InvolvedObject.Kind, e.InvolvedObject.Name, max(count, 1), because(e.Reason, e.Message))
	}
	return b.String(), nil
}

// eventTime is when e was last seen; which field holds it depends on the
// API its source used.
func eventTime(e *corev1.Event) metav1.Time {
	switch {
	case e.Series != nil && !e.Series.LastObservedTime.IsZero():
		return metav1.Time{Time: e.Series.LastObservedTime.Time}
	case !e.LastTimestamp.IsZero():
		return e.LastTimestamp
	case !e.EventTime.IsZero():
		return metav1.Time{Time: e.EventTime.Time}
	}
	return e.CreationTimestamp
}

func (c pilotCluster) nodes(ctx context.Context, _ *aiv1.AgentProject, a clusterArgs) (string, error) {
	list, err := c.Core.CoreV1().Nodes().List(ctx, metav1.ListOptions{})
	if err != nil {
		return "", clusterReadError("nodes", err)
	}
	nodes := slices.DeleteFunc(list.Items, func(n corev1.Node) bool { return a.Name != "" && n.Name != a.Name })
	if len(nodes) == 0 {
		return "no such node", nil
	}
	requests, count := map[string]corev1.ResourceList{}, map[string]int{}
	var b strings.Builder
	for _, ns := range c.Namespaces {
		pods, err := c.Core.CoreV1().Pods(ns).List(ctx, metav1.ListOptions{})
		if err != nil {
			fmt.Fprintf(&b, "The requests lack a namespace. %v\n", clusterReadError("pods in "+ns, err))
			continue
		}
		for i := range pods.Items {
			p := &pods.Items[i]
			if p.Status.Phase == corev1.PodSucceeded || p.Status.Phase == corev1.PodFailed {
				continue // holds no resources any more
			}
			sum := requests[p.Spec.NodeName]
			if sum == nil {
				sum = corev1.ResourceList{}
				requests[p.Spec.NodeName] = sum
			}
			addResources(sum, podRequests(p))
			count[p.Spec.NodeName]++
		}
	}
	for i := range nodes {
		n := &nodes[i]
		fmt.Fprintf(&b, "node %s, unschedulable %t\n", n.Name, n.Spec.Unschedulable)
		for _, cond := range n.Status.Conditions {
			fmt.Fprintf(&b, "  condition %s=%s%s\n", cond.Type, cond.Status, because(cond.Reason, cond.Message))
		}
		for _, t := range n.Spec.Taints {
			fmt.Fprintf(&b, "  taint %s\n", t.ToString())
		}
		fmt.Fprintf(&b, "  allocatable %s\n  requested by %d pods in the readable namespaces (others are not counted): %s\n",
			resourceText(n.Status.Allocatable), count[n.Name], resourceText(requests[n.Name]))
	}
	return b.String(), nil
}

func (c pilotCluster) tasks(ctx context.Context, project *aiv1.AgentProject, a clusterArgs) (string, error) {
	return c.inNamespaces(a.Namespace, func(ns string) (string, error) {
		var list aiv1.AgentTaskList
		if err := c.K8s.List(ctx, &list, client.InNamespace(ns)); err != nil {
			return "", clusterReadError("AgentTasks in "+ns, err)
		}
		var b strings.Builder
		for i := range list.Items {
			t := &list.Items[i]
			if a.Name != "" && t.Name != a.Name {
				continue
			}
			own := t.Namespace == c.Project.Namespace && t.Spec.ProjectRef == c.Project.Name
			fmt.Fprintf(&b, "task %s (%s): type %s, phase %s\n", t.Name, ownerText(own), t.Spec.Type, cmp.Or(string(t.Status.Phase), "none"))
			if own && a.Name != "" {
				// The texts for the Desk would push the run's state out of
				// the answer's limit.
				shown := t.DeepCopy()
				shown.Status.Plan = planWithoutBriefs(shown.Status.Plan)
				shown.Status.Run.Brief, shown.Status.Run.Change = nil, nil
				shown.Status.DropJobs() // their names are text from outside
				text, err := resourceYAML(shown, project)
				if err != nil {
					return "", err
				}
				b.WriteString(text)
			}
		}
		return cmp.Or(b.String(), "no such task"), nil
	})
}

func (c pilotCluster) project(_ context.Context, project *aiv1.AgentProject, _ clusterArgs) (string, error) {
	shown := project.DeepCopy()
	for i, e := range shown.Spec.Agents.Env {
		shown.Spec.Agents.Env[i] = corev1.EnvVar{Name: e.Name}
	}
	return resourceYAML(shown, project)
}

// resourceYAML prints one of the operator's own resources: spec, status and
// of the metadata only names, labels and times. Annotations stay out: kubectl
// keeps a copy of the whole spec in one.
func resourceYAML(obj client.Object, project *aiv1.AgentProject) (string, error) {
	fields, err := runtime.DefaultUnstructuredConverter.ToUnstructured(obj)
	if err != nil {
		return "", fmt.Errorf("printing %s: %w", obj.GetName(), err)
	}
	shown := map[string]any{"spec": fields["spec"], "status": fields["status"]}
	if meta, ok := fields["metadata"].(map[string]any); ok {
		kept := map[string]any{}
		for _, key := range []string{"name", "namespace", "labels", "generation", "creationTimestamp", "deletionTimestamp"} {
			if v, ok := meta[key]; ok {
				kept[key] = v
			}
		}
		shown["metadata"] = kept
	}
	out, err := yaml.Marshal(redactStrings(shown, newEnvSecrets(project.Spec.Agents.Env)))
	if err != nil {
		return "", fmt.Errorf("printing %s: %w", obj.GetName(), err)
	}
	return string(out), nil
}

// redactStrings redacts the strings inside v. YAML can escape or wrap a
// string, and a secret in it would not be found afterwards.
func redactStrings(v any, secrets envSecrets) any {
	switch v := v.(type) {
	case string:
		return secrets.redact(v)
	case []any:
		for i := range v {
			v[i] = redactStrings(v[i], secrets)
		}
	case map[string]any:
		for key := range v {
			v[key] = redactStrings(v[key], secrets)
		}
	}
	return v
}

func ownerText(own bool) string {
	if own {
		return "this project's"
	}
	return "not this project's"
}

// podRequests is what the scheduler reserves for pod: its containers and
// sidecars together, or an init container that needs more, plus the overhead.
func podRequests(pod *corev1.Pod) corev1.ResourceList {
	sum, initial := corev1.ResourceList{}, corev1.ResourceList{}
	for _, ct := range pod.Spec.InitContainers {
		if ct.RestartPolicy != nil && *ct.RestartPolicy == corev1.ContainerRestartPolicyAlways {
			addResources(sum, ct.Resources.Requests)
			maxResources(initial, sum)
			continue
		}
		need := maps.Clone(sum) // the sidecars started before it
		addResources(need, ct.Resources.Requests)
		maxResources(initial, need)
	}
	for _, ct := range pod.Spec.Containers {
		addResources(sum, ct.Resources.Requests)
	}
	maxResources(sum, initial)
	if pod.Spec.Resources != nil {
		maps.Copy(sum, pod.Spec.Resources.Requests) // of the whole pod
	}
	addResources(sum, pod.Spec.Overhead)
	return sum
}

func addResources(sum, add corev1.ResourceList) {
	for name, q := range add {
		total := sum[name].DeepCopy()
		total.Add(q)
		sum[name] = total
	}
}

func maxResources(to, other corev1.ResourceList) {
	for name, q := range other {
		if have, ok := to[name]; !ok || q.Cmp(have) > 0 {
			to[name] = q
		}
	}
}

func resourceText(list corev1.ResourceList) string {
	parts := make([]string, 0, len(list))
	for _, name := range slices.Sorted(maps.Keys(list)) {
		q := list[name]
		parts = append(parts, fmt.Sprintf("%s=%s", name, q.String()))
	}
	return cmp.Or(strings.Join(parts, " "), "none")
}

// because is a reason and a message on one line, in front of them a colon.
func because(reason, message string) string {
	text := strings.Join(strings.Fields(reason+" "+message), " ")
	if text == "" {
		return ""
	}
	return ": " + text
}

func clusterTime(t metav1.Time) string {
	if t.IsZero() {
		return "unknown"
	}
	return t.UTC().Format(time.RFC3339)
}
