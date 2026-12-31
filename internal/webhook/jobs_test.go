package webhook

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus/testutil"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
)

// sink is a JobSink that keeps what it gets.
type sink struct{ got []string }

func (s *sink) RecordJob(namespace, project string, ev JobEvent) JobResult {
	s.got = append(s.got, fmt.Sprintf("%s %s %d/%d %s", namespace, project, ev.PipelineID, ev.ID, ev.State))
	return JobRecorded
}

func (e *env) deliverAs(event, body, token string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, Path, strings.NewReader(body))
	req.Header.Set("X-Gitlab-Event", event)
	req.Header.Set("X-Gitlab-Token", token)
	rec := httptest.NewRecorder()
	e.receiver.ServeHTTP(rec, req)
	return rec
}

func jobPayload(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile("testdata/job-event.json")
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func jobsOff(p *aiv1.AgentProject) *aiv1.AgentProject {
	p.Spec.Webhook.JobEvents = new(false)
	return p
}

// No job event wakes anything or touches Deliveries, whatever it holds.
func TestJobEventsWakeNothing(t *testing.T) {
	good := jobPayload(t)
	const want = "team group/app 2366/1977 Running"
	for _, c := range []struct {
		name, event, body, token string
		off                      bool
		code                     int
		result                   JobResult
		sunk                     string
	}{
		{name: "valid", event: "Job Hook", body: good, token: goodToken, code: 202, result: JobRecorded, sunk: want},
		{name: "by its body only", event: "Note Hook", body: good, token: goodToken, code: 202, result: JobRecorded, sunk: want},
		{name: "by its header only", event: "Job Hook", body: payload("group/app"), token: goodToken, code: 202, result: JobBroken},
		{name: "no pipeline", event: "Job Hook", body: strings.Replace(good, `"pipeline_id": 2366`, `"pipeline_id": 0`, 1), token: goodToken, code: 202, result: JobBroken},
		{name: "no job", event: "Job Hook", body: strings.Replace(good, `"build_id": 1977`, `"build_id": null`, 1), token: goodToken, code: 202, result: JobBroken},
		{name: "unknown status", event: "Job Hook", body: strings.Replace(good, `"build_status": "running"`, `"build_status": "dancing"`, 1), token: goodToken, code: 202, result: JobBroken},
		{name: "unreadable field", event: "Job Hook", body: strings.Replace(good, `"build_id": 1977`, `"build_id": "x"`, 1), token: goodToken, code: 202, result: JobBroken},
		{name: "unreadable time", event: "Job Hook", body: strings.Replace(good, `"2026-12-31T10:00:09.480Z"`, `"soon"`, 1), token: goodToken, code: 202, result: JobBroken},
		{name: "a year the status cannot hold", event: "Job Hook", body: strings.Replace(good, `"2026-12-31T10:00:09.480Z"`, `"9999-12-31T23:00:00-05:00"`, 1), token: goodToken, code: 202, result: JobBroken},
		{name: "a year no job has", event: "Job Hook", body: strings.Replace(good, `"2026-12-31T10:00:09.480Z"`, `"1999-12-31T23:00:00Z"`, 1), token: goodToken, code: 202, result: JobBroken},
		{name: "off", event: "Job Hook", body: good, token: goodToken, off: true, code: 202, result: JobOff},
		{name: "wrong secret", event: "Job Hook", body: good, token: otherTok, code: 401},
		{name: "another project", event: "Job Hook", body: strings.Replace(good, "group/app\",\n    \"default", "group/else\",\n    \"default", 1), token: goodToken, code: 401},
		{name: "no project", event: "Job Hook", body: `{"object_kind":"build"}`, token: goodToken, code: 400},
		{name: "over the limit", event: "Job Hook", body: good + strings.Repeat(" ", MaxBody), token: goodToken, code: 413},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := project("team", "app", "group/app", "app-hook")
			if c.off {
				jobsOff(p)
			}
			e := newEnv(t, p, secret("team", "app-hook", goodToken))
			s, sets := &sink{}, []types.NamespacedName{}
			e.receiver.Jobs = s
			e.withSets(&sets)
			e.deliveries.ExpectHeartbeat(app)
			taken := deliveries.WithLabelValues("job", "job")
			takenBefore, resultBefore := testutil.ToFloat64(taken), testutil.ToFloat64(jobEvents.WithLabelValues(string(c.result)))

			e.expect(t, e.deliverAs(c.event, c.body, c.token), c.code)
			if len(sets) != 0 {
				t.Errorf("sets woken %v", sets)
			}
			if got := strings.Join(s.got, ","); got != c.sunk {
				t.Errorf("recorded %q, want %q", got, c.sunk)
			}
			if _, ok := e.deliveries.Last(app); ok {
				t.Error("a job event counts as a delivery")
			}
			wantTaken := 0.0
			if c.code == 202 {
				wantTaken = 1
				if got := testutil.ToFloat64(jobEvents.WithLabelValues(string(c.result))) - resultBefore; got != 1 {
					t.Errorf("%s counted %v", c.result, got)
				}
			}
			if got := testutil.ToFloat64(taken) - takenBefore; got != wantTaken {
				t.Errorf("job deliveries counted %v, want %v", got, wantTaken)
			}
			if logs := strings.Join(e.logs, "\n"); strings.Contains(logs, "test:unit") || strings.Contains(logs, "shared-runner") {
				t.Errorf("the payload is in the log: %s", logs)
			}
			// The expected test delivery is still recognised.
			e.expect(t, e.deliver(http.MethodPost, payload("group/app"), goodToken), http.StatusAccepted)
			if _, ok := e.deliveries.LastEvent(app); ok {
				t.Error("the test delivery counted as an event")
			}
		})
	}
}

func TestJobEventNamespaces(t *testing.T) {
	setOff := projectSet(t, "third", "off", "set-hook", "group/app")
	setOff.Spec.Template = &runtime.RawExtension{Raw: []byte(strings.Replace(string(setOff.Spec.Template.Raw), `"enabled":true`, `"enabled":true,"jobEvents":false`, 1))}
	e := newEnv(t,
		project("team", "app", "Group/App", "app-hook"), secret("team", "app-hook", goodToken),
		jobsOff(project("team", "twin", "group/app", "app-hook")),
		project("elsewhere", "app", "group/app", "app-hook"), secret("elsewhere", "app-hook", otherTok),
		projectSet(t, "second", "jo", "set-hook", "group/app"), secret("second", "set-hook", goodToken),
		setOff, secret("third", "set-hook", goodToken),
	)
	s, sets := &sink{}, []types.NamespacedName{}
	e.receiver.Jobs = s
	e.withSets(&sets)
	e.expect(t, e.deliverAs("Job Hook", jobPayload(t), goodToken), http.StatusAccepted)
	got := map[string]bool{}
	for _, g := range s.got {
		got[g] = true
	}
	want := map[string]bool{"team group/app 2366/1977 Running": true, "second group/app 2366/1977 Running": true}
	if len(sets) != 0 || len(s.got) != 2 || !reflect.DeepEqual(got, want) {
		t.Fatalf("recorded %v, sets woken %v", s.got, sets)
	}
}

func TestDecodeJob(t *testing.T) {
	at := func(sec, ms int) time.Time { return time.Date(2026, 12, 31, 10, 0, sec, ms*1e6, time.UTC) }
	got, err := decodeJob([]byte(jobPayload(t)))
	want := JobEvent{PipelineID: 2366, ID: 1977, SHA: "2293ada6b400935a1378653304eaf6221e0fdb8f", Name: "test:unit", Stage: "test",
		Runner: "shared-runner-1.example", State: aiv1.CIJobRunning, CreatedAt: at(0, 120), StartedAt: at(9, 480), ChangedAt: at(9, 500)}
	if err != nil || got != want {
		t.Fatalf("got %+v, %v\nwant %+v", got, err, want)
	}

	// An older GitLab: another form of the times, no change time, no runner.
	long := strings.Repeat("é", 200)
	got, err = decodeJob([]byte(`{"pipeline_id":1,"build_id":2,"build_name":"` + long + `","build_stage":"` + long + `","build_status":"created",
		"build_created_at":"2026-12-31 10:00:00 UTC","build_started_at":null,"runner":null}`))
	if err != nil || !got.Created || !got.CreatedAt.Equal(at(0, 0)) || !got.StartedAt.IsZero() || got.Runner != "" {
		t.Fatalf("got %+v, %v", got, err)
	}
	if got.Name != strings.Repeat("é", 127)+"…" || got.Stage != strings.Repeat("é", 30)+"…" {
		t.Fatalf("cut to %q, %q", got.Name, got.Stage)
	}
}
