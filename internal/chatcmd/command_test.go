package chatcmd

import (
	"reflect"
	"slices"
	"strings"
	"testing"
)

func TestParse(t *testing.T) {
	for _, tc := range []struct {
		body    string
		want    Command
		wantErr string
	}{
		{`{"cmd":"retry"}`, Command{Cmd: "retry"}, ""},
		{`{"cmd":"review"}`, Command{Cmd: "review"}, ""},
		{`{"cmd":"pause"}`, Command{Cmd: "pause"}, ""},
		{`{"cmd":"resume"}`, Command{Cmd: "resume"}, ""},
		{`{"cmd":"resume","issue":2}`, Command{Cmd: "resume", Issue: 2}, ""},
		{`{"cmd":"resume","issue":-2}`, Command{}, "resume takes only an issue > 0, or nothing"},
		{`{"cmd":"resume","issue":2,"engine":"claude"}`, Command{}, "resume takes only an issue > 0, or nothing"},
		{`{"cmd":"resume","proposal":1}`, Command{}, "resume takes only an issue > 0, or nothing"},
		{`{"cmd":"resume","issue":2,"sha":"5a0e000"}`, Command{}, "resume takes no sha"},
		{`{"cmd":"parallel","parallel":2}`, Command{Cmd: "parallel", Parallel: 2}, ""},
		{`{"cmd":"parallel","parallel":10}`, Command{Cmd: "parallel", Parallel: 10}, ""},
		{`{"cmd":"parallel"}`, Command{}, "parallel needs only parallel, from 1 to 10"},
		{`{"cmd":"parallel","parallel":0}`, Command{}, "parallel needs only parallel, from 1 to 10"},
		{`{"cmd":"parallel","parallel":11}`, Command{}, "parallel needs only parallel, from 1 to 10"},
		{`{"cmd":"parallel","parallel":2,"issue":3}`, Command{}, "parallel needs only parallel, from 1 to 10"},
		{`{"cmd":"parallel","parallel":2,"usd":"40"}`, Command{}, "parallel takes no usd"},
		{`{"cmd":"resume","parallel":2}`, Command{}, "resume takes no parallel"},
		{`{"cmd":"start"}`, Command{Cmd: "start"}, ""},
		{`{"cmd":"move","to":" Top "}`, Command{Cmd: "move", To: "top"}, ""},
		{`{"cmd":"move","to":"bottom"}`, Command{Cmd: "move", To: "bottom"}, ""},
		{`{"cmd":"move","before":6}`, Command{Cmd: "move", Before: 6}, ""},
		{`{"cmd":"move","after":6}`, Command{Cmd: "move", After: 6}, ""},
		{`{"cmd":"move"}`, Command{}, "move needs exactly one of"},
		{`{"cmd":"move","to":"top","before":6}`, Command{}, "move needs exactly one of"},
		{`{"cmd":"move","before":6,"after":5}`, Command{}, "move needs exactly one of"},
		{`{"cmd":"move","to":"middle"}`, Command{}, `move to "middle" is not top or bottom`},
		{`{"cmd":"move","before":-6}`, Command{}, "needs a milestone > 0"},
		{`{"cmd":"move","after":6,"issue":3}`, Command{}, "move takes only to, before or after"},
		{`{"cmd":"move","to":"top","sha":"5a0e000"}`, Command{}, "move takes no sha"},
		{`{"cmd":"start","to":"top"}`, Command{}, "start takes no to, before or after"},
		{`{"cmd":"skip","issue":3,"before":6}`, Command{}, "skip takes no to, before or after"},
		{`{"cmd":"pause","after":6}`, Command{}, "pause takes no to, before or after"},
		{`{"cmd":" Unstart "}`, Command{Cmd: "unstart"}, ""},
		{`{"cmd":"endMilestone"}`, Command{Cmd: "endmilestone"}, ""},
		{`{"cmd":"restart"}`, Command{Cmd: "restart"}, ""},
		{`{"cmd":" Restart "}`, Command{Cmd: "restart"}, ""},
		{`{"cmd":"restart","issue":3}`, Command{}, "restart takes no arguments"},
		{`{"cmd":" Lessons "}`, Command{Cmd: "lessons"}, ""},
		{`{"cmd":"lessons","issue":3}`, Command{}, "lessons takes no arguments"},
		{`{"cmd":"lessons","text":"now"}`, Command{}, "lessons takes no prompt, option or text"},
		{`{"cmd":"lessons","action":"go","mr":4}`, Command{}, "lessons takes no action or mr"},
		{`{"cmd":" Renovate "}`, Command{Cmd: "renovate"}, ""},
		{`{"cmd":"renovate","issue":3}`, Command{}, "renovate takes no arguments"},
		{`{"cmd":"renovate","text":"foo"}`, Command{}, "renovate takes no prompt, option or text"},
		{`{"cmd":"renovate","action":" Go ","mr":45}`, Command{Cmd: "renovate", Action: "go", MR: 45}, ""},
		{`{"cmd":"renovate","action":"close","mr":45}`, Command{Cmd: "renovate", Action: "close", MR: 45}, ""},
		{`{"cmd":"renovate","action":"dismiss","mr":45}`, Command{Cmd: "renovate", Action: "dismiss", MR: 45}, ""},
		{`{"cmd":"renovate","action":"merge","mr":45}`, Command{}, "renovate takes nothing, or an action (go, close, dismiss) and mr > 0"},
		{`{"cmd":"renovate","action":"go"}`, Command{}, "renovate takes nothing, or an action (go, close, dismiss) and mr > 0"},
		{`{"cmd":"renovate","action":"go","mr":-1}`, Command{}, "renovate takes nothing, or an action (go, close, dismiss) and mr > 0"},
		{`{"cmd":"renovate","mr":45}`, Command{}, "renovate takes nothing, or an action (go, close, dismiss) and mr > 0"},
		{`{"cmd":"renovate","action":"go","mr":45,"issue":3}`, Command{}, "renovate takes no arguments"},
		{`{"cmd":"skip","issue":3,"mr":45}`, Command{}, "skip takes no action or mr"},
		{`{"cmd":"start","issue":3}`, Command{}, "start takes no arguments"},
		{`{"cmd":"unstart","engine":"claude"}`, Command{}, "unstart takes no arguments"},
		{`{"cmd":"endmilestone","proposal":1}`, Command{}, "endmilestone takes no arguments"},
		{`{"cmd":"start","sha":"5a0e000"}`, Command{}, "start takes no sha"},
		{`{"cmd":"endmilestone","usd":"4"}`, Command{}, "endmilestone takes no usd"},
		{`{"cmd":"use","engine":"claude","model":"opus","effort":"high"}`,
			Command{Cmd: "use", Engine: "claude", Model: "opus", Effort: "high"}, ""},
		{`{"cmd":"use","engine":"Claude","model":"opus"}`,
			Command{Cmd: "use", Engine: "claude", Model: "opus"}, ""},
		{`{"cmd":"use","default":true}`, Command{Cmd: "use", Default: true}, ""},
		{`{"cmd":"effort","effort":"high"}`, Command{Cmd: "effort", Effort: "high"}, ""},
		{`{"cmd":"effort","effort":"default"}`, Command{Cmd: "effort", Effort: "default"}, ""},
		{`{"cmd":"skip","issue":12}`, Command{Cmd: "skip", Issue: 12}, ""},
		{`{"cmd":"merge","issue":12,"sha":" 5A0E000 "}`, Command{Cmd: "merge", Issue: 12, SHA: "5a0e000"}, ""},
		{`{"cmd":"accept","proposal":3}`, Command{Cmd: "accept", Proposal: 3}, ""},
		{`{"cmd":"reject","proposal":3}`, Command{Cmd: "reject", Proposal: 3}, ""},
		{`{"cmd":"budget","usd":" 40 "}`, Command{Cmd: "budget", USD: "40"}, ""},
		{`{"cmd":"budget","usd":"$12.50"}`, Command{Cmd: "budget", USD: "$12.50"}, ""},
		{`{"cmd":"budget","usd":"Default"}`, Command{Cmd: "budget", USD: "default"}, ""},
		{`{"cmd":"budget"}`, Command{}, "budget needs usd"},
		{`{"cmd":"budget","usd":"0"}`, Command{}, "must be above 0"},
		{`{"cmd":"budget","usd":"five"}`, Command{}, "no budget"},
		{`{"cmd":"budget","usd":"40","issue":3}`, Command{}, "budget takes only usd"},
		{`{"cmd":"retry","usd":"40"}`, Command{}, "retry takes no usd"},
		{`{}`, Command{}, "cmd is required"},
		{`{"cmd":""}`, Command{}, "cmd is required"},
		{`{"cmd":"retry","extra":1}`, Command{}, "invalid command"},
		{`{"cmd":"nope"}`, Command{}, `unknown cmd "nope"`},
		{`{"cmd":"retry","engine":"claude"}`, Command{}, "retry takes no arguments"},
		{`{"cmd":"use"}`, Command{}, "use needs engine"},
		{`{"cmd":"use","engine":"gpt","model":"x"}`, Command{}, "use needs engine"},
		{`{"cmd":"use","engine":"claude"}`, Command{}, "use needs a model"},
		{"{\"cmd\":\"use\",\"engine\":\"claude\",\"model\":\"a b\"}", Command{}, "not a plain model name"},
		{"{\"cmd\":\"use\",\"engine\":\"claude\",\"model\":\"x`y\"}", Command{}, "not a plain model name"},
		{`{"cmd":"use","engine":"claude","model":"opus","effort":"nope"}`, Command{}, "not valid"},
		{`{"cmd":"use","default":true,"model":"x"}`, Command{}, "use default takes no other"},
		{`{"cmd":"effort"}`, Command{}, "effort needs an effort"},
		{`{"cmd":"effort","effort":"nope"}`, Command{}, "not valid"},
		{`{"cmd":"skip"}`, Command{}, "skip needs issue"},
		{`{"cmd":"skip","issue":0}`, Command{}, "skip needs issue"},
		{`{"cmd":"skip","issue":1,"engine":"claude"}`, Command{}, "skip takes only issue"},
		{`{"cmd":"merge","issue":12}`, Command{}, "merge needs issue > 0 and the sha"},
		{`{"cmd":"merge","issue":12,"sha":"5a0e"}`, Command{}, "merge needs issue > 0 and the sha"},
		{`{"cmd":"merge","issue":12,"sha":"5a0e000","effort":"high"}`, Command{}, "merge takes only issue and sha"},
		{`{"cmd":"skip","issue":12,"sha":"5a0e000"}`, Command{}, "skip takes no sha"},
		{`{"cmd":"accept"}`, Command{}, "accept needs proposal"},
		{`{"cmd":"accept","proposal":0}`, Command{}, "accept needs proposal"},
		{`{"cmd":"reject","proposal":1,"issue":2}`, Command{}, "reject takes only proposal"},
		{`{"cmd":"retry"}{"cmd":"review"}`, Command{}, "trailing data"},
		{`{"cmd":"answer","prompt":"Q3","option":"A"}`, Command{Cmd: "answer", Prompt: "Q3", Option: "A"}, ""},
		{`{"cmd":"answer","prompt":" q12 ","option":"e"}`, Command{Cmd: "answer", Prompt: "Q12", Option: "E"}, ""},
		{`{"cmd":"answer","prompt":"Q3","text":"  take the second API  "}`, Command{Cmd: "answer", Prompt: "Q3", Text: "take the second API"}, ""},
		{`{"cmd":"done","prompt":"q3"}`, Command{Cmd: "done", Prompt: "Q3"}, ""},
		{`{"cmd":"reopen","prompt":"Q3"}`, Command{Cmd: "reopen", Prompt: "Q3"}, ""},
		{`{"cmd":"done"}`, Command{}, "done needs only a prompt"},
		{`{"cmd":"reopen","prompt":"Q3","option":"A"}`, Command{}, "reopen needs only a prompt"},
		{`{"cmd":"done","prompt":"Q3","issue":1}`, Command{}, "done needs only a prompt"},
		{`{"cmd":"answer","option":"A"}`, Command{}, "answer needs a prompt"},
		{`{"cmd":"answer","prompt":"Q0","option":"A"}`, Command{}, "answer needs a prompt"},
		{`{"cmd":"answer","prompt":"P3","option":"A"}`, Command{}, "answer needs a prompt"},
		{`{"cmd":"answer","prompt":"Q3"}`, Command{}, "either an option or a text"},
		{`{"cmd":"answer","prompt":"Q3","text":"   "}`, Command{}, "either an option or a text"},
		{`{"cmd":"answer","prompt":"Q3","option":"A","text":"and this"}`, Command{}, "either an option or a text"},
		{`{"cmd":"answer","prompt":"Q3","option":"F"}`, Command{}, `option "F" is not A to E`},
		{`{"cmd":"answer","prompt":"Q3","option":"AB"}`, Command{}, "is not A to E"},
		{`{"cmd":"answer","prompt":"Q3","text":"` + strings.Repeat("x", 4001) + `"}`, Command{}, "longer than 4000 bytes"},
		{`{"cmd":"answer","prompt":"Q3","option":"A","proposal":3}`, Command{}, "answer takes only prompt"},
		{`{"cmd":"answer","prompt":"Q3","option":"A","issue":1}`, Command{}, "answer takes only prompt"},
		{`{"cmd":"answer","prompt":"Q3","option":"A","sha":"5a0e000"}`, Command{}, "answer takes no sha"},
		{`{"cmd":"accept","proposal":3,"prompt":"Q3"}`, Command{}, "accept takes no prompt, option or text"},
		{`{"cmd":"retry","option":"A"}`, Command{}, "retry takes no prompt, option or text"},
		{`{"cmd":"skip","issue":1,"text":"why"}`, Command{}, "skip takes no prompt, option or text"},
		{`{"cmd":"use","default":true,"text":" "}`, Command{}, "use takes no prompt, option or text"},
		{`{"cmd":"revisit","decision":"D12-3"}`, Command{Cmd: "revisit", Decision: "D12-3"}, ""},
		{`{"cmd":"revisit","decision":" d12-p1 "}`, Command{Cmd: "revisit", Decision: "D12-P1"}, ""},
		{`{"cmd":"revisit","decision":"D12-3","text":"  use gRPC  "}`, Command{Cmd: "revisit", Decision: "D12-3", Text: "use gRPC"}, ""},
		{`{"cmd":"revisit","decision":"D12-3","text":"   "}`, Command{Cmd: "revisit", Decision: "D12-3"}, ""},
		{`{"cmd":"revisit"}`, Command{}, "revisit needs a decision"},
		{`{"cmd":"revisit","decision":"D12"}`, Command{}, "revisit needs a decision"},
		{`{"cmd":"revisit","decision":"P3"}`, Command{}, "revisit needs a decision"},
		{`{"cmd":"revisit","decision":"D12-3 and more"}`, Command{}, "revisit needs a decision"},
		{`{"cmd":"revisit","text":"use gRPC"}`, Command{}, "revisit needs a decision"},
		{`{"cmd":"revisit","decision":"D12-3","text":"` + strings.Repeat("x", 4001) + `"}`, Command{}, "longer than 4000 bytes"},
		{`{"cmd":"revisit","decision":"D12-3","prompt":"Q1"}`, Command{}, "revisit takes only decision and text"},
		{`{"cmd":"revisit","decision":"D12-3","option":"A"}`, Command{}, "revisit takes only decision and text"},
		{`{"cmd":"revisit","decision":"D12-3","issue":12}`, Command{}, "revisit takes only decision and text"},
		{`{"cmd":"revisit","decision":"D12-3","sha":"5a0e000"}`, Command{}, "revisit takes no sha"},
		{`{"cmd":"revisit","decision":"D12-3","usd":"4"}`, Command{}, "revisit takes no usd"},
		{`{"cmd":"answer","prompt":"Q3","option":"A","decision":"D12-3"}`, Command{}, "answer takes no decision"},
		{`{"cmd":"retry","decision":"D12-3"}`, Command{}, "retry takes no decision"},
		{`{"cmd":"draft","followUps":[3,1,3]}`, Command{Cmd: "draft", FollowUps: []int{1, 3}}, ""},
		{`{"cmd":"Draft","followUps":[9]}`, Command{Cmd: "draft", FollowUps: []int{9}}, ""},
		{`{"cmd":"draft"}`, Command{}, "draft needs followUps"},
		{`{"cmd":"draft","followUps":[]}`, Command{}, "draft needs followUps"},
		{`{"cmd":"draft","followUps":[0]}`, Command{}, "follow-up 0 is not 1 to 9"},
		{`{"cmd":"draft","followUps":[1,10]}`, Command{}, "follow-up 10 is not 1 to 9"},
		{`{"cmd":"draft","followUps":[-1]}`, Command{}, "is not 1 to 9"},
		{`{"cmd":"draft","followUps":["1"]}`, Command{}, "invalid command"},
		{`{"cmd":"draft","followUps":[1],"issue":3}`, Command{}, "draft takes only followUps"},
		{`{"cmd":"draft","followUps":[1],"text":"x"}`, Command{}, "draft takes no prompt, option or text"},
		{`{"cmd":"draft","followUps":[1],"usd":"4"}`, Command{}, "draft takes no usd"},
		{`{"cmd":"retry","followUps":[1]}`, Command{}, "retry takes no followUps"},
		{`{"cmd":"retry","followUps":[]}`, Command{}, "retry takes no followUps"},
		{`{"cmd":"take","issues":[350,421]}`, Command{Cmd: "take", Issues: []int64{350, 421}}, ""},
		{`{"cmd":"Take","issues":[421,350,421]}`, Command{Cmd: "take", Issues: []int64{421, 350}}, ""},
		{`{"cmd":"take","issues":[1,2,3,4,5,6,7,8,9,10,11,12,13,14,15,16,17,18,19,20]}`,
			Command{Cmd: "take", Issues: []int64{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16, 17, 18, 19, 20}}, ""},
		{`{"cmd":"take","issues":[1,2,3,4,5,6,7,8,9,10,11,12,13,14,15,16,17,18,19,20,21]}`, Command{}, "take needs 1 to 20 issues"},
		{`{"cmd":"take"}`, Command{}, "take needs 1 to 20 issues"},
		{`{"cmd":"take","issues":[]}`, Command{}, "take needs 1 to 20 issues"},
		{`{"cmd":"take","issues":[3,0]}`, Command{}, "0 is not an issue > 0"},
		{`{"cmd":"take","issues":[3,-1]}`, Command{}, "-1 is not an issue > 0"},
		{`{"cmd":"take","issues":[3],"issue":4}`, Command{}, "take takes only issues"},
		{`{"cmd":"take","issues":[3],"sha":"5a0e000"}`, Command{}, "take takes no sha"},
		{`{"cmd":"skip","issue":3,"issues":[3]}`, Command{}, "skip takes no issues"},
		{`{"cmd":"drop","issue":46}`, Command{Cmd: "drop", Issue: 46}, ""},
		{`{"cmd":"drop"}`, Command{}, "drop needs issue > 0"},
		{`{"cmd":"drop","issue":46,"proposal":1}`, Command{}, "drop takes only issue"},
		{`{"cmd":"drop","issues":[46]}`, Command{}, "drop takes no issues"},
		{`{"cmd":"rebase","issue":46}`, Command{Cmd: "rebase", Issue: 46}, ""},
		{`{"cmd":"mergeBase","issue":46}`, Command{Cmd: "mergebase", Issue: 46}, ""},
		{`{"cmd":"mergebase"}`, Command{}, "mergebase needs issue > 0"},
		{`{"cmd":"retryJobs","issue":912}`, Command{Cmd: "retryjobs", Issue: 912}, ""},
		{`{"cmd":"retryjobs"}`, Command{}, "retryjobs needs issue > 0"},
		{`{"cmd":"unskip","issue":12}`, Command{Cmd: "unskip", Issue: 12}, ""},
		{`{"cmd":"unskip"}`, Command{}, "unskip needs issue > 0"},
		{`{"cmd":"startAnyway","issue":14}`, Command{Cmd: "startanyway", Issue: 14}, ""},
		{`{"cmd":"startAnyway","issue":14,"proposal":1}`, Command{}, "startanyway takes only issue"},
	} {
		got, err := Parse(tc.body)
		if tc.wantErr != "" {
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Errorf("%s: err = %v, want it to mention %q", tc.body, err, tc.wantErr)
			}
			continue
		}
		if err != nil {
			t.Errorf("%s: %v", tc.body, err)
			continue
		}
		if !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s: got %+v, want %+v", tc.body, got, tc.want)
		}
	}
}

func TestImplementOnlyAndRouting(t *testing.T) {
	for _, cmd := range []string{"retry", "review", "use", "effort", "budget"} {
		c := Command{Cmd: cmd}
		if cmd == "use" {
			c.Engine, c.Model = "claude", "opus"
		}
		if cmd == "effort" {
			c.Effort = "high"
		}
		if !c.ImplementOnly() {
			t.Errorf("%s should be ImplementOnly", cmd)
		}
		if c.Autopilot() || c.ProposalOnly() {
			t.Errorf("%s should not be Autopilot or ProposalOnly", cmd)
		}
	}
	for _, cmd := range []string{"pause", "resume", "skip", "merge", "start", "unstart", "endmilestone", "parallel", "move", "retryjobs", "unskip", "startanyway"} {
		c := Command{Cmd: cmd}
		if !c.Autopilot() || c.ImplementOnly() || c.ProposalOnly() {
			t.Errorf("%s should be Autopilot only", cmd)
		}
	}
	for _, cmd := range []string{"accept", "reject"} {
		c := Command{Cmd: cmd}
		if !c.ProposalOnly() || c.ImplementOnly() || c.Autopilot() {
			t.Errorf("%s should be ProposalOnly only", cmd)
		}
	}
	for _, cmd := range []string{"pause", "resume", "skip", "accept", "reject", "answer"} {
		if (Command{Cmd: cmd}).ImplementOnly() {
			t.Errorf("%s should not be ImplementOnly", cmd)
		}
	}
	for _, cmd := range []string{"answer", "done", "reopen"} {
		if c := (Command{Cmd: cmd}); !c.PromptCmd() || c.ProposalOnly() || c.Autopilot() {
			t.Errorf("%s should be PromptCmd only", cmd)
		}
	}
	if (Command{Cmd: "skip"}).PromptCmd() {
		t.Error("skip is no PromptCmd")
	}
	for _, cmd := range []string{"retry", "use", "pause", "merge", "accept", "reject", "revisit"} {
		if (Command{Cmd: cmd}).PromptCmd() {
			t.Errorf("%s should not be PromptCmd", cmd)
		}
	}
	if c := (Command{Cmd: "revisit"}); !c.RevisitCmd() || c.ImplementOnly() || c.Autopilot() || c.ProposalOnly() {
		t.Error("revisit should be RevisitCmd only")
	}
	for _, cmd := range []string{"answer", "retry", "skip", "accept"} {
		if (Command{Cmd: cmd}).RevisitCmd() {
			t.Errorf("%s should not be RevisitCmd", cmd)
		}
	}

	if c := (Command{Cmd: "draft"}); !c.DraftCmd() || c.ImplementOnly() || c.Autopilot() || c.ProposalOnly() || c.PromptCmd() || c.RevisitCmd() {
		t.Error("draft should be DraftCmd only")
	}
	for _, cmd := range []string{"answer", "revisit", "accept", "retry"} {
		if (Command{Cmd: cmd}).DraftCmd() {
			t.Errorf("%s should not be DraftCmd", cmd)
		}
	}

	if c := (Command{Cmd: "restart"}); !c.RestartCmd() || c.ImplementOnly() || c.Autopilot() || c.ProposalOnly() || c.PromptCmd() || c.RevisitCmd() || c.DraftCmd() {
		t.Error("restart should be RestartCmd only")
	}
	for _, cmd := range []string{"retry", "pause", "accept", "draft"} {
		if (Command{Cmd: cmd}).RestartCmd() {
			t.Errorf("%s should not be RestartCmd", cmd)
		}
	}

	for _, cmd := range []string{"take", "drop", "rebase", "mergebase"} {
		if c := (Command{Cmd: cmd}); !c.Queue() || c.ImplementOnly() || c.Autopilot() || c.ProposalOnly() || c.PromptCmd() || c.RestartCmd() {
			t.Errorf("%s should be Queue only", cmd)
		}
	}
	for _, cmd := range []string{"pause", "resume", "merge", "retryjobs"} {
		if c := (Command{Cmd: cmd}); !c.Queue() || !c.Autopilot() {
			t.Errorf("%s should be Queue and Autopilot", cmd)
		}
	}
	for _, cmd := range []string{"skip", "move", "parallel", "endmilestone", "restart"} {
		if (Command{Cmd: cmd}).Queue() {
			t.Errorf("%s should not be Queue", cmd)
		}
	}
	if c := (Command{Cmd: "renovate"}); !c.DependenciesCmd() || c.Queue() || c.ImplementOnly() || c.Autopilot() || c.ProposalOnly() || c.PromptCmd() || c.RevisitCmd() || c.DraftCmd() || c.RestartCmd() {
		t.Error("renovate should be DependenciesCmd only")
	}
	if c := (Command{Cmd: "lessons"}); !c.LessonsCmd() || c.DependenciesCmd() || c.Queue() || c.ImplementOnly() || c.Autopilot() || c.ProposalOnly() || c.PromptCmd() || c.RevisitCmd() || c.DraftCmd() || c.RestartCmd() {
		t.Error("lessons should be LessonsCmd only")
	}
	for _, cmd := range []string{"take", "pause", "restart"} {
		if (Command{Cmd: cmd}).DependenciesCmd() {
			t.Errorf("%s should not be DependenciesCmd", cmd)
		}
	}

	r, ok := (Command{Cmd: "use", Default: true}).Routing()
	if !ok || r.Verb != "use" || !slices.Equal(r.Args, []string{"default"}) || !r.Only {
		t.Fatalf("use default: %+v %v", r, ok)
	}
	r, ok = (Command{Cmd: "use", Engine: "claude", Model: "opus", Effort: "high"}).Routing()
	if !ok || !slices.Equal(r.Args, []string{"claude", "opus", "high"}) {
		t.Fatalf("use model: %+v %v", r, ok)
	}
	r, ok = (Command{Cmd: "effort", Effort: "default"}).Routing()
	if !ok || r.Verb != "effort" || !slices.Equal(r.Args, []string{"default"}) || !r.Only {
		t.Fatalf("effort: %+v %v", r, ok)
	}
	r, ok = (Command{Cmd: "budget", USD: "40"}).Routing()
	if !ok || r.Verb != "budget" || !slices.Equal(r.Args, []string{"40"}) || !r.Only {
		t.Fatalf("budget: %+v %v", r, ok)
	}
	if _, ok := (Command{Cmd: "retry"}).Routing(); ok {
		t.Fatal("retry is not routing")
	}
}
