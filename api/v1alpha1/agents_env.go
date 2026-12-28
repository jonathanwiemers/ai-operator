package v1alpha1

import (
	"strconv"

	corev1 "k8s.io/api/core/v1"
)

// EnvRedactRefs names the variable that lists, comma separated, the
// references of spec.agents.env whose values a pilot's runner container holds
// to redact them: the value of the first is in EnvRedactValue(0).
const EnvRedactRefs = "AI_PILOT_REDACT_REFS"

// EnvRedactValue names the variable with the value of reference i. SECRET in
// the name makes the runner redact it from its own log too.
func EnvRedactValue(i int) string { return "AI_PILOT_REDACT_SECRET_" + strconv.Itoa(i) }

// EnvRef identifies the Secret or ConfigMap key e takes its value from, as
// "secret/<name>/<key>"; empty for any other variable.
func EnvRef(e corev1.EnvVar) string {
	switch {
	case e.ValueFrom == nil:
		return ""
	case e.ValueFrom.SecretKeyRef != nil:
		return "secret/" + e.ValueFrom.SecretKeyRef.Name + "/" + e.ValueFrom.SecretKeyRef.Key
	case e.ValueFrom.ConfigMapKeyRef != nil:
		return "configmap/" + e.ValueFrom.ConfigMapKeyRef.Name + "/" + e.ValueFrom.ConfigMapKeyRef.Key
	}
	return ""
}
