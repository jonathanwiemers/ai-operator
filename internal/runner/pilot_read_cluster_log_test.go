package runner

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/iotest"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/textutil"
)

func operatorPod(name string, labels map[string]string) *corev1.Pod {
	return &corev1.Pod{ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: "ai-operator-system", Labels: labels},
		Spec: corev1.PodSpec{Containers: []corev1.Container{{Name: operatorContainer}, {Name: "sidecar"}}}}
}

// logCluster serves pods and one log for all of them; the fake clientset
// answers every log with the same text. It returns the log requests.
func logCluster(t *testing.T, log string) (pilotCluster, *[]string) {
	t.Helper()
	two := clusterPod("agents", "shop-12", "shop")
	two.Spec.InitContainers = []corev1.Container{{Name: "init-workspace"}}
	foreignLabel := clusterPod("agents", "forged", "shop")
	delete(foreignLabel.Labels, "app.kubernetes.io/managed-by")
	pods := map[string]*corev1.Pod{}
	for _, p := range []*corev1.Pod{two, clusterPod("agents", "shop-13", "shop"), clusterPod("agents", "web-3", "web"), clusterPod("studio", "shop-7", "shop"), foreignLabel,
		operatorPod("ai-operator-1", map[string]string{"app.kubernetes.io/name": "ai-operator"}),
		operatorPod("ai-operator-ui-1", map[string]string{"app.kubernetes.io/name": "ai-operator-ui"}),
		operatorPod("database", nil)} {
		pods["/api/v1/namespaces/"+p.Namespace+"/pods/"+p.Name] = p
	}
	var requests []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path, isLog := strings.CutSuffix(r.URL.Path, "/log")
		if isLog {
			requests = append(requests, r.URL.String())
			fmt.Fprint(w, log)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		if pods[path] == nil {
			w.WriteHeader(http.StatusForbidden)
			fmt.Fprint(w, `{"kind":"Status","apiVersion":"v1","status":"Failure","reason":"Forbidden","code":403}`)
			return
		}
		pod := pods[path].DeepCopy()
		pod.APIVersion, pod.Kind = "v1", "Pod"
		_ = json.NewEncoder(w).Encode(pod)
	}))
	t.Cleanup(srv.Close)
	c, _ := testCluster(t)
	c.Core = kubernetes.NewForConfigOrDie(&rest.Config{Host: srv.URL})
	c.OperatorNamespace = "ai-operator-system"
	return c, &requests
}

func podLogArgs(namespace, name string, more ...any) map[string]any {
	args := map[string]any{"namespace": namespace, "name": name}
	for i := 0; i < len(more); i += 2 {
		args[more[i].(string)] = more[i+1]
	}
	return args
}

func TestPilotReadClusterPodLog(t *testing.T) {
	c, requests := logCluster(t, "one\nSHOP_KEY="+plantedEnv+"\nabout web\n")
	text, err := clusterRead(t, c, "cluster_pod_log", podLogArgs("agents", "shop-12", "container", "agent", "previous", true, "lines", 9999))
	if err != nil {
		t.Fatal(err)
	}
	wantText(t, text, "the last 3 lines of container agent", "one\nSHOP_KEY=[redacted]\nabout web")
	if len(*requests) != 1 {
		t.Fatalf("requests: %v", *requests)
	}
	wantText(t, (*requests)[0], "/pods/shop-12/log", "container=agent", "previous=true", "tailLines=2000")

	if _, err = clusterRead(t, c, "cluster_pod_log", podLogArgs("agents", "shop-12")); err == nil || !strings.Contains(err.Error(), "init-workspace, agent") {
		t.Errorf("no container named: %v", err)
	}
	if text, err = clusterRead(t, c, "cluster_pod_log", podLogArgs("agents", "shop-13")); err != nil {
		t.Errorf("the only container: %v, %s", err, text)
	}
}

func TestPilotReadClusterPodLogRefused(t *testing.T) {
	c, requests := logCluster(t, "secret line")
	for _, id := range [][2]string{{"agents", "web-3"}, {"studio", "shop-7"}, {"agents", "forged"},
		{"ai-operator-system", "ai-operator-ui-1"}, {"ai-operator-system", "database"}} {
		text, err := clusterRead(t, c, "cluster_pod_log", podLogArgs(id[0], id[1]))
		if err == nil || !strings.HasPrefix(err.Error(), "refused: ") || !strings.Contains(err.Error(), "status and events") {
			t.Errorf("%v: %q, %v", id, text, err)
		}
	}
	if _, err := clusterRead(t, c, "cluster_pod_log", podLogArgs("agents", "unknown")); err == nil || !strings.HasPrefix(err.Error(), "not allowed: ") {
		t.Errorf("a denied pod: %v", err)
	}
	if len(*requests) > 0 {
		t.Errorf("logs were requested: %v", *requests)
	}
}

func TestPilotReadClusterOperatorLog(t *testing.T) {
	c, requests := logCluster(t, `{"msg":"first","project":"group/shop"}
{"msg":"hidden","project":"group/site"}
{"msg":"hidden","AgentProject":{"name":"web","namespace":"agents"}}
{"msg":"last"}
`)
	text, err := clusterRead(t, c, "cluster_pod_log", podLogArgs("ai-operator-system", "ai-operator-1", "lines", 2))
	if err != nil {
		t.Fatal(err)
	}
	wantText(t, text, "the last 2 lines", "2 of the log's last 4 lines name another project and are left out", "first", "last")
	if strings.Contains(text, "hidden") {
		t.Errorf("a line about another project is shown:\n%s", text)
	}
	wantText(t, (*requests)[0], "container=manager", "tailLines=5000")
	if _, err = clusterRead(t, c, "cluster_pod_log", podLogArgs("ai-operator-system", "ai-operator-1", "container", "sidecar")); err == nil {
		t.Error("the log of a sidecar is shown")
	}

	// One namespace whose projects are unknown is enough to show nothing.
	*requests = nil
	c.K8s = interceptor.NewClient(c.K8s.(client.WithWatch), interceptor.Funcs{
		List: func(ctx context.Context, k client.WithWatch, list client.ObjectList, opts ...client.ListOption) error {
			if (&client.ListOptions{}).ApplyOptions(opts).Namespace == "studio" {
				return apierrors.NewForbidden(schema.GroupResource{Resource: "agentprojects"}, "", nil)
			}
			return k.List(ctx, list, opts...)
		},
	})
	text, err = clusterRead(t, c, "cluster_pod_log", podLogArgs("ai-operator-system", "ai-operator-1"))
	if err == nil || !strings.Contains(err.Error(), "not allowed") || len(*requests) > 0 {
		t.Errorf("without the other projects: %q, %v, %v", text, err, *requests)
	}
}

func TestPilotReadClusterForeignLine(t *testing.T) {
	c, _ := testCluster(t)
	c.OperatorNamespace = "ai-operator-system"
	for _, p := range [][3]string{{"agents", "my-shop", "group/my-shop"}, {"agents", "shop-app", "group/shop-app"}, {"agents", "group", "x/group"}} {
		if err := c.K8s.(client.Client).Create(t.Context(), clusterProject(p[0], p[1], p[2])); err != nil {
			t.Fatal(err)
		}
	}
	f, err := c.projectFilter(t.Context(), clusterProject("agents", "shop", "group/shop"))
	if err != nil {
		t.Fatal(err)
	}
	for line, want := range map[string]bool{
		// studio has a project named shop too, so the name needs the namespace.
		`{"msg":"x","AgentTask":{"name":"shop-12-pay","namespace":"agents"},"namespace":"agents"}`: false,
		`{"msg":"x","AgentTask":{"name":"shop-12-pay","namespace":"studio"},"namespace":"studio"}`: true,
		`{"msg":"poll of shop"}`:                                                           true,
		`{"msg":"Starting workers","worker count":1}`:                                      false,
		`{"msg":"lease","namespace":"ai-operator-system"}`:                                 false,
		`{"msg":"webinar"}`:                                                                false,
		`{"msg":"poll of web"}`:                                                            true,
		`{"msg":"poll","error":"GET /projects/group%2Fsite: 404"}`:                         true,
		`{"msg":"poll","error":"failed:\nweb: 404"}`:                                       true,
		`{"msg":"poll","error":"\u003eweb"}`:                                               true,
		`{"msg":"poll","error":"Group/Site!4"}`:                                            true,
		"\x1b[31mweb\x1b[0m failed":                                                        true,
		`2026-12-27 INFO poll {"project": "gone/project"}`:                                 true,
		`{"msg":"x","project":"gone/project"}`:                                             true,
		`{"msg":"x","project":"gone/project","project":"group/shop","namespace":"agents"}`: true,
		`{"msg":"x","project":42}`:                                                         true,
		`{"msg":"x","project":{"path":"gone/project"}}`:                                    true,
		`{"msg":"x","child":"gone"}`:                                                       true,
		`{"msg":"x","task":"gone-3-title","namespace":"agents"}`:                           true,
		`{"msg":"x","task":"shop-app-3","namespace":"agents"}`:                             true,
		`{"msg":"x","task":"my-shop-3","namespace":"agents"}`:                              true,
		`{"msg":"x","project":"group/shop","namespace":"agents"}`:                          false,
		`{"msg":"cut","error":"unfinished`:                                                 true,
		strings.Repeat(`{"a":`, 100):                                                       true,
		"panic: runtime error":                                                             false,
	} {
		if got := f.foreign(line); got != want {
			t.Errorf("foreign = %t, want %t: %s", got, want, line)
		}
	}
}

func TestPilotReadClusterLogEnd(t *testing.T) {
	line := strings.Repeat("x", 999) + "\n"
	text, n := logEnd(append(strings.SplitAfter(strings.Repeat(line, 100), "\n")[:100], "the end\n"), 2000)
	if n != 38 || len(text) > maxPodLogText || !strings.HasSuffix(text, "x\nthe end") {
		t.Errorf("%d lines, %d bytes, end %q", n, len(text), text[len(text)-20:])
	}
	if text, n = logEnd([]string{"a\n", strings.Repeat("y", 9000) + "\n", "b"}, 2); n != 2 || text != "[a line of 9000 bytes is left out]\nb" {
		t.Errorf("a long line: %d, %.100q", n, text)
	}
}

// Values of spec.agents.env that come from a Secret or ConfigMap are known
// only from what the operator put into the runner's environment.
func TestPilotReadClusterEnvFrom(t *testing.T) {
	c, requests := logCluster(t, "DB=planted-from-secret MODE=planted-from-map URL=db://planted-user:planted-from-secret/x\n")
	project := clusterProject("agents", "shop", "group/shop")
	if err := c.K8s.Get(t.Context(), c.Project, project); err != nil {
		t.Fatal(err)
	}
	project.Spec.Agents.Env = []corev1.EnvVar{
		{Name: "POD", ValueFrom: &corev1.EnvVarSource{FieldRef: &corev1.ObjectFieldSelector{FieldPath: "metadata.name"}}},
		{Name: "MODE", ValueFrom: &corev1.EnvVarSource{ConfigMapKeyRef: &corev1.ConfigMapKeySelector{LocalObjectReference: corev1.LocalObjectReference{Name: "conf"}, Key: "mode"}}},
		{Name: "DB", ValueFrom: &corev1.EnvVarSource{SecretKeyRef: &corev1.SecretKeySelector{LocalObjectReference: corev1.LocalObjectReference{Name: "db"}, Key: "password"}}},
		{Name: "URL", Value: "db://planted-user:$(DB)/x"},
	}
	if err := c.K8s.(client.Client).Update(t.Context(), project); err != nil {
		t.Fatal(err)
	}
	args := podLogArgs("agents", "shop-13")
	for _, refs := range []string{"", "secret/db/password", "secret/db/old,configmap/conf/mode"} {
		t.Setenv(aiv1.EnvRedactRefs, refs)
		if _, err := clusterRead(t, c, "cluster_pod_log", args); err == nil || !strings.HasPrefix(err.Error(), "not read: ") || len(*requests) > 0 {
			t.Errorf("with the values of %q: %v, %v", refs, err, *requests)
		}
	}
	t.Setenv(aiv1.EnvRedactRefs, "secret/db/password,configmap/conf/mode")
	t.Setenv(aiv1.EnvRedactValue(0), "planted-from-secret")
	t.Setenv(aiv1.EnvRedactValue(1), "planted-from-map")
	text, err := clusterRead(t, c, "cluster_pod_log", args)
	if err != nil {
		t.Fatal(err)
	}
	wantText(t, text, "DB=[redacted] MODE=[redacted]")
	if text, err = clusterRead(t, c, "cluster_project", nil); err != nil || strings.Contains(text, "valueFrom") {
		t.Errorf("the project: %v\n%s", err, text)
	}
}

func TestPilotReadClusterReadEnd(t *testing.T) {
	for _, tc := range []struct {
		in, want string
		limit    int
	}{
		{"one\ntwo\n", "one\ntwo\n", 8},
		{"one\ntwo\nthree\n", "three\n", 8},
		{"", "", 8},
		{"a single long line", "", 8},
		{strings.Repeat("line\n", 100_000) + "end", "line\nend", 10},
	} {
		if got, err := readEnd(strings.NewReader(tc.in), tc.limit); err != nil || string(got) != tc.want {
			t.Errorf("the end of %.20q: %.40q, %v; want %q", tc.in, got, err, tc.want)
		}
	}
	if _, err := readEnd(iotest.ErrReader(io.ErrUnexpectedEOF), 8); err == nil {
		t.Error("a broken stream has no error")
	}
}

// The operator's last lines matter most in an error loop, when they are long.
func TestPilotReadClusterLargeOperatorLog(t *testing.T) {
	line := `{"msg":"` + strings.Repeat("x", 2000) + "\"}\n"
	c, _ := logCluster(t, strings.Repeat(line, 5000)+`{"msg":"the end"}`+"\n")
	text, err := clusterRead(t, c, "cluster_pod_log", podLogArgs("ai-operator-system", "ai-operator-1", "lines", 1))
	if err != nil {
		t.Fatal(err)
	}
	wantText(t, text, "the last 1 lines", "the end")
}

func TestPilotReadClusterEnvEscaped(t *testing.T) {
	const value = "pa\"ss&word\nsecond <line>"
	values := envValues([]corev1.EnvVar{{Name: "X", Value: value}})
	for _, log := range []string{value, `pa\"ss&word\nsecond <line>`, `pa\"ss\u0026word\nsecond \u003cline\u003e`} {
		if got := textutil.Redact(log, values...); got != textutil.RedactedText {
			t.Errorf("%q is redacted to %q", log, got)
		}
	}
}

func TestPilotReadClusterEnvRedaction(t *testing.T) {
	secret := func(value string) corev1.EnvVar {
		return corev1.EnvVar{Name: "X", Value: value, ValueFrom: &corev1.EnvVarSource{SecretKeyRef: &corev1.SecretKeySelector{Key: "x"}}}
	}
	for name, tc := range map[string]struct {
		env       corev1.EnvVar
		log, want string
	}{
		"colour inside":       {corev1.EnvVar{Value: "abcdefgh123"}, "x abcd\x1b[31mefgh\x1b[0m123", "x [redacted]"},
		"spaces collapsed":    {corev1.EnvVar{Value: "abc  def\tgh123"}, because("Failed", "x abc  def\tgh123"), ": Failed x [redacted]"},
		"lines collapsed":     {corev1.EnvVar{Value: "abcd\nefgh"}, because("", "x abcd\nefgh"), ": x [redacted]"},
		"short secret":        {secret("s3cr3t!"), "PW=s3cr3t! s3cr3t! xs3cr3t!", "PW=[redacted] [redacted] xs3cr3t!"},
		"short neighbours":    {secret("1234"), "1234 1234 1234 12345", "[redacted] [redacted] [redacted] 12345"},
		"short plain":         {corev1.EnvVar{Value: "true"}, "ready true", "ready true"},
		"tiny secret":         {secret("abc"), "abc", "abc"},
		"escaped dollar":      {corev1.EnvVar{Value: "pa$$word-123"}, "x pa$word-123 pa$$word-123", "x [redacted] [redacted]"},
		"dollars of a secret": {secret("pa$$word-123"), "pa$$word-123 pa$word-123", "[redacted] pa$word-123"},
	} {
		if got := newEnvSecrets([]corev1.EnvVar{tc.env}).redact(tc.log); got != tc.want {
			t.Errorf("%s: %q, want %q", name, got, tc.want)
		}
	}
}
