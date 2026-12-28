package runner

import aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"

// dependencyAssessment is the agent's answer to the assessment of one
// Renovate merge request (dependencyAssessSchema). The booleans decide the
// verdict (dependencyVerdict); the texts are the three answers.
type dependencyAssessment struct {
	Sensible           bool             `json:"sensible"`
	Sense              string           `json:"sense"`
	CodeChange         bool             `json:"codeChange"`
	BehaviourMayChange bool             `json:"behaviourMayChange"`
	Behaviour          string           `json:"behaviour"`
	Feasibility        string           `json:"feasibility"`
	ExtraBumps         []aiv1.ExtraBump `json:"extraBumps"`
	EstimatedLines     int32            `json:"estimatedLines"`
}

// maxExtraBumps is how many other dependencies an update may move along
// before it is risky.
const maxExtraBumps = 3

// maxFixLines is the most production lines a fix may add to a dependency
// update; a bigger one is risky, and held when a run makes it.
const maxFixLines = 300

// dependencyVerdict applies the verdict rules in order.
func dependencyVerdict(a dependencyAssessment) aiv1.DependencyVerdict {
	switch {
	case !a.Sensible:
		return aiv1.VerdictNotSensible
	case a.BehaviourMayChange || a.EstimatedLines > maxFixLines || len(a.ExtraBumps) > maxExtraBumps:
		return aiv1.VerdictRisky
	case a.CodeChange || len(a.ExtraBumps) > 0:
		return aiv1.VerdictSameBehaviour
	}
	return aiv1.VerdictHarmless
}

const dependencyAssessSchema = `{
  "type": "object",
  "additionalProperties": false,
  "required": ["sensible", "sense", "codeChange", "behaviourMayChange", "behaviour", "feasibility", "extraBumps", "estimatedLines"],
  "properties": {
    "sensible": {"type": "boolean"},
    "sense": {"type": "string"},
    "codeChange": {"type": "boolean"},
    "behaviourMayChange": {"type": "boolean"},
    "behaviour": {"type": "string"},
    "feasibility": {"type": "string"},
    "extraBumps": {
      "type": "array",
      "items": {
        "type": "object",
        "additionalProperties": false,
        "required": ["name", "from", "to", "mr"],
        "properties": {
          "name": {"type": "string"},
          "from": {"type": "string"},
          "to": {"type": "string"},
          "mr": {"type": "integer"}
        }
      }
    },
    "estimatedLines": {"type": "integer", "minimum": 0}
  }
}`
