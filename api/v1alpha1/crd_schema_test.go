package v1alpha1

import (
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"k8s.io/apiextensions-apiserver/pkg/apis/apiextensions"
	apiextensionsv1 "k8s.io/apiextensions-apiserver/pkg/apis/apiextensions/v1"
	structuralschema "k8s.io/apiextensions-apiserver/pkg/apiserver/schema"
	"k8s.io/apiextensions-apiserver/pkg/apiserver/schema/pruning"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	openapispec "k8s.io/kube-openapi/pkg/validation/spec"
	"k8s.io/kube-openapi/pkg/validation/strfmt"
	"k8s.io/kube-openapi/pkg/validation/validate"
	"sigs.k8s.io/yaml"
)

// crdSchema checks objects against a generated CRD the way the API server
// does: unknown fields, defaults, then the OpenAPI validation.
type crdSchema struct {
	structural *structuralschema.Structural
	openapi    *openapispec.Schema
}

func loadCRD(t *testing.T, name string) crdSchema {
	t.Helper()
	return loadCRDFile(t, "../../config/crd/bases/ai.wiemers.me_"+name+".yaml")
}

// loadCRDFile is loadCRD of the CRD at path, e.g. the chart's copy.
func loadCRDFile(t *testing.T, path string) crdSchema {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var crd apiextensionsv1.CustomResourceDefinition
	if err := yaml.Unmarshal(data, &crd); err != nil {
		t.Fatal(err)
	}
	var props apiextensions.JSONSchemaProps
	if err := apiextensionsv1.Convert_v1_JSONSchemaProps_To_apiextensions_JSONSchemaProps(crd.Spec.Versions[0].Schema.OpenAPIV3Schema, &props, nil); err != nil {
		t.Fatal(err)
	}
	s, err := structuralschema.NewStructural(&props)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(crd.Spec.Versions[0].Schema.OpenAPIV3Schema)
	if err != nil {
		t.Fatal(err)
	}
	var o openapispec.Schema
	if err := json.Unmarshal(raw, &o); err != nil {
		t.Fatal(err)
	}
	return crdSchema{structural: s, openapi: &o}
}

// applyDefaults sets the schema defaults of missing fields, like the API
// server (without the cel-based checks of its defaulting package).
func applyDefaults(x any, s *structuralschema.Structural) {
	switch x := x.(type) {
	case map[string]any:
		for k, p := range s.Properties {
			if _, ok := x[k]; !ok && p.Default.Object != nil {
				x[k] = runtime.DeepCopyJSONValue(p.Default.Object)
			}
			if v, ok := x[k]; ok {
				applyDefaults(v, &p)
			}
		}
	case []any:
		if s.Items != nil {
			for _, v := range x {
				applyDefaults(v, s.Items)
			}
		}
	}
}

// admit returns the object as stored, or the errors that reject it.
func (c crdSchema) admit(obj map[string]any) (map[string]any, []string) {
	unknown := pruning.PruneWithOptions(obj, c.structural, true, structuralschema.UnknownFieldPathOptions{TrackUnknownFieldPaths: true})
	if len(unknown) > 0 {
		return nil, unknown
	}
	applyDefaults(obj, c.structural)
	if err := validate.AgainstSchema(c.openapi, obj, strfmt.Default); err != nil {
		return obj, []string{err.Error()}
	}
	return obj, nil
}

func readSample(t *testing.T, name string, edit func(string) string) map[string]any {
	t.Helper()
	data, err := os.ReadFile("../../config/samples/" + name)
	if err != nil {
		t.Fatal(err)
	}
	obj := map[string]any{}
	if err := yaml.Unmarshal([]byte(edit(string(data))), &obj); err != nil {
		t.Fatal(err)
	}
	return obj
}

func spec(obj map[string]any) map[string]any { return obj["spec"].(map[string]any) }

func TestResearchSampleAdmitted(t *testing.T) {
	crd := loadCRD(t, "agentresearches")
	obj, errs := crd.admit(readSample(t, "agentresearch.yaml", func(s string) string { return s }))
	if len(errs) > 0 {
		t.Fatalf("sample rejected: %v", errs)
	}
	if s := spec(obj); s["view"] != "newsflash" || s["depth"] != "quick" || s["schedule"] != "0 7 * * *" {
		t.Errorf("sample spec %v", s)
	}

	// Without the optional fields the defaults apply.
	obj, errs = crd.admit(map[string]any{"spec": map[string]any{"projectRef": "shop", "prompt": "What changed in Go 1.26?"}})
	if len(errs) > 0 {
		t.Fatalf("minimal research rejected: %v", errs)
	}
	if s := spec(obj); s["view"] != "report" || s["depth"] != "quick" || s["retention"] != "720h" || s["agent"] != nil {
		t.Errorf("defaults %v", s)
	}
}

func TestResearchSchemaRejects(t *testing.T) {
	crd := loadCRD(t, "agentresearches")
	for name, tc := range map[string]struct {
		key   string
		value any
		want  string
	}{
		"view":          {"view", "digest", "spec.view"},
		"depth":         {"depth", "medium", "spec.depth"},
		"empty prompt":  {"prompt", "", "spec.prompt"},
		"long prompt":   {"prompt", strings.Repeat("x", 16385), "spec.prompt"},
		"no project":    {"projectRef", "", "spec.projectRef"},
		"too many":      {"topics", repeat("t", 21), "spec.topics"},
		"long topic":    {"topics", []any{strings.Repeat("t", 101)}, "spec.topics[0]"},
		"engine":        {"agent", map[string]any{"engine": "gpt", "model": "x"}, "spec.agent.engine"},
		"no model":      {"agent", map[string]any{"engine": "claude"}, "spec.agent.model"},
		"effort":        {"agent", map[string]any{"engine": "claude", "model": "opus", "effort": "lots"}, "spec.agent.effort"},
		"unknown field": {"agents", "auto", "spec.agents"},
	} {
		s := map[string]any{"projectRef": "shop", "prompt": "news", tc.key: tc.value}
		if _, errs := crd.admit(map[string]any{"spec": s}); !strings.Contains(strings.Join(errs, "\n"), tc.want) {
			t.Errorf("%s: errors %v, want one on %s", name, errs, tc.want)
		}
	}
	if _, errs := crd.admit(map[string]any{"metadata": map[string]any{"name": "x"}}); !strings.Contains(strings.Join(errs, "\n"), "spec in body is required") {
		t.Errorf("research without spec: errors %v", errs)
	}
}

// repeat returns a list of n times v.
func repeat(v any, n int) []any {
	out := make([]any, n)
	for i := range out {
		out[i] = v
	}
	return out
}

// uncommentResearch enables the commented spec.research example of the
// AgentProject sample.
func uncommentResearch(s string) string {
	before, after, ok := strings.Cut(s, "  # research:")
	if !ok {
		return s
	}
	lines := strings.Split("  # research:"+after, "\n")
	for i, l := range lines {
		lines[i] = strings.Replace(l, "# ", "", 1)
	}
	return before + strings.Join(lines, "\n")
}

func TestProjectSampleResearch(t *testing.T) {
	crd := loadCRD(t, "agentprojects")
	if _, errs := crd.admit(readSample(t, "agentproject.yaml", func(s string) string { return s })); len(errs) > 0 {
		t.Fatalf("sample rejected: %v", errs)
	}
	obj, errs := crd.admit(readSample(t, "agentproject.yaml", uncommentResearch))
	if len(errs) > 0 {
		t.Fatalf("sample with research rejected: %v", errs)
	}
	research, _ := spec(obj)["research"].(map[string]any)
	writer, _ := research["writerSecret"].(map[string]any)
	if writer["name"] != "agents.research-writer.ai-operator-postgres.credentials.postgresql.acid.zalan.do" ||
		writer["usernameKey"] != "username" || writer["passwordKey"] != "password" {
		t.Errorf("writerSecret %v", writer)
	}
	if quick, _ := research["candidates"].(map[string]any)["quick"].([]any); len(quick) != 2 {
		t.Errorf("candidates %v", research["candidates"])
	}

	for name, tc := range map[string]struct {
		research map[string]any
		want     string
	}{
		"writer without name": {map[string]any{"writerSecret": map[string]any{"usernameKey": "user"}}, "spec.research.writerSecret.name"},
		"candidate engine":    {map[string]any{"candidates": map[string]any{"deep": []any{map[string]any{"engine": "gpt", "model": "x"}}}}, "spec.research.candidates.deep[0].engine"},
		"too many candidates": {map[string]any{"candidates": map[string]any{"quick": repeat(map[string]any{"engine": "claude", "model": "sonnet"}, 6)}}, "spec.research.candidates.quick"},
	} {
		obj := readSample(t, "agentproject.yaml", func(s string) string { return s })
		spec(obj)["research"] = tc.research
		if _, errs := crd.admit(obj); !strings.Contains(strings.Join(errs, "\n"), tc.want) {
			t.Errorf("%s: errors %v, want one on %s", name, errs, tc.want)
		}
	}
}

// The operator copies every chat kind onto the task (spec.source.chatMessages);
// a kind the schema rejects keeps the message queued for good.
func TestChatMessageKinds(t *testing.T) {
	crd := loadCRD(t, "agenttasks")
	chatErrs := func(kind string) string {
		msg := map[string]any{"id": int64(1), "kind": kind, "text": "hi", "author": "u", "at": "2026-11-03T12:00:00Z"}
		obj := map[string]any{"spec": map[string]any{"source": map[string]any{"chatMessages": []any{msg}}}}
		_, errs := crd.admit(obj)
		var out []string
		for _, e := range errs {
			for line := range strings.SplitSeq(e, "\n") {
				if strings.Contains(line, "chatMessages") {
					out = append(out, line)
				}
			}
		}
		return strings.Join(out, "\n")
	}
	for _, kind := range []string{"message", "interrupt", "command"} {
		if errs := chatErrs(kind); errs != "" {
			t.Errorf("kind %s rejected: %s", kind, errs)
		}
	}
	if errs := chatErrs("shout"); !strings.Contains(errs, "chatMessages[0].kind") {
		t.Errorf("kind shout: errors %q, want one on chatMessages[0].kind", errs)
	}
}

// The operator writes prompts into the task's status; the schema takes every
// field of a valid one and rejects kinds, states and sources it does not know.
func TestPromptSchema(t *testing.T) {
	crd := loadCRD(t, "agenttasks")
	prompt := func(edit func(p map[string]any)) map[string]any {
		p := map[string]any{
			"id": "Q3", "question": "Main is red. What now?", "context": "`rust:test` failed",
			"source":        map[string]any{"kind": "mainHealth", "issueIID": int64(340), "mrIID": int64(12), "task": "t", "key": "main:abc"},
			"options":       []any{map[string]any{"id": "A", "label": "Fix it", "detail": "d", "recommended": true, "actions": []any{map[string]any{"tool": "fixFlaky", "issueIID": int64(340)}}}, map[string]any{"id": "B", "label": "Do nothing", "fromAnswer": false}},
			"allowFreeText": true, "state": "answered", "mirroredState": "open",
			"answer":   map[string]any{"optionID": "A", "text": "go", "by": "jo", "at": "2026-11-04T12:00:00Z", "via": "desk", "outcome": "done"},
			"postedAt": "2026-11-04T11:00:00Z", "closedAt": "2026-11-04T12:00:00Z", "postedNoteID": int64(4160687951), "postedNoteURL": "https://gitlab.com/x",
		}
		edit(p)
		return map[string]any{"status": map[string]any{"lastPrompt": int64(3), "prompts": []any{p}}}
	}
	if _, errs := crd.admit(prompt(func(map[string]any) {})); len(errs) > 0 {
		t.Errorf("valid prompt rejected: %v", errs)
	}
	// The operator took the recommended option: no owner, and since when.
	obj, errs := crd.admit(prompt(func(p map[string]any) {
		p["answerAt"], p["closedBy"], p["answeredInWords"], p["answerLapsed"] = "2026-11-04T12:00:00Z", "operator", true, true
		p["answer"] = map[string]any{"optionID": "A", "by": "", "at": "2026-11-04T12:00:00Z", "via": AnsweredViaTimeout, "after": "2h"}
	}))
	if len(errs) > 0 {
		t.Errorf("an answer via timeout is rejected: %v", errs)
	} else if p := obj["status"].(map[string]any)["prompts"].([]any)[0].(map[string]any); p["answerAt"] == nil || p["answeredInWords"] != true || p["answerLapsed"] != true || p["answer"].(map[string]any)["after"] != "2h" {
		t.Errorf("answerAt and after are kept: %v", p)
	}
	for via, ok := range map[string]bool{AnsweredViaTimeout: true, "slack": false} {
		_, errs := crd.admit(map[string]any{"spec": map[string]any{"source": map[string]any{"promptAnswers": []any{
			map[string]any{"prompt": "Q1", "request": int64(2), "optionID": "A", "via": via, "after": "2h"}}}}})
		if refused := strings.Contains(strings.Join(errs, "\n"), "promptAnswers[0].via"); refused == ok {
			t.Errorf("delivery via %s: %v", via, errs)
		}
	}
	for name, tc := range map[string]struct {
		edit func(p map[string]any)
		want string
	}{
		"kind":          {func(p map[string]any) { p["source"].(map[string]any)["kind"] = "chat" }, "status.prompts[0].source.kind"},
		"state":         {func(p map[string]any) { p["state"] = "done" }, "status.prompts[0].state"},
		"mirroredState": {func(p map[string]any) { p["mirroredState"] = "done" }, "status.prompts[0].mirroredState"},
		"via":           {func(p map[string]any) { p["answer"].(map[string]any)["via"] = "slack" }, "status.prompts[0].answer.via"},
	} {
		if _, errs := crd.admit(prompt(tc.edit)); !strings.Contains(strings.Join(errs, "\n"), tc.want) {
			t.Errorf("%s: errors %v, want one on %s", name, errs, tc.want)
		}
	}
	many := map[string]any{"status": map[string]any{"prompts": repeat(map[string]any{"id": "Q1"}, MaxPrompts+1)}}
	if _, errs := crd.admit(many); !strings.Contains(strings.Join(errs, "\n"), "status.prompts") {
		t.Errorf("%d prompts: errors %v", MaxPrompts+1, errs)
	}
}

// The operator hands free text to the pilot in spec.source.promptRefines and
// the runner answers in status.pilot.refined: the schema keeps every field
// (the runner matches an answer to its refine by prompt, message and
// request) and bounds both lists.
func TestPromptRefineSchema(t *testing.T) {
	crd := loadCRD(t, "agenttasks")
	option := map[string]any{"id": "C", "label": "From your answer: retry #1", "detail": "d", "fromAnswer": true,
		"actions": []any{map[string]any{"tool": "retry", "issueIID": int64(1)}}}
	refine := map[string]any{"prompt": "Q3", "question": "q", "context": "c", "options": []any{option}, "text": "retry it",
		"by": "alice", "request": int64(4), "messageID": int64(77)}
	refined := map[string]any{"prompt": "Q3", "messageID": int64(77), "request": int64(4), "option": option, "followUp": "f", "error": "e"}
	obj := map[string]any{
		"spec":   map[string]any{"projectRef": "shop", "type": "Coordinate", "source": map[string]any{"promptRefines": []any{refine}}},
		"status": map[string]any{"pilot": map[string]any{"refined": []any{refined}}},
	}
	if _, errs := crd.admit(obj); len(errs) > 0 {
		t.Errorf("valid refine and refinement rejected: %v", errs)
	}
	many := map[string]any{
		"spec":   map[string]any{"source": map[string]any{"promptRefines": repeat(map[string]any{"prompt": "Q1", "text": "t", "request": int64(1)}, MaxRefines+1)}},
		"status": map[string]any{"pilot": map[string]any{"refined": repeat(map[string]any{"prompt": "Q1"}, MaxRefines+1)}},
	}
	_, errs := crd.admit(many)
	for _, want := range []string{"spec.source.promptRefines", "status.pilot.refined"} {
		if !strings.Contains(strings.Join(errs, "\n"), want) {
			t.Errorf("%d entries: errors %v, want one on %s", MaxRefines+1, errs, want)
		}
	}
}

// A pilot assessment proposes options only, with no actions of its own. The
// runner records it with nil Actions; the schema must store it, or the whole
// status patch fails and the owners never get the prompt.
func TestPilotProposalWithOptionsOnlyAdmitted(t *testing.T) {
	crd := loadCRD(t, "agenttasks")
	task := AgentTask{Status: AgentTaskStatus{Pilot: &PilotStatus{Proposed: []PilotProposal{{
		Kind: PromptAssessment, Summary: "Autopilot paused", Source: "pause:stuck", State: "s1",
		Question: "Autopilot paused. What now?",
		Options: []PromptOption{
			{ID: "A", Label: "Resume", Recommended: true, Actions: []PilotAction{{Tool: "resume"}}},
			{ID: "B", Label: "Do nothing"},
		},
	}}}}}
	data, err := json.Marshal(task)
	if err != nil {
		t.Fatal(err)
	}
	var obj map[string]any
	if err := json.Unmarshal(data, &obj); err != nil {
		t.Fatal(err)
	}
	if _, errs := crd.admit(map[string]any{"status": obj["status"]}); len(errs) > 0 {
		t.Fatalf("options-only proposal rejected: %v", errs)
	}
}

// The API server keeps the pilot's summaries, one per issue, and the steps of
// an option, both within their limits.
func TestPilotSummariesAndStepsSchema(t *testing.T) {
	crd := loadCRD(t, "agenttasks")
	at := metav1.NewTime(time.Date(2026, 12, 27, 10, 0, 0, 0, time.UTC))
	summary := func(iid int64) PilotSummary {
		return PilotSummary{IssueIID: iid, EventKey: "hold/14/ciRed", At: at, Summary: ProblemSummary{What: strings.Repeat("ü", MaxProblemWhat), By: SummaryByPilot, At: at}}
	}
	admit := func(steps string, summaries ...PilotSummary) (PilotStatus, string) {
		data, err := json.Marshal(PilotStatus{Summaries: summaries, Proposed: []PilotProposal{{Options: []PromptOption{{ID: "A", Label: "By hand", Steps: steps}}}}})
		if err != nil {
			t.Fatal(err)
		}
		var pilot any
		if err := json.Unmarshal(data, &pilot); err != nil {
			t.Fatal(err)
		}
		obj, errs := crd.admit(map[string]any{"status": map[string]any{"pilot": pilot}})
		var got PilotStatus
		if data, err = json.Marshal(obj["status"].(map[string]any)["pilot"]); err == nil {
			err = json.Unmarshal(data, &got)
		}
		if err != nil {
			t.Fatal(err)
		}
		return got, strings.Join(errs, "\n")
	}
	var many []PilotSummary
	for i := range int64(MaxPilotSummaries + 1) {
		many = append(many, summary(i))
	}
	steps := strings.Repeat("ü", MaxPromptOptionSteps)
	got, errs := admit(steps, many[:MaxPilotSummaries]...)
	if errs != "" || len(got.Summaries) != MaxPilotSummaries || got.Summaries[1].IssueIID != 1 || got.Summaries[1].EventKey != "hold/14/ciRed" ||
		got.Summaries[1].Summary.By != SummaryByPilot || got.Proposed[0].Options[0].Steps != steps {
		t.Fatalf("at the limits: errors %q, %+v", errs, got)
	}
	if _, errs := admit("", many...); !strings.Contains(errs, "summaries") {
		t.Errorf("too many summaries: errors %q", errs)
	}
	if _, errs := admit(steps + "ü"); !strings.Contains(errs, "steps") {
		t.Errorf("long steps: errors %q", errs)
	}
	long := summary(1)
	long.Summary.What += "ü"
	if _, errs := admit("", long); !strings.Contains(errs, "what") {
		t.Errorf("a long what: errors %q", errs)
	}
}

// The operator records the main commit a BaseFailing MR was rebased onto in
// the queue item (healedOn); the schema must keep it.
func TestAutopilotItemHealedOnAdmitted(t *testing.T) {
	crd := loadCRD(t, "agenttasks")
	item := map[string]any{"iid": int64(1), "state": "Active", "rebasedFrom": "sha-api", "rebases": int64(1), "healedOn": "main-y"}
	obj, errs := crd.admit(map[string]any{"status": map[string]any{"autopilot": map[string]any{"phase": "Running", "items": []any{item}}}})
	if len(errs) > 0 {
		t.Fatalf("item with healedOn rejected: %v", errs)
	}
	items := obj["status"].(map[string]any)["autopilot"].(map[string]any)["items"].([]any)
	if got := items[0].(map[string]any)["healedOn"]; got != "main-y" {
		t.Fatalf("healedOn not stored: %v", items[0])
	}
}

// A companion without cluster path limits has no paths (the whole tree);
// the schema must admit it (issue #1060 was rejected for it).
func TestCompanionWithoutPathsAdmitted(t *testing.T) {
	crd := loadCRD(t, "agenttasks")
	companion := map[string]any{"project": "jo.wiemers/infra/cluster", "branch": "agent/1060"}
	if _, errs := crd.admit(map[string]any{"spec": map[string]any{"projectRef": "ai-operator", "type": "Implement", "companions": []any{companion}}}); len(errs) > 0 {
		t.Fatalf("companion without paths rejected: %v", errs)
	}
}

// An owner's startAnyway is recorded on the waiting queue item; the schema
// must keep it.
func TestAutopilotItemStartAnywayAdmitted(t *testing.T) {
	crd := loadCRD(t, "agenttasks")
	item := map[string]any{"iid": int64(88), "state": "Pending", "startAnyway": true}
	obj, errs := crd.admit(map[string]any{"status": map[string]any{"autopilot": map[string]any{"phase": "Paused", "items": []any{item}}}})
	if len(errs) > 0 {
		t.Fatalf("item with startAnyway rejected: %v", errs)
	}
	items := obj["status"].(map[string]any)["autopilot"].(map[string]any)["items"].([]any)
	if got := items[0].(map[string]any)["startAnyway"]; got != true {
		t.Fatalf("startAnyway not stored: %v", items[0])
	}
}

// Rejected status writes are kept in status.writeFailures (writefail); the
// schema must keep them and bound them.
func TestWriteFailuresAdmitted(t *testing.T) {
	crd := loadCRD(t, "agenttasks")
	entry := func(i int) any {
		return map[string]any{"source": "runner/recordProposal", "error": strings.Repeat("e", MaxWriteFailureError), "key": strings.Repeat("k", 16),
			"at": "2026-11-05T10:12:00Z", "count": int64(i + 1)}
	}
	list := func(n int) []any {
		var out []any
		for i := range n {
			out = append(out, entry(i))
		}
		return out
	}
	obj, errs := crd.admit(map[string]any{"status": map[string]any{"writeFailures": list(MaxWriteFailures)}})
	if len(errs) > 0 {
		t.Fatalf("write failures rejected: %v", errs)
	}
	if got := obj["status"].(map[string]any)["writeFailures"].([]any); len(got) != MaxWriteFailures || got[0].(map[string]any)["key"] == nil {
		t.Fatalf("write failures not stored: %v", got)
	}
	if _, errs := crd.admit(map[string]any{"status": map[string]any{"writeFailures": list(MaxWriteFailures + 1)}}); len(errs) == 0 {
		t.Fatal("more than MaxWriteFailures admitted")
	}
	long := entry(0).(map[string]any)
	long["error"] = strings.Repeat("e", MaxWriteFailureError+1)
	if _, errs := crd.admit(map[string]any{"status": map[string]any{"writeFailures": []any{long}}}); len(errs) == 0 {
		t.Fatal("an error over MaxWriteFailureError admitted")
	}
}

// lifecycle.stallAfter and stallCheckInterval are optional and default to
// 30m and 5m; the Go fallback covers objects stored before the fields existed.
func TestLifecycleStallAdmitted(t *testing.T) {
	crd := loadCRD(t, "agentprojects")
	lifecycle := func(obj map[string]any) map[string]any { return spec(obj)["lifecycle"].(map[string]any) }
	base := readSample(t, "agentproject.yaml", func(s string) string { return s })
	spec(base)["lifecycle"] = map[string]any{}
	obj, errs := crd.admit(base)
	if len(errs) > 0 || lifecycle(obj)["stallAfter"] != "30m" || lifecycle(obj)["stallCheckInterval"] != "5m" {
		t.Fatalf("the defaults apply: %v %v", errs, lifecycle(obj))
	}
	base = readSample(t, "agentproject.yaml", func(s string) string { return s })
	spec(base)["lifecycle"] = map[string]any{"stallAfter": "1h", "stallCheckInterval": "2m"}
	if obj, errs = crd.admit(base); len(errs) > 0 || lifecycle(obj)["stallAfter"] != "1h" || lifecycle(obj)["stallCheckInterval"] != "2m" {
		t.Fatalf("custom values are kept: %v %v", errs, lifecycle(obj))
	}
	got := (LifecycleSpec{}).WithDefaults()
	if got.StallAfter.Duration != 30*time.Minute || got.StallCheckInterval.Duration != 5*time.Minute {
		t.Errorf("Go fallback StallAfter=%v StallCheckInterval=%v", got.StallAfter, got.StallCheckInterval)
	}
}

// pilot.stuckAfter is optional and defaults to 30m; the Go fallback covers
// objects stored before the field existed.
func TestPilotStuckAfterAdmitted(t *testing.T) {
	crd := loadCRD(t, "agentprojects")
	pilot := func(obj map[string]any) map[string]any { return spec(obj)["pilot"].(map[string]any) }
	base := readSample(t, "agentproject.yaml", func(s string) string { return s })
	spec(base)["pilot"] = map[string]any{}
	obj, errs := crd.admit(base)
	if len(errs) > 0 || pilot(obj)["stuckAfter"] != "30m" {
		t.Fatalf("the default applies: %v %v", errs, pilot(obj))
	}
	base = readSample(t, "agentproject.yaml", func(s string) string { return s })
	spec(base)["pilot"] = map[string]any{"stuckAfter": "1h30m"}
	if obj, errs = crd.admit(base); len(errs) > 0 || pilot(obj)["stuckAfter"] != "1h30m" {
		t.Fatalf("a custom stuckAfter is kept: %v %v", errs, pilot(obj))
	}
	if got := (PilotSpec{}).StuckAfterOf(); got != 30*time.Minute {
		t.Errorf("Go fallback %v", got)
	}
}

// pilot.escalateAfter defaults to 2h; an explicit 0 (or less) switches it
// off, unset falls back to the default in Go too.
func TestPilotEscalateAfter(t *testing.T) {
	crd := loadCRD(t, "agentprojects")
	base := readSample(t, "agentproject.yaml", func(s string) string { return s })
	spec(base)["pilot"] = map[string]any{}
	obj, errs := crd.admit(base)
	if got := spec(obj)["pilot"].(map[string]any)["escalateAfter"]; len(errs) > 0 || got != "2h" {
		t.Fatalf("the default applies: %v %v", errs, got)
	}
	for _, c := range []struct {
		in   *metav1.Duration
		want time.Duration
	}{{nil, 2 * time.Hour}, {&metav1.Duration{}, 0}, {&metav1.Duration{Duration: -time.Hour}, 0}, {&metav1.Duration{Duration: 3 * time.Hour}, 3 * time.Hour}} {
		if got := (PilotSpec{EscalateAfter: c.in}).EscalateAfterOf(); got != c.want {
			t.Errorf("EscalateAfterOf(%v) = %v, want %v", c.in, got, c.want)
		}
	}
}

// pilot.answerAfter defaults to 2h; an explicit 0 (or less) switches it off.
func TestPilotAnswerAfter(t *testing.T) {
	crd := loadCRD(t, "agentprojects")
	base := readSample(t, "agentproject.yaml", func(s string) string { return s })
	spec(base)["pilot"] = map[string]any{}
	obj, errs := crd.admit(base)
	if got := spec(obj)["pilot"].(map[string]any)["answerAfter"]; len(errs) > 0 || got != "2h" {
		t.Fatalf("the default applies: %v %v", errs, got)
	}
	for _, c := range []struct {
		in   *metav1.Duration
		want time.Duration
	}{{nil, 2 * time.Hour}, {&metav1.Duration{}, 0}, {&metav1.Duration{Duration: -time.Hour}, 0}, {&metav1.Duration{Duration: 3 * time.Hour}, 3 * time.Hour}} {
		if got := (PilotSpec{AnswerAfter: c.in}).AnswerAfterOf(); got != c.want {
			t.Errorf("AnswerAfterOf(%v) = %v, want %v", c.in, got, c.want)
		}
	}
}

func TestTakenByOperator(t *testing.T) {
	const taken = "taken by the operator, no owner answered "
	for _, c := range []struct {
		after *metav1.Duration
		want  string
	}{{nil, "in time"}, {&metav1.Duration{}, "in time"}, {&metav1.Duration{Duration: 2 * time.Hour}, "within 2 h"},
		{&metav1.Duration{Duration: 90 * time.Minute}, "within 1 h 30 min"}, {&metav1.Duration{Duration: 45 * time.Second}, "within 45 s"}} {
		if got := TakenByOperator(c.after); got != taken+c.want {
			t.Errorf("%v: %q", c.after, got)
		}
	}
}

// The stuck detector's stamps (stateHash, stateChangedAt, pausedAt) are
// stored with the autopilot status.
func TestAutopilotStateStampsAdmitted(t *testing.T) {
	crd := loadCRD(t, "agenttasks")
	ap := map[string]any{"phase": "Paused", "stateHash": "c4c47baf0bed24e8", "stateChangedAt": "2026-11-05T10:12:00Z", "pausedAt": "2026-11-05T10:00:00Z"}
	obj, errs := crd.admit(map[string]any{"status": map[string]any{"autopilot": ap}})
	if len(errs) > 0 {
		t.Fatalf("stamps rejected: %v", errs)
	}
	got := obj["status"].(map[string]any)["autopilot"].(map[string]any)
	for _, k := range []string{"stateHash", "stateChangedAt", "pausedAt"} {
		if got[k] != ap[k] {
			t.Errorf("%s not stored: %v", k, got)
		}
	}
}

// Who ended the last pause (resumedBy) is stored with the autopilot status,
// one of the resolvers only.
func TestAutopilotResumedByAdmitted(t *testing.T) {
	crd := loadCRD(t, "agenttasks")
	for _, by := range []PauseResolver{ResolvedByOperator, ResolvedByPilot, ResolvedByOwner, ResolvedBySelfHealed} {
		obj, errs := crd.admit(map[string]any{"status": map[string]any{"autopilot": map[string]any{"phase": "Running", "resumedBy": string(by)}}})
		if len(errs) > 0 {
			t.Fatalf("resumedBy %s rejected: %v", by, errs)
		}
		if got := obj["status"].(map[string]any)["autopilot"].(map[string]any)["resumedBy"]; got != string(by) {
			t.Errorf("resumedBy %s not stored: %v", by, got)
		}
	}
	if _, errs := crd.admit(map[string]any{"status": map[string]any{"autopilot": map[string]any{"phase": "Running", "resumedBy": "someone"}}}); len(errs) == 0 {
		t.Error("an unknown resolver admitted")
	}
}

// How the last pause ended (resumedVia) and who asked for a run during it
// (pauseRunBy, pauseRunHead) are stored; resumedVia is one of the ways only.
func TestAutopilotResumedViaAdmitted(t *testing.T) {
	crd := loadCRD(t, "agenttasks")
	for _, via := range []PauseResumeVia{ResumedViaReReview, ResumedViaTakeover, ResumedViaPush, ResumedViaMergedByHand,
		ResumedViaClosedByHand, ResumedViaCommand, ResumedViaCauseGone, ResumedViaSelfHealed} {
		ap := map[string]any{"phase": "Paused", "resumedVia": string(via), "pauseRunBy": "@alice", "pauseRunHead": "abc123"}
		obj, errs := crd.admit(map[string]any{"status": map[string]any{"autopilot": ap}})
		if len(errs) > 0 {
			t.Fatalf("resumedVia %s rejected: %v", via, errs)
		}
		got := obj["status"].(map[string]any)["autopilot"].(map[string]any)
		for _, k := range []string{"resumedVia", "pauseRunBy", "pauseRunHead"} {
			if got[k] != ap[k] {
				t.Errorf("%s not stored: %v", k, got)
			}
		}
	}
	if _, errs := crd.admit(map[string]any{"status": map[string]any{"autopilot": map[string]any{"phase": "Running", "resumedVia": "magic"}}}); len(errs) == 0 {
		t.Error("an unknown way to resume admitted")
	}
}

// spec.crossRepo is gone from the CRD: a manifest that still has it is
// rejected, so it must be removed before the upgrade.
func TestProjectCrossRepoIsRejected(t *testing.T) {
	crd := loadCRD(t, "agentprojects")
	obj := readSample(t, "agentproject.yaml", func(s string) string { return s })
	spec(obj)["crossRepo"] = map[string]any{"targets": []any{map[string]any{"project": "a/b", "paths": []any{"a/"}}}}
	if _, errs := crd.admit(obj); !strings.Contains(strings.Join(errs, "\n"), "spec.crossRepo") {
		t.Errorf("errors %v, want one on spec.crossRepo", errs)
	}
}

func TestProjectMaxStepLinesSchema(t *testing.T) {
	crd := loadCRD(t, "agentprojects")
	withLines := func(implement, profile any) map[string]any {
		obj := readSample(t, "agentproject.yaml", func(s string) string { return s })
		agents := spec(obj)["agents"].(map[string]any)
		if implement != nil {
			agents["implement"].(map[string]any)["maxStepLines"] = implement
		}
		if profile != nil {
			agents["profiles"].([]any)[0].(map[string]any)["maxStepLines"] = profile
		}
		return obj
	}
	if _, errs := crd.admit(withLines(nil, nil)); len(errs) > 0 {
		t.Fatalf("unset rejected: %v", errs)
	}
	obj, errs := crd.admit(withLines(int64(400), int64(150)))
	if len(errs) > 0 {
		t.Fatalf("maxStepLines rejected: %v", errs)
	}
	if got := spec(obj)["agents"].(map[string]any)["implement"].(map[string]any)["maxStepLines"]; got != int64(400) {
		t.Fatalf("implement.maxStepLines %v", got)
	}
	for name, tc := range map[string]struct {
		implement, profile any
		want               string
	}{
		"implement zero":     {int64(0), nil, "spec.agents.implement.maxStepLines"},
		"profile negative":   {nil, int64(-1), "spec.agents.profiles[0].maxStepLines"},
		"implement a string": {"400", nil, "spec.agents.implement.maxStepLines"},
	} {
		if _, errs := crd.admit(withLines(tc.implement, tc.profile)); !strings.Contains(strings.Join(errs, "\n"), tc.want) {
			t.Errorf("%s: errors %v, want one on %s", name, errs, tc.want)
		}
	}
}

func TestProjectConflictRoleSchema(t *testing.T) {
	crd := loadCRD(t, "agentprojects")
	withConflict := func(conflict any) map[string]any {
		obj := readSample(t, "agentproject.yaml", func(s string) string { return s })
		spec(obj)["agents"].(map[string]any)["implement"].(map[string]any)["conflict"] = conflict
		return obj
	}
	obj, errs := crd.admit(withConflict(map[string]any{"model": "claude-sonnet-5-5"}))
	if len(errs) > 0 {
		t.Fatalf("conflict role rejected: %v", errs)
	}
	c := spec(obj)["agents"].(map[string]any)["implement"].(map[string]any)["conflict"].(map[string]any)
	if c["freshSession"] != true || c["engine"] != "claude" || c["model"] != "claude-sonnet-5-5" {
		t.Fatalf("expected freshSession and engine defaulted: %v", c)
	}
	if _, errs := crd.admit(withConflict(map[string]any{"model": "claude-sonnet-5-5", "freshSession": false,
		"fallback": map[string]any{"engine": "cursor", "model": "auto"}})); len(errs) > 0 {
		t.Fatalf("freshSession false and a fallback rejected: %v", errs)
	}
	for name, tc := range map[string]struct {
		conflict any
		want     string
	}{
		"bad effort":    {map[string]any{"effort": "huge"}, "spec.agents.implement.conflict.effort"},
		"bad engine":    {map[string]any{"engine": "gpt"}, "spec.agents.implement.conflict.engine"},
		"unknown field": {map[string]any{"session": "fresh"}, "spec.agents.implement.conflict.session"},
	} {
		if _, errs := crd.admit(withConflict(tc.conflict)); !strings.Contains(strings.Join(errs, "\n"), tc.want) {
			t.Errorf("%s: errors %v, want one on %s", name, errs, tc.want)
		}
	}
}

// #274: the operator writes spec.source.retroSpend with Update, and the API
// server prunes what the schema lacks. The unmetered count and the per-row
// flag survive in both CRD copies (the chart's is what the cluster runs).
func TestRetroSpendKeepsUnmetered(t *testing.T) {
	s := SpendSummary{CostUSD: "0.5000", CostKnown: true, UnmeteredCalls: 1, Tokens: SpendTokens{Input: 10},
		TopKinds:  []SpendDriver{{Key: "review", Label: "review", Unmetered: true}},
		TopModels: []SpendDriver{{Key: "claude-opus-5-5", Label: "claude-opus-5-5", CostUSD: "0.5000", Tokens: 10}, {Key: "auto", Label: CursorAutoLabel, Unmetered: true}}}
	b, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"../../config/crd/bases/ai.wiemers.me_agenttasks.yaml", "../../charts/ai-operator/files/crds/ai.wiemers.me_agenttasks.yaml"} {
		crd := loadCRDFile(t, path)
		var spend map[string]any
		if err := json.Unmarshal(b, &spend); err != nil {
			t.Fatal(err)
		}
		obj, errs := crd.admit(map[string]any{"spec": map[string]any{"source": map[string]any{"retroSpend": spend}}})
		if obj == nil {
			t.Fatalf("%s prunes %v", path, errs)
		}
		for _, e := range errs {
			if strings.Contains(e, "retroSpend") {
				t.Errorf("%s rejects the spend: %s", path, e)
			}
		}
		got, err := json.Marshal(spec(obj)["source"].(map[string]any)["retroSpend"])
		if err != nil {
			t.Fatal(err)
		}
		var back SpendSummary
		if err := json.Unmarshal(got, &back); err != nil {
			t.Fatal(err)
		}
		if back.UnmeteredCalls != 1 || len(back.TopModels) != 2 || !back.TopModels[1].Unmetered || len(back.TopKinds) != 1 || !back.TopKinds[0].Unmetered {
			t.Errorf("%s: stored %s", path, got)
		}
	}
}

func TestProjectReleaseSchema(t *testing.T) {
	crd := loadCRD(t, "agentprojects")
	withRelease := func(release any) map[string]any {
		obj := readSample(t, "agentproject.yaml", func(s string) string { return s })
		spec(obj)["workflow"] = map[string]any{"release": release}
		return obj
	}
	obj, errs := crd.admit(withRelease(map[string]any{}))
	if len(errs) > 0 {
		t.Fatalf("empty release rejected: %v", errs)
	}
	r := spec(obj)["workflow"].(map[string]any)["release"].(map[string]any)
	if r["mode"] != "Auto" || r["minInterval"] != "15m" || r["maxUnreleasedAge"] != "24h" {
		t.Fatalf("defaults: %v", r)
	}
	obj, errs = crd.admit(withRelease(map[string]any{"mode": "Off", "minInterval": "1h"}))
	if len(errs) > 0 {
		t.Fatalf("Off rejected: %v", errs)
	}
	r = spec(obj)["workflow"].(map[string]any)["release"].(map[string]any)
	if r["mode"] != "Off" || r["minInterval"] != "1h" {
		t.Fatalf("explicit values: %v", r)
	}
	if _, errs := crd.admit(withRelease(map[string]any{"mode": "Sometimes"})); !strings.Contains(strings.Join(errs, "\n"), "spec.workflow.release.mode") {
		t.Fatalf("bad mode admitted: %v", errs)
	}
}

func TestDecisionSyncWatermarkAdmitted(t *testing.T) {
	crd := loadCRD(t, "agenttasks")
	obj, errs := crd.admit(map[string]any{"status": map[string]any{"decisions": map[string]any{"checkedAt": "2026-11-15T10:00:00Z"}}})
	if len(errs) > 0 {
		t.Fatalf("status.decisions rejected: %v", errs)
	}
	if got := obj["status"].(map[string]any)["decisions"].(map[string]any)["checkedAt"]; got != "2026-11-15T10:00:00Z" {
		t.Fatalf("checkedAt not stored: %v", got)
	}
}

func TestProjectSetCRD(t *testing.T) {
	data, err := os.ReadFile("../../config/crd/bases/ai.wiemers.me_agentprojectsets.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var crd apiextensionsv1.CustomResourceDefinition
	if err := yaml.Unmarshal(data, &crd); err != nil {
		t.Fatal(err)
	}
	if crd.Spec.Scope != apiextensionsv1.NamespaceScoped || crd.Spec.Names.Kind != "AgentProjectSet" || len(crd.Spec.Names.ShortNames) != 1 || crd.Spec.Names.ShortNames[0] != "aps" {
		t.Errorf("names %+v, scope %s", crd.Spec.Names, crd.Spec.Scope)
	}
	v := crd.Spec.Versions[0]
	if v.Subresources == nil || v.Subresources.Status == nil {
		t.Error("no status subresource")
	}
	s := v.Schema.OpenAPIV3Schema.Properties["spec"]
	if tmpl := s.Properties["template"]; tmpl.XPreserveUnknownFields == nil || !*tmpl.XPreserveUnknownFields || tmpl.Type != "object" {
		t.Errorf("spec.template %+v", tmpl)
	}
	if inc := s.Properties["include"]; inc.MinItems == nil || *inc.MinItems != 1 {
		t.Errorf("spec.include %+v", inc)
	}
	for field, want := range map[string]string{"pollInterval": `"2m"`, "dormantAfter": `"168h"`} {
		if d := s.Properties[field].Default; d == nil || string(d.Raw) != want {
			t.Errorf("spec.%s default %v, want %s", field, d, want)
		}
	}
	if _, err := os.Stat("../../charts/ai-operator/files/crds/ai.wiemers.me_agentprojectsets.yaml"); err != nil {
		t.Errorf("chart lacks the CRD: %v", err)
	}
}

func TestProjectSetSampleAdmitted(t *testing.T) {
	for _, path := range []string{
		"../../config/crd/bases/ai.wiemers.me_agentprojectsets.yaml",
		"../../charts/ai-operator/files/crds/ai.wiemers.me_agentprojectsets.yaml",
	} {
		crd := loadCRDFile(t, path)
		obj, errs := crd.admit(readSample(t, "agentprojectset.yaml", func(s string) string {
			return s + "    agents:\n      custom: {deep: [1, {x: y}]}\n"
		}))
		if len(errs) > 0 {
			t.Fatalf("%s: sample rejected: %v", path, errs)
		}
		tmpl := spec(obj)["template"].(map[string]any)
		if tmpl["maxConcurrentRuns"] != int64(1) && tmpl["maxConcurrentRuns"] != float64(1) {
			t.Errorf("template %v", tmpl)
		}
		if deep := tmpl["agents"].(map[string]any)["custom"].(map[string]any)["deep"]; deep == nil {
			t.Errorf("template lost nested fields: %v", tmpl)
		}
		entry := spec(obj)["projects"].([]any)[0].(map[string]any)
		if entry["path"] != "my-group/shop" || entry["name"] != "shop" || entry["spec"] == nil {
			t.Errorf("projects[0] %v", entry)
		}

		obj, errs = crd.admit(map[string]any{"spec": map[string]any{
			"gitlab":   map[string]any{"group": "g", "tokenSecretRef": map[string]any{"name": "gitlab", "key": "token"}},
			"include":  []any{"g/**"},
			"projects": []any{map[string]any{"path": "g/p", "spec": map[string]any{"custom": map[string]any{"deep": []any{1}}, "budget": nil}}},
		}})
		if len(errs) > 0 {
			t.Fatalf("set with entry rejected: %v", errs)
		}
		if es := spec(obj)["projects"].([]any)[0].(map[string]any)["spec"].(map[string]any); es["custom"] == nil {
			t.Errorf("entry spec lost unknown fields: %v", es)
		}

		obj, errs = crd.admit(map[string]any{"spec": map[string]any{
			"gitlab":  map[string]any{"group": "g", "tokenSecretRef": map[string]any{"name": "gitlab", "key": "token"}},
			"include": []any{"g/**"},
		}})
		if len(errs) > 0 {
			t.Fatalf("minimal set rejected: %v", errs)
		}
		if s := spec(obj); s["pollInterval"] != "2m" || s["dormantAfter"] != "168h" || s["gitlab"].(map[string]any)["url"] != "https://gitlab.com" {
			t.Errorf("defaults not applied: %v", s)
		}
	}
}

func TestProjectSetSchemaRejects(t *testing.T) {
	crd := loadCRD(t, "agentprojectsets")
	ref := map[string]any{"name": "gitlab", "key": "token"}
	for _, tc := range []struct {
		name string
		spec map[string]any
		want string
	}{
		{"no include", map[string]any{"gitlab": map[string]any{"group": "g", "tokenSecretRef": ref}}, "spec.include in body is required"},
		{"empty include", map[string]any{"gitlab": map[string]any{"group": "g", "tokenSecretRef": ref}, "include": []any{}}, "spec.include in body should have at least 1 items"},
		{"no group", map[string]any{"gitlab": map[string]any{"tokenSecretRef": ref}, "include": []any{"g/**"}}, "spec.gitlab.group in body is required"},
		{"empty group", map[string]any{"gitlab": map[string]any{"group": "", "tokenSecretRef": ref}, "include": []any{"g/**"}}, "spec.gitlab.group in body should be at least 1 chars long"},
		{"no token", map[string]any{"gitlab": map[string]any{"group": "g"}, "include": []any{"g/**"}}, "spec.gitlab.tokenSecretRef in body is required"},
		{"template not an object", map[string]any{"gitlab": map[string]any{"group": "g", "tokenSecretRef": ref}, "include": []any{"g/**"}, "template": "x"}, "spec.template in body must be of type object"},
		{"entry without path", map[string]any{"gitlab": map[string]any{"group": "g", "tokenSecretRef": ref}, "include": []any{"g/**"}, "projects": []any{map[string]any{"name": "p"}}}, "spec.projects[0].path"},
		{"entry spec not an object", map[string]any{"gitlab": map[string]any{"group": "g", "tokenSecretRef": ref}, "include": []any{"g/**"}, "projects": []any{map[string]any{"path": "g/p", "spec": []any{}}}}, "spec.projects[0].spec in body must be of type object"},
		{"entry name too long", map[string]any{"gitlab": map[string]any{"group": "g", "tokenSecretRef": ref}, "include": []any{"g/**"}, "projects": []any{map[string]any{"path": "g/p", "name": strings.Repeat("a", 64)}}}, "spec.projects[0].name"},
	} {
		if _, errs := crd.admit(map[string]any{"spec": tc.spec}); !strings.Contains(strings.Join(errs, "\n"), tc.want) {
			t.Errorf("%s: errors %v, want %q", tc.name, errs, tc.want)
		}
	}
	if _, errs := crd.admit(map[string]any{"metadata": map[string]any{"name": "x"}}); !strings.Contains(strings.Join(errs, "\n"), "spec in body is required") {
		t.Errorf("set without spec admitted: %v", errs)
	}
	obj := map[string]any{"status": map[string]any{"projects": []any{map[string]any{"path": "g/p", "state": "lost"}}}}
	if _, errs := crd.admit(obj); !strings.Contains(strings.Join(errs, "\n"), "status.projects[0].state") {
		t.Errorf("unknown state admitted: %v", errs)
	}
}

func TestLooseIssuesSchema(t *testing.T) {
	crd := loadCRD(t, "agentprojects")
	project := func(li map[string]any) map[string]any {
		s := map[string]any{}
		if li != nil {
			s["looseIssues"] = li
		}
		return map[string]any{"spec": s}
	}
	obj, errs := crd.admit(project(map[string]any{}))
	if joined := strings.Join(errs, "\n"); strings.Contains(joined, "looseIssues") {
		t.Fatalf("empty looseIssues rejected: %v", errs)
	}
	li, _ := spec(obj)["looseIssues"].(map[string]any)
	if li["maxParallel"] != int64(1) && li["maxParallel"] != float64(1) {
		t.Errorf("maxParallel default %v (%T), want 1", li["maxParallel"], li["maxParallel"])
	}
	for _, n := range []int64{1, 10} {
		_, errs := crd.admit(project(map[string]any{"enabled": true, "maxParallel": n}))
		if strings.Contains(strings.Join(errs, "\n"), "looseIssues") {
			t.Errorf("maxParallel %d rejected: %v", n, errs)
		}
	}
	for _, n := range []int64{0, 11} {
		_, errs := crd.admit(project(map[string]any{"maxParallel": n}))
		if !strings.Contains(strings.Join(errs, "\n"), "spec.looseIssues.maxParallel") {
			t.Errorf("maxParallel %d: errors %v, want one on spec.looseIssues.maxParallel", n, errs)
		}
	}
}

func TestQueueTaskAndLeftItemSchema(t *testing.T) {
	crd := loadCRD(t, "agenttasks")
	item := map[string]any{"iid": int64(5), "state": "Left", "leftReason": "closed", "leftAt": "2026-11-26T10:00:00Z",
		"takenBy": "@jo", "takenAt": "2026-11-26T09:00:00Z"}
	obj := map[string]any{
		"spec":   map[string]any{"projectRef": "shop", "type": "Queue"},
		"status": map[string]any{"autopilot": map[string]any{"phase": "Running", "items": []any{item}}},
	}
	for _, e := range func() []string { _, e := crd.admit(obj); return e }() {
		if strings.Contains(e, "spec.type") || strings.Contains(e, "state") || strings.Contains(e, "left") || strings.Contains(e, "taken") {
			t.Errorf("Queue task or Left item rejected: %v", e)
		}
	}
	obj["spec"].(map[string]any)["type"] = "Other"
	if _, errs := crd.admit(obj); !strings.Contains(strings.Join(errs, "\n"), "spec.type") {
		t.Errorf("type Other: errors %v", errs)
	}
}

// looseIssues.pilot defaults to {} so that roundIssues 5 and roundHours 24
// apply; explicit 0 values (a limit switched off) are kept.
func TestLooseIssuesPilotSchema(t *testing.T) {
	crd := loadCRD(t, "agentprojects")
	admit := func(li map[string]any) (map[string]any, string) {
		obj, errs := crd.admit(map[string]any{"spec": map[string]any{"looseIssues": li}})
		if obj == nil {
			return nil, strings.Join(errs, "\n")
		}
		p, _ := spec(obj)["looseIssues"].(map[string]any)["pilot"].(map[string]any)
		return p, strings.Join(errs, "\n")
	}
	num := func(v any) any {
		if f, ok := v.(float64); ok {
			return int64(f)
		}
		return v
	}
	for name, tc := range map[string]struct {
		li            map[string]any
		issues, hours int64
	}{
		"absent":   {map[string]any{}, 5, 24},
		"empty":    {map[string]any{"pilot": map[string]any{}}, 5, 24},
		"zero":     {map[string]any{"pilot": map[string]any{"roundIssues": int64(0), "roundHours": int64(0)}}, 0, 0},
		"maximums": {map[string]any{"pilot": map[string]any{"roundIssues": int64(50), "roundHours": int64(168)}}, 50, 168},
	} {
		p, errs := admit(tc.li)
		if strings.Contains(errs, "looseIssues") {
			t.Errorf("%s: rejected: %s", name, errs)
			continue
		}
		if num(p["roundIssues"]) != tc.issues || num(p["roundHours"]) != tc.hours {
			t.Errorf("%s: pilot %v, want roundIssues %d and roundHours %d", name, p, tc.issues, tc.hours)
		}
	}
	for _, tc := range []struct {
		field string
		n     int64
	}{{"roundIssues", -1}, {"roundIssues", 51}, {"roundHours", -1}, {"roundHours", 169}} {
		_, errs := admit(map[string]any{"pilot": map[string]any{tc.field: tc.n}})
		if !strings.Contains(errs, "spec.looseIssues.pilot."+tc.field) {
			t.Errorf("%s %d: errors %s, want one on spec.looseIssues.pilot.%s", tc.field, tc.n, errs, tc.field)
		}
	}
}

// The round of the queue's pilot and the round note handshake are admitted;
// a note over MaxRoundNote characters is rejected.
func TestQueuePilotRoundSchema(t *testing.T) {
	crd := loadCRD(t, "agenttasks")
	queue := func(note string) map[string]any {
		return map[string]any{
			"spec": map[string]any{"projectRef": "shop", "type": "Queue"},
			"status": map[string]any{"autopilot": map[string]any{"phase": "Running", "round": map[string]any{
				"number": int64(3), "startedAt": "2026-11-26T09:12:00Z", "finished": int64(2), "costUSD": "1.40",
				"startCostUSD": "7.25", "note": note, "noteRequest": int64(12)}}},
		}
	}
	pilot := func(note string) map[string]any {
		return map[string]any{
			"spec": map[string]any{"projectRef": "shop", "type": "Coordinate", "queueTask": "shop-loose",
				"source": map[string]any{"roundNote": int64(12), "pilotRound": map[string]any{
					"number": int64(3), "startedAt": "2026-11-26T09:12:00Z", "note": note, "startCostUSD": "7.25"}}},
			"status": map[string]any{"pilot": map[string]any{"roundNote": map[string]any{
				"request": int64(12), "note": note, "failed": ""}}},
		}
	}
	relevant := func(errs []string) []string {
		var out []string
		for _, e := range errs {
			if strings.Contains(e, "round") || strings.Contains(e, "queueTask") || strings.Contains(e, "Round") {
				out = append(out, e)
			}
		}
		return out
	}
	ok := strings.Repeat("ä", MaxRoundNote)
	for name, obj := range map[string]map[string]any{"queue": queue(ok), "pilot": pilot(ok)} {
		if _, errs := crd.admit(obj); len(relevant(errs)) > 0 {
			t.Errorf("%s with a round rejected: %v", name, errs)
		}
	}
	long := strings.Repeat("x", MaxRoundNote+1)
	for name, want := range map[string][]string{
		"queue": {"status.autopilot.round.note"},
		"pilot": {"spec.source.pilotRound.note", "status.pilot.roundNote.note"},
	} {
		obj := queue(long)
		if name == "pilot" {
			obj = pilot(long)
		}
		_, errs := crd.admit(obj)
		for _, w := range want {
			if !strings.Contains(strings.Join(errs, "\n"), w) {
				t.Errorf("%s: a %d-character note: errors %v, want one on %s", name, len(long), errs, w)
			}
		}
	}
}

func TestEngineEnum(t *testing.T) {
	crd := loadCRD(t, "agentprojects")
	for engine, ok := range map[string]bool{"claude": true, "claude-api": true, "cursor": true, "claude-pro": false} {
		obj := readSample(t, "agentproject.yaml", func(s string) string { return s })
		agents, _ := spec(obj)["agents"].(map[string]any)
		agents["review"] = map[string]any{"engine": engine, "model": "claude-sonnet-5-5"}
		_, errs := crd.admit(obj)
		if got := len(errs) == 0; got != ok {
			t.Errorf("engine %s: admitted %v, want %v (%v)", engine, got, ok, errs)
		}
		if !ok && !strings.Contains(strings.Join(errs, "\n"), "spec.agents.review.engine") {
			t.Errorf("engine %s: errors %v, want one on spec.agents.review.engine", engine, errs)
		}
	}
}

// The API server keeps the merge cause of a pause and of a hold.
func TestMergeCauseSchema(t *testing.T) {
	crd := loadCRD(t, "agenttasks")
	hold := map[string]any{"kind": "mergeRequest", "reason": "!1 needs an approval", "since": "2026-12-23T10:00:00Z", "mergeCause": "not_approved"}
	ap := map[string]any{"phase": "Paused", "pauseKind": "mergeRequest", "mergeCause": "draft",
		"items": []any{map[string]any{"iid": int64(5), "state": "Active", "hold": hold}}}
	got, errs := crd.admit(map[string]any{"spec": map[string]any{"projectRef": "shop", "type": "Queue"}, "status": map[string]any{"autopilot": ap}})
	for _, e := range errs {
		if strings.Contains(e, "mergeCause") || strings.Contains(e, "hold") {
			t.Errorf("rejected: %v", e)
		}
	}
	kept := got["status"].(map[string]any)["autopilot"].(map[string]any)
	item := kept["items"].([]any)[0].(map[string]any)
	if kept["mergeCause"] != "draft" || item["hold"].(map[string]any)["mergeCause"] != "not_approved" {
		t.Errorf("mergeCause was pruned: %v", kept)
	}
}

// spec.pilot has maxTriesPerProblem (default 3, at least 1) and no other
// limit of the pilot's own actions: an object stored with the one that
// counted per head loses it and uses the default.
func TestPilotMaxTriesPerProblem(t *testing.T) {
	const removed = "max" + "Interventions" + "PerIssue" // spelled apart: no source names it
	for _, crd := range []crdSchema{loadCRD(t, "agentprojects"), loadCRDFile(t, "../../charts/ai-operator/files/crds/ai.wiemers.me_agentprojects.yaml")} {
		var fields []string
		for f := range crd.structural.Properties["spec"].Properties["pilot"].Properties {
			fields = append(fields, f)
		}
		slices.Sort(fields)
		if want := []string{"answerAfter", "autonomy", "escalateAfter", "maxBudgetUSD", "maxTriesPerProblem", "mention", "stuckAfter"}; !slices.Equal(fields, want) {
			t.Errorf("spec.pilot has %v, want %v", fields, want)
		}
		base := readSample(t, "agentproject.yaml", func(s string) string { return s })
		spec(base)["pilot"] = map[string]any{}
		obj, errs := crd.admit(base)
		if got := spec(obj)["pilot"].(map[string]any)["maxTriesPerProblem"]; len(errs) > 0 || fmt.Sprint(got) != "3" {
			t.Errorf("the default applies: %v %v", errs, got)
		}
		spec(base)["pilot"] = map[string]any{"maxTriesPerProblem": int64(0)}
		if _, errs := crd.admit(base); len(errs) == 0 {
			t.Error("0 tries are rejected")
		}
	}
	var p AgentProject
	if err := json.Unmarshal([]byte(`{"spec":{"pilot":{"`+removed+`":7}}}`), &p); err != nil {
		t.Fatal(err)
	}
	if got := p.Spec.WithDefaults().Pilot.MaxTriesPerProblem; got != 3 {
		t.Errorf("a stored object uses %d tries, want 3", got)
	}
	tasks := loadCRD(t, "agenttasks").structural.Properties["status"].Properties["pilot"].Properties
	if _, ok := tasks["tries"]; !ok {
		t.Error("status.pilot has no tries")
	}
	if _, ok := tasks["interventions"]; ok {
		t.Error("status.pilot still has the counts per head")
	}
}

// The API server keeps a full entry of status.problems and refuses a reason
// for a hand-over it does not know.
func TestProblemsSchema(t *testing.T) {
	at := metav1.NewTime(time.Date(2026, 12, 27, 10, 0, 0, 0, time.UTC))
	full := ProblemStatus{IssueIID: 14, Kind: string(PauseCIRed), OpenedAt: at, LastProgressAt: at, ProgressHash: "0123456789abcdef",
		HandedOverAt: &at, HandedOverFor: HandOverTriesUsed, NoteURL: "https://gitlab.example/g/p/-/issues/3#note_1", LeftByOwner: true, OwnerActedAt: &at,
		Summary: &ProblemSummary{What: strings.Repeat("ü", 300), Why: strings.Repeat("ü", 1500), Confidence: ProblemLikely, By: SummaryByPilot, At: at,
			Limits: "The pilot's budget is used up.", Evidence: slices.Repeat([]ProblemEvidence{{Text: "job web failed", URL: "https://gitlab.example/g/p/-/jobs/1"}}, 5),
			Fixes: []ProblemFix{{Text: "Unskip #12", Command: "/agent unskip #12"}, {Text: "Raise the limit", PromptID: "Q3", OptionID: "B"}}}}
	crd := loadCRD(t, "agenttasks")
	admit := func(change func(p *ProblemStatus)) (map[string]any, string) {
		p := *full.DeepCopy()
		change(&p)
		raw, err := json.Marshal([]ProblemStatus{p})
		if err != nil {
			t.Fatal(err)
		}
		var list []any
		if err := json.Unmarshal(raw, &list); err != nil {
			t.Fatal(err)
		}
		got, errs := crd.admit(map[string]any{"spec": map[string]any{"projectRef": "shop", "type": "Queue"}, "status": map[string]any{"problems": list}})
		return got, strings.Join(errs, "\n")
	}
	got, errs := admit(func(*ProblemStatus) {})
	if strings.Contains(errs, "problems") {
		t.Fatalf("a full entry is rejected: %s", errs)
	}
	raw, err := json.Marshal(got["status"].(map[string]any)["problems"])
	if err != nil {
		t.Fatal(err)
	}
	var kept []ProblemStatus
	if err := json.Unmarshal(raw, &kept); err != nil {
		t.Fatal(err)
	}
	want, _ := json.Marshal([]ProblemStatus{full})
	if again, _ := json.Marshal(kept); string(again) != string(want) {
		t.Errorf("fields were pruned:\n%s\nwant\n%s", again, want)
	}
	for field, change := range map[string]func(p *ProblemStatus){
		"handedOverFor":      func(p *ProblemStatus) { p.HandedOverFor = "bored" },
		"summary.what":       func(p *ProblemStatus) { p.Summary.What += "ü" },
		"summary.why":        func(p *ProblemStatus) { p.Summary.Why += "ü" },
		"summary.confidence": func(p *ProblemStatus) { p.Summary.Confidence = "sure" },
		"summary.by":         func(p *ProblemStatus) { p.Summary.By = "ada" },
		"summary.evidence":   func(p *ProblemStatus) { p.Summary.Evidence = append(p.Summary.Evidence, ProblemEvidence{Text: "x"}) },
		"summary.fixes":      func(p *ProblemStatus) { p.Summary.Fixes = slices.Repeat(p.Summary.Fixes[:1], 7) },
	} {
		if _, errs := admit(change); !strings.Contains(errs, field) {
			t.Errorf("%s: errors %q, want one on it", field, errs)
		}
	}
}
