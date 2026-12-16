package version

import "context"

// Target is one registered Multica instance to gate during Hub startup.
type Target struct {
	InstanceID string
	Name       string
	DB         DBConfig
}

// Outcome is the version gate result for one startup target.
type Outcome struct {
	Target Target
	Result Result
	Err    error
}

// CheckAll checks every target independently so one rejected instance does not
// hide the state of the others. Outcomes preserve the input order.
func CheckAll(ctx context.Context, targets []Target) []Outcome {
	outcomes := make([]Outcome, len(targets))
	for i, target := range targets {
		res, err := CheckDB(ctx, target.DB)
		outcomes[i] = Outcome{Target: target, Result: res, Err: err}
	}
	return outcomes
}
