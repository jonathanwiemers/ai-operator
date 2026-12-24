package jobs

import (
	"context"
	"net/http"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/apimachinery/pkg/util/validation"
	"sigs.k8s.io/controller-runtime/pkg/client"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
)

// errNoJob is an ID that names no job of the client. It does not say whether
// another client has a job with this ID.
var errNoJob = &requestError{http.StatusNotFound, "not found"}

// read answers a request for the job id as it is now.
func (a *API) read(ctx context.Context, c Client, id string) reply {
	job, err := a.jobOf(ctx, c, id)
	if err != nil {
		return a.failure(err, c, "")
	}
	return reply{status: http.StatusOK, body: viewOf(job), job: job.Name}
}

// cancel asks the controller to cancel the job id and answers with the job as
// it is now: its phase changes once its pod is told to stop. A job that has
// ended or is being cancelled already stays as it is.
func (a *API) cancel(ctx context.Context, c Client, id string) reply {
	job, err := a.jobOf(ctx, c, id)
	if err != nil {
		return a.failure(err, c, "")
	}
	if !job.Finished() && job.Annotations[aiv1.AnnotationJobCancel] != "true" {
		orig := job.DeepCopy()
		if job.Annotations == nil {
			job.Annotations = map[string]string{}
		}
		job.Annotations[aiv1.AnnotationJobCancel] = "true"
		if err := a.Client.Patch(ctx, job, client.MergeFrom(orig)); apierrors.IsNotFound(err) {
			return a.failure(errNoJob, c, "")
		} else if err != nil {
			return a.failure(err, c, orig.Name)
		}
	}
	return reply{status: http.StatusOK, body: viewOf(job), job: job.Name}
}

// jobOf returns the job id of the client c, or errNoJob. A job belongs to the
// client named in its spec, whichever token started it.
func (a *API) jobOf(ctx context.Context, c Client, id string) (*aiv1.AgentJob, error) {
	if len(validation.IsDNS1123Subdomain(id)) > 0 {
		return nil, errNoJob
	}
	var job aiv1.AgentJob
	err := a.Reader.Get(ctx, types.NamespacedName{Namespace: c.Project.Namespace, Name: id}, &job)
	switch {
	case apierrors.IsNotFound(err) || err == nil && !c.owns(&job):
		return nil, errNoJob
	case err != nil:
		return nil, err
	}
	return &job, nil
}
