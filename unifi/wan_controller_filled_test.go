package unifi

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

// wanAttrs decodes a unifi_wan value into its top-level attributes.
func (p *wanProtocol) wanAttrs(t *testing.T, dv *tfprotov6.DynamicValue) map[string]tftypes.Value {
	t.Helper()
	value, err := dv.Unmarshal(p.typ)
	if err != nil {
		t.Fatalf("decode unifi_wan: %v", err)
	}
	var attrs map[string]tftypes.Value
	if err := value.As(&attrs); err != nil {
		t.Fatalf("unifi_wan is not an object: %v", err)
	}
	return attrs
}

// proposedFrom is what core proposes for config against prior: every
// attribute config leaves null keeps prior's value, the rest take config's.
func (p *wanProtocol) proposedFrom(t *testing.T, prior, config *tfprotov6.DynamicValue) *tfprotov6.DynamicValue {
	t.Helper()
	merged := p.wanAttrs(t, prior)
	for name, v := range p.wanAttrs(t, config) {
		if !v.IsNull() {
			merged[name] = v
		}
	}
	dv, err := tfprotov6.NewDynamicValue(p.typ, tftypes.NewValue(p.typ, merged))
	if err != nil {
		t.Fatalf("encode the proposed state: %v", err)
	}
	return &dv
}

func (p *wanProtocol) planUpdate(t *testing.T, prior wanStored, config *tfprotov6.DynamicValue) *tfprotov6.PlanResourceChangeResponse {
	t.Helper()
	plan, err := p.server.PlanResourceChange(context.Background(), &tfprotov6.PlanResourceChangeRequest{
		TypeName:         "unifi_wan",
		PriorState:       prior.state,
		ProposedNewState: p.proposedFrom(t, prior.state, config),
		Config:           config,
		PriorPrivate:     prior.private,
		PriorIdentity:    prior.identity,
	})
	if err != nil {
		t.Fatalf("PlanResourceChange: %v", err)
	}
	requireNoProtoErrors(t, "PlanResourceChange", plan.Diagnostics)
	return plan
}

func wanUpdateConfig(t *testing.T, p *wanProtocol, enabled bool) *tfprotov6.DynamicValue {
	t.Helper()
	return protoObject(t, p.typ, map[string]tftypes.Value{
		"name":         tftypes.NewValue(tftypes.String, "Internet 2"),
		"type":         tftypes.NewValue(tftypes.String, "dhcp"),
		"networkgroup": tftypes.NewValue(tftypes.String, "WAN2"),
		"enabled":      tftypes.NewValue(tftypes.Bool, enabled),
	})
}

// createdWANWithoutPreference creates a WAN the controller stores with no
// ipv6_setting_preference, so state holds it null, and arms the controller
// to fill it on the next write, as Network 11.0.104 did.
func createdWANWithoutPreference(t *testing.T) (*wanProtocol, wanStored) {
	t.Helper()
	controller := newWANController()
	p := newWANProtocol(t, controller.serve(t))
	stored := p.read(t, p.apply(t, wanStored{}, wanUpdateConfig(t, p, true)))
	if v := p.wanAttrs(t, stored.state)["ipv6_setting_preference"]; !v.IsNull() {
		t.Fatalf("precondition: ipv6_setting_preference = %v after create, want null", v)
	}
	controller.fillOnUpdate = map[string]any{"ipv6_setting_preference": "manual"}
	return p, stored
}

// TestWANUpdateAcceptsAControllerFilledPreference reproduces the failure seen
// on a Network 11.0.104 controller: updating a WAN whose state holds
// ipv6_setting_preference null, with the configuration leaving it unset, got
// "was null, but now cty.StringVal(\"manual\")" because the plan promised null
// and the controller filled the value on write.
func TestWANUpdateAcceptsAControllerFilledPreference(t *testing.T) {
	p, stored := createdWANWithoutPreference(t)
	config := wanUpdateConfig(t, p, false)

	plan := p.planUpdate(t, stored, config)
	planned := p.wanAttrs(t, plan.PlannedState)["ipv6_setting_preference"]
	if planned.IsKnown() {
		t.Fatalf("planned ipv6_setting_preference = %v, want unknown: the controller fills it on write, "+
			"so a known plan value fails the apply as an inconsistent result", planned)
	}

	applied, err := p.server.ApplyResourceChange(context.Background(), &tfprotov6.ApplyResourceChangeRequest{
		TypeName:        "unifi_wan",
		PriorState:      stored.state,
		PlannedState:    plan.PlannedState,
		Config:          config,
		PlannedPrivate:  plan.PlannedPrivate,
		PlannedIdentity: plan.PlannedIdentity,
	})
	if err != nil {
		t.Fatalf("ApplyResourceChange: %v", err)
	}
	requireNoProtoErrors(t, "ApplyResourceChange", applied.Diagnostics)
	var got string
	if err := p.wanAttrs(t, applied.NewState)["ipv6_setting_preference"].As(&got); err != nil || got != "manual" {
		t.Errorf("applied ipv6_setting_preference = %q (%v), want the controller's \"manual\"", got, err)
	}
}

// TestWANNoChangePlanKeepsANullPreference pins the no-op case: with nothing
// configured to change, a null prior value must still plan as null, so the
// switch to UseNonNullStateForUnknown cannot create a diff where nothing
// changed.
func TestWANNoChangePlanKeepsANullPreference(t *testing.T) {
	p, stored := createdWANWithoutPreference(t)

	plan := p.planUpdate(t, stored, wanUpdateConfig(t, p, true))
	planned, err := plan.PlannedState.Unmarshal(p.typ)
	if err != nil {
		t.Fatalf("decode the plan: %v", err)
	}
	prior, err := stored.state.Unmarshal(p.typ)
	if err != nil {
		t.Fatalf("decode the prior state: %v", err)
	}
	if !planned.Equal(prior) {
		diffs, _ := prior.Diff(planned)
		for _, d := range diffs {
			t.Errorf("no-change plan differs from prior state at %s: %v -> %v", d.Path, d.Value1, d.Value2)
		}
	}
	if v := p.wanAttrs(t, plan.PlannedState)["ipv6_setting_preference"]; !v.IsNull() {
		t.Errorf("planned ipv6_setting_preference = %v, want null", v)
	}
}
