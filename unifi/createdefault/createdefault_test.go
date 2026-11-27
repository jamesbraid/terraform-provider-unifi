package createdefault

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

var (
	empty  = tftypes.Object{AttributeTypes: map[string]tftypes.Type{}}
	absent = tftypes.NewValue(empty, nil)
	exists = tftypes.NewValue(empty, map[string]tftypes.Value{})
)

func TestBoolAppliesTheDefaultOnlyOnCreate(t *testing.T) {
	for name, testCase := range map[string]struct {
		state, plan   tftypes.Value
		config, prior types.Bool
		want          types.Bool
	}{
		// No prior state at all: the default.
		"create": {absent, exists, types.BoolNull(), types.BoolNull(), types.BoolValue(true)},
		// An import, the plan right after one, or an update that dropped the
		// attribute from config: the read value stands.
		"import or update keeps a false the controller holds": {
			exists, exists, types.BoolNull(), types.BoolValue(false), types.BoolValue(false),
		},
		// Prior state without a value for this attribute: stay unknown, so the
		// read after apply fills it instead of the plan asserting a value.
		"prior state, attribute null": {exists, exists, types.BoolNull(), types.BoolNull(), types.BoolUnknown()},
		// The configuration decides whenever it says anything.
		"configured false on create": {absent, exists, types.BoolValue(false), types.BoolNull(), types.BoolUnknown()},
		// A destroy plan is left alone.
		"destroy": {exists, absent, types.BoolNull(), types.BoolValue(false), types.BoolUnknown()},
	} {
		t.Run(name, func(t *testing.T) {
			req := planmodifier.BoolRequest{
				State:       tfsdk.State{Raw: testCase.state},
				Plan:        tfsdk.Plan{Raw: testCase.plan},
				ConfigValue: testCase.config,
				StateValue:  testCase.prior,
				PlanValue:   types.BoolUnknown(),
			}
			resp := &planmodifier.BoolResponse{PlanValue: req.PlanValue}
			Bool(true).PlanModifyBool(context.Background(), req, resp)
			if !resp.PlanValue.Equal(testCase.want) {
				t.Errorf("plan = %v, want %v", resp.PlanValue, testCase.want)
			}
		})
	}
}

func TestStringAndInt64FollowTheSameRule(t *testing.T) {
	ctx := context.Background()
	stringResp := &planmodifier.StringResponse{PlanValue: types.StringUnknown()}
	String("switch").PlanModifyString(ctx, planmodifier.StringRequest{
		State: tfsdk.State{Raw: exists}, Plan: tfsdk.Plan{Raw: exists},
		ConfigValue: types.StringNull(), StateValue: types.StringValue("mirror"), PlanValue: types.StringUnknown(),
	}, stringResp)
	if stringResp.PlanValue.ValueString() != "mirror" {
		t.Errorf("string on import = %v, want the stored mirror", stringResp.PlanValue)
	}
	intResp := &planmodifier.Int64Response{PlanValue: types.Int64Unknown()}
	Int64(4).PlanModifyInt64(ctx, planmodifier.Int64Request{
		State: tfsdk.State{Raw: absent}, Plan: tfsdk.Plan{Raw: exists},
		ConfigValue: types.Int64Null(), StateValue: types.Int64Null(), PlanValue: types.Int64Unknown(),
	}, intResp)
	if intResp.PlanValue.ValueInt64() != 4 {
		t.Errorf("int64 on create = %v, want the default 4", intResp.PlanValue)
	}
}
