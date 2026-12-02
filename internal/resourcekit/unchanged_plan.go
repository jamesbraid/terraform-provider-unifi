package resourcekit

import (
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

// KeepPriorWhenUnchanged plans the prior state for a resource nothing
// changed. Terraform core proposes null for an unset Optional+Computed
// nested attribute whose prior value holds a non-Computed child, and the
// framework then marks every Computed attribute null in configuration
// unknown, before any modifier runs. The block's own modifier restores it,
// but each attribute the controller left null stays unknown, and the plan
// reports an update with nothing to write.
//
// A plan is unchanged when every place it differs from the prior state is an
// unknown value and the configuration is wholly known. A configuration
// value that is still unknown is a real change waiting on another resource.
//
// Call it last in ModifyPlan, deferred, so it sees the final plan.
func KeepPriorWhenUnchanged(req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if req.State.Raw.IsNull() || resp.Plan.Raw.IsNull() || resp.Diagnostics.HasError() {
		return
	}
	if !req.Config.Raw.IsFullyKnown() || resp.Plan.Raw.Equal(req.State.Raw) {
		return
	}
	if onlyUnknownsDiffer(req.State.Raw, resp.Plan.Raw) {
		resp.Plan.Raw = req.State.Raw.Copy()
	}
}

// onlyUnknownsDiffer reports whether planned equals prior everywhere
// planned is known.
func onlyUnknownsDiffer(prior, planned tftypes.Value) bool {
	if !planned.IsKnown() {
		return true
	}
	if !prior.IsKnown() || prior.IsNull() != planned.IsNull() {
		return false
	}
	if prior.IsNull() {
		return true
	}
	switch {
	case planned.Type().Is(tftypes.Object{}), planned.Type().Is(tftypes.Map{}):
		var p, n map[string]tftypes.Value
		if prior.As(&p) != nil || planned.As(&n) != nil || len(p) != len(n) {
			return false
		}
		for k, nv := range n {
			pv, ok := p[k]
			if !ok || !onlyUnknownsDiffer(pv, nv) {
				return false
			}
		}
		return true
	case planned.Type().Is(tftypes.List{}), planned.Type().Is(tftypes.Tuple{}):
		var p, n []tftypes.Value
		if prior.As(&p) != nil || planned.As(&n) != nil || len(p) != len(n) {
			return false
		}
		for i := range n {
			if !onlyUnknownsDiffer(p[i], n[i]) {
				return false
			}
		}
		return true
	default:
		// A set's elements have no correspondence once one is partly
		// unknown, so only an equal set counts, as for every primitive.
		return prior.Equal(planned)
	}
}
