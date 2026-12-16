package ui

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/go-logr/logr"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
)

func TestLoadObject(t *testing.T) {
	scheme := runtime.NewScheme()
	if err := aiv1.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	project := &aiv1.AgentProject{ObjectMeta: metav1.ObjectMeta{Namespace: "team-a", Name: "shop"}}
	research := &aiv1.AgentResearch{ObjectMeta: metav1.ObjectMeta{Namespace: "agents", Name: "news"}}
	allow := func(Principal, string, string) bool { return true }
	deny := func(Principal, string, string) bool { return false }
	boom := errors.New("get failed")

	type kind int
	const (
		kindProject kind = iota
		kindResearch
	)
	cases := []struct {
		name       string
		kind       kind
		objs       []client.Object
		getErr     error
		can        func(Principal, string, string) bool
		ns, obj    string
		wantOK     bool
		wantStatus int // 0 when wantOK
	}{
		{"project denied", kindProject, []client.Object{project}, nil, deny, "team-a", "shop", false, http.StatusNotFound},
		{"project missing", kindProject, nil, nil, allow, "team-a", "missing", false, http.StatusNotFound},
		{"project read error", kindProject, []client.Object{project}, boom, allow, "team-a", "shop", false, http.StatusInternalServerError},
		{"project found", kindProject, []client.Object{project}, nil, allow, "team-a", "shop", true, 0},
		{"research denied", kindResearch, []client.Object{research}, nil, deny, "agents", "news", false, http.StatusNotFound},
		{"research missing", kindResearch, nil, nil, allow, "agents", "missing", false, http.StatusNotFound},
		{"research read error", kindResearch, []client.Object{research}, boom, allow, "agents", "news", false, http.StatusInternalServerError},
		{"research found", kindResearch, []client.Object{research}, nil, allow, "agents", "news", true, 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			base := fake.NewClientBuilder().WithScheme(scheme).WithObjects(tc.objs...).Build()
			reader := client.Client(base)
			if tc.getErr != nil {
				reader = interceptor.NewClient(base, interceptor.Funcs{
					Get: func(ctx context.Context, c client.WithWatch, key client.ObjectKey, obj client.Object, opts ...client.GetOption) error {
						return tc.getErr
					},
				})
			}
			s := &Server{reader: reader, log: logr.Discard()}
			r := httptest.NewRequest(http.MethodGet, "/", nil)
			r.SetPathValue("namespace", tc.ns)
			r.SetPathValue("name", tc.obj)
			rec := httptest.NewRecorder()

			var ok bool
			switch tc.kind {
			case kindProject:
				var ap *aiv1.AgentProject
				ap, ok = loadObject[aiv1.AgentProject](s, rec, r, tc.can)
				if ok && (ap.Namespace != tc.ns || ap.Name != tc.obj) {
					t.Errorf("project = %s/%s, want %s/%s", ap.Namespace, ap.Name, tc.ns, tc.obj)
				}
			case kindResearch:
				var ar *aiv1.AgentResearch
				ar, ok = loadObject[aiv1.AgentResearch](s, rec, r, tc.can)
				if ok && (ar.Namespace != tc.ns || ar.Name != tc.obj) {
					t.Errorf("research = %s/%s, want %s/%s", ar.Namespace, ar.Name, tc.ns, tc.obj)
				}
			}
			if ok != tc.wantOK {
				t.Fatalf("ok = %v, want %v", ok, tc.wantOK)
			}
			if tc.wantOK {
				if rec.Body.Len() != 0 {
					t.Errorf("found path wrote body %q", rec.Body.String())
				}
				return
			}
			if rec.Code != tc.wantStatus {
				t.Errorf("status %d, want %d", rec.Code, tc.wantStatus)
			}
		})
	}
}
