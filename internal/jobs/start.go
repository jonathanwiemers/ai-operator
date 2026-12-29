package jobs

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"net/http"
	"reflect"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
)

// mcpTokenKey is the key of a job's Secret that holds the MCP token.
const mcpTokenKey = "token"

// errLeftover is a job or Secret of the same name that is on its way out.
var errLeftover = errors.New("an earlier job with this key, or its Secret, is still being deleted")

// jobView is a job as the app sees it. Unknown values are left out, above all
// the cost: a missing cost is not 0.
type jobView struct {
	ID         string        `json:"id"`
	Phase      aiv1.JobPhase `json:"phase"`
	Message    string        `json:"message,omitempty"`
	CostUSD    string        `json:"costUSD,omitempty"`
	StartedAt  *metav1.Time  `json:"startedAt,omitempty"`
	FinishedAt *metav1.Time  `json:"finishedAt,omitempty"`
}

func viewOf(job *aiv1.AgentJob) jobView {
	st := job.Status
	if st.Phase == "" {
		st.Phase = aiv1.JobPhasePending
	}
	return jobView{ID: job.Name, Phase: st.Phase, Message: st.Message, CostUSD: st.CostUSD, StartedAt: st.StartedAt, FinishedAt: st.FinishedAt}
}

// jobID names the job of a client's idempotency key, so that Kubernetes
// refuses a second one. It holds no text of the request.
func jobID(clientName, key string) string {
	sum := sha256.Sum256([]byte(clientName + "\x00" + key))
	return clientName + "-" + hex.EncodeToString(sum[:])[:32]
}

// start answers a request to start a job.
func (a *API) start(w http.ResponseWriter, r *http.Request, c Client) reply {
	ctx := r.Context()
	key, req, err := parseStart(w, r)
	if err == nil {
		err = req.checkLimits(c)
	}
	if err != nil {
		return a.failure(err, c, "")
	}
	id := jobID(c.Name, key)
	var project aiv1.AgentProject
	if err := a.Client.Get(ctx, types.NamespacedName{Namespace: c.Project.Namespace, Name: c.Project.Name}, &project); err != nil {
		return a.failure(err, c, id)
	}
	if _, err := project.Spec.WithDefaults().JobModel(req.Model); err != nil {
		return a.failure(overLimit("%s", err.Error()), c, id)
	}
	job := &aiv1.AgentJob{
		ObjectMeta: metav1.ObjectMeta{Namespace: c.Project.Namespace, Name: id, Labels: map[string]string{aiv1.LabelJobClient: c.Name}},
		Spec: aiv1.AgentJobSpec{
			ProjectRef: c.Project.Name, Client: c.Name, Prompt: req.Prompt, Model: req.Model,
			TimeoutSeconds: req.TimeoutSeconds, MaxCostUSD: req.MaxCostUSD,
			MCP: aiv1.JobMCPServer{Name: req.MCP.Name, URL: aiv1.JobURL(req.MCP.URL), TokenSecretRef: corev1.SecretKeySelector{
				LocalObjectReference: corev1.LocalObjectReference{Name: id}, Key: mcpTokenKey}},
			WebSearch:   req.WebSearch,
			CallbackURL: aiv1.JobURL(req.CallbackURL),
			Title:       req.Title,
			Link:        aiv1.JobURL(req.Link),
		},
	}
	job, created, err := a.ensureJob(ctx, job)
	if err == nil {
		err = a.ensureSecret(ctx, job, req.MCP.Token)
	}
	if err != nil {
		return a.failure(err, c, id)
	}
	status := http.StatusOK
	if created {
		status = http.StatusCreated
	}
	return reply{status: status, body: viewOf(job), job: id}
}

// ensureJob creates the job, or returns the one an earlier or parallel
// request with the same key created if it has the same spec.
func (a *API) ensureJob(ctx context.Context, want *aiv1.AgentJob) (job *aiv1.AgentJob, created bool, err error) {
	job = want.DeepCopy()
	if err := a.Client.Create(ctx, job); !apierrors.IsAlreadyExists(err) {
		return job, err == nil, err
	}
	job = &aiv1.AgentJob{}
	err = a.Reader.Get(ctx, types.NamespacedName{Namespace: want.Namespace, Name: want.Name}, job)
	switch {
	case apierrors.IsNotFound(err) || err == nil && !job.DeletionTimestamp.IsZero():
		return nil, false, errLeftover
	case err != nil:
		return nil, false, err
	case !reflect.DeepEqual(job.Spec, want.Spec):
		return nil, false, errKeyReused
	}
	return job, false, nil
}

// ensureSecret creates the job's Secret with the MCP token, or compares the
// token with the Secret that is there. Every request does this, so a repeat
// heals a job whose first request died before the Secret.
func (a *API) ensureSecret(ctx context.Context, job *aiv1.AgentJob, token string) error {
	secret := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{Namespace: job.Namespace, Name: job.Name,
			Labels: map[string]string{aiv1.LabelJob: job.Name, aiv1.LabelJobClient: job.Spec.Client}},
		Data: map[string][]byte{mcpTokenKey: []byte(token)},
	}
	if err := controllerutil.SetControllerReference(job, secret, a.Client.Scheme()); err != nil {
		return err
	}
	if err := a.Client.Create(ctx, secret); !apierrors.IsAlreadyExists(err) {
		return err
	}
	var found corev1.Secret
	err := a.Reader.Get(ctx, types.NamespacedName{Namespace: job.Namespace, Name: job.Name}, &found)
	switch {
	case apierrors.IsNotFound(err) || err == nil && !metav1.IsControlledBy(&found, job):
		// The Secret of a deleted job with the same key: Kubernetes removes it
		// soon, and with it the token this job would have relied on.
		return errLeftover
	case err != nil:
		return err
	case subtle.ConstantTimeCompare(found.Data[mcpTokenKey], []byte(token)) != 1:
		return errKeyReused
	}
	return nil
}

// errKeyReused is a repeated key with another request.
var errKeyReused = &requestError{http.StatusConflict, "this Idempotency-Key was used for another request"}

// failure is the answer to a request that failed with err. Only the
// messages of requestError reach the app; other errors are logged.
func (a *API) failure(err error, c Client, id string) reply {
	var wrong *requestError
	if errors.As(err, &wrong) {
		rep := refusal(wrong.status, wrong.message)
		rep.job = id
		return rep
	}
	rep := refusal(http.StatusInternalServerError, "internal error")
	if errors.Is(err, errLeftover) || errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) ||
		apierrors.IsServiceUnavailable(err) || apierrors.IsTooManyRequests(err) || apierrors.IsTimeout(err) || apierrors.IsServerTimeout(err) {
		rep = refusal(http.StatusServiceUnavailable, "the request could not be completed right now, try again")
	}
	rep.job = id
	if apierrors.IsInvalid(err) {
		// The text of such an error may quote the prompt.
		err = errors.New("the object was refused as invalid")
	}
	a.Log.Error(err, "Job API request failed", "client", c.Name, "job", id)
	return rep
}
