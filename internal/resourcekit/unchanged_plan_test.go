package resourcekit

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

func TestKeepPriorWhenUnchanged(t *testing.T) {
	s := schema.Schema{Attributes: map[string]schema.Attribute{
		"name":   schema.StringAttribute{Optional: true},
		"filled": schema.StringAttribute{Optional: true, Computed: true},
		"tags":   schema.SetAttribute{ElementType: types.StringType, Optional: true, Computed: true},
	}}
	typ := tftypes.Object{AttributeTypes: map[string]tftypes.Type{
		"name": tftypes.String, "filled": tftypes.String, "tags": tftypes.Set{ElementType: tftypes.String},
	}}
	str := func(v any) tftypes.Value { return tftypes.NewValue(tftypes.String, v) }
	tags := func(v any) tftypes.Value { return tftypes.NewValue(tftypes.Set{ElementType: tftypes.String}, v) }
	obj := func(name, filled, set tftypes.Value) tftypes.Value {
		return tftypes.NewValue(typ, map[string]tftypes.Value{"name": name, "filled": filled, "tags": set})
	}
	prior := obj(str("a"), str(nil), tags(nil))

	for _, tc := range []struct {
		name     string
		config   tftypes.Value
		planned  tftypes.Value
		wantKept bool
	}{
		{
			name:     "a null turned unknown on an unchanged resource",
			config:   obj(str("a"), str(nil), tags(nil)),
			planned:  obj(str("a"), str(tftypes.UnknownValue), tags(tftypes.UnknownValue)),
			wantKept: true,
		},
		{
			name:    "a configured change keeps the unknowns beside it",
			config:  obj(str("b"), str(nil), tags(nil)),
			planned: obj(str("b"), str(tftypes.UnknownValue), tags(nil)),
		},
		{
			// The configuration references another resource's value not
			// yet known: a real change, though the plan differs only by an
			// unknown.
			name:    "a configured value not yet known",
			config:  obj(str(tftypes.UnknownValue), str(nil), tags(nil)),
			planned: obj(str(tftypes.UnknownValue), str(nil), tags(nil)),
		},
		{
			name:    "a known value the plan changed",
			config:  obj(str("a"), str(nil), tags(nil)),
			planned: obj(str("a"), str("set"), tags(nil)),
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := resource.ModifyPlanRequest{
				Config: tfsdk.Config{Schema: s, Raw: tc.config},
				State:  tfsdk.State{Schema: s, Raw: prior},
				Plan:   tfsdk.Plan{Schema: s, Raw: tc.planned},
			}
			resp := &resource.ModifyPlanResponse{Plan: req.Plan}
			KeepPriorWhenUnchanged(req, resp)
			kept := resp.Plan.Raw.Equal(prior)
			if kept != tc.wantKept {
				t.Errorf("plan = %v, want prior kept = %t", resp.Plan.Raw, tc.wantKept)
			}
			if !kept && !resp.Plan.Raw.Equal(tc.planned) {
				t.Errorf("plan = %v, want it left as %v", resp.Plan.Raw, tc.planned)
			}
		})
	}
}
