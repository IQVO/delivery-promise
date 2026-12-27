package policy

import "github.com/claudioed/delivery-promise/internal/domain/shared"

// The values of the disruptions field (ADR 0038). Off is the default and is
// held as the empty string, so a policy without it persists as before.
const (
	DisruptionsOff   = "off"
	DisruptionsApply = "apply"
)

func validateDisruptions(v string) error {
	if v != "" && v != DisruptionsOff && v != DisruptionsApply {
		return shared.Invalid("disruptions must be %s or %s", DisruptionsOff, DisruptionsApply)
	}
	return nil
}

// disruptionsOf normalises a validated value: only "apply" is kept.
func disruptionsOf(v string) string {
	if v == DisruptionsApply {
		return v
	}
	return ""
}

// AppliesDisruptions reports whether declared disruptions delay quotes and
// flag promises under this policy (ADR 0038). The read model is fed either way.
func (p *Policy) AppliesDisruptions() bool { return p.disruptions == DisruptionsApply }
