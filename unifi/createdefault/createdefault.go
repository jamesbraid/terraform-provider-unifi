// Package createdefault holds plan modifiers that apply a default only when a
// resource is created.
//
// A schema Default applies whenever the configuration leaves an attribute
// out, including on import and update, so an adopted object whose stored
// value differs from the default gets rewritten by its first apply. These
// modifiers apply the value only when there is no prior state at all. With
// prior state (an update, an import, or the plan right after one) they keep
// the state's value, as UseStateForUnknown does.
package createdefault

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// decide is the one rule every type shares. It reports whether the plan takes
// the default (create) or the state value (everything else), or neither.
func decide(state tfsdk.State, plan tfsdk.Plan, configNull, planUnknown, stateUsable bool) (useDefault, useState bool) {
	if plan.Raw.IsNull() || !configNull {
		return false, false // destroying, or the configuration sets the value
	}
	if state.Raw.IsNull() {
		return true, false // no prior state: a create
	}
	return false, planUnknown && stateUsable
}

func describe(value any) string {
	return fmt.Sprintf("Defaults to %v when the resource is created; otherwise keeps the state's value.", value)
}

// Bool applies value on create only.
func Bool(value bool) planmodifier.Bool { return boolModifier{value} }

type boolModifier struct{ value bool }

func (m boolModifier) Description(context.Context) string             { return describe(m.value) }
func (m boolModifier) MarkdownDescription(ctx context.Context) string { return m.Description(ctx) }

func (m boolModifier) PlanModifyBool(_ context.Context, req planmodifier.BoolRequest, resp *planmodifier.BoolResponse) {
	useDefault, useState := decide(req.State, req.Plan, req.ConfigValue.IsNull(), req.PlanValue.IsUnknown(),
		!req.StateValue.IsNull() && !req.StateValue.IsUnknown())
	switch {
	case useDefault:
		resp.PlanValue = types.BoolValue(m.value)
	case useState:
		resp.PlanValue = req.StateValue
	}
}

// String applies value on create only. It serves custom string types too
// (a Go duration string): the framework hands the modifier the base value.
func String(value string) planmodifier.String { return stringModifier{value} }

type stringModifier struct{ value string }

func (m stringModifier) Description(context.Context) string             { return describe(m.value) }
func (m stringModifier) MarkdownDescription(ctx context.Context) string { return m.Description(ctx) }

func (m stringModifier) PlanModifyString(_ context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	useDefault, useState := decide(req.State, req.Plan, req.ConfigValue.IsNull(), req.PlanValue.IsUnknown(),
		!req.StateValue.IsNull() && !req.StateValue.IsUnknown())
	switch {
	case useDefault:
		resp.PlanValue = types.StringValue(m.value)
	case useState:
		resp.PlanValue = req.StateValue
	}
}

// Int64 applies value on create only.
func Int64(value int64) planmodifier.Int64 { return int64Modifier{value} }

type int64Modifier struct{ value int64 }

func (m int64Modifier) Description(context.Context) string             { return describe(m.value) }
func (m int64Modifier) MarkdownDescription(ctx context.Context) string { return m.Description(ctx) }

func (m int64Modifier) PlanModifyInt64(_ context.Context, req planmodifier.Int64Request, resp *planmodifier.Int64Response) {
	useDefault, useState := decide(req.State, req.Plan, req.ConfigValue.IsNull(), req.PlanValue.IsUnknown(),
		!req.StateValue.IsNull() && !req.StateValue.IsUnknown())
	switch {
	case useDefault:
		resp.PlanValue = types.Int64Value(m.value)
	case useState:
		resp.PlanValue = req.StateValue
	}
}

// Object applies value on create only.
func Object(value types.Object) planmodifier.Object { return objectModifier{value} }

type objectModifier struct{ value types.Object }

func (m objectModifier) Description(context.Context) string             { return describe(m.value) }
func (m objectModifier) MarkdownDescription(ctx context.Context) string { return m.Description(ctx) }

func (m objectModifier) PlanModifyObject(_ context.Context, req planmodifier.ObjectRequest, resp *planmodifier.ObjectResponse) {
	useDefault, useState := decide(req.State, req.Plan, req.ConfigValue.IsNull(), req.PlanValue.IsUnknown(),
		!req.StateValue.IsNull() && !req.StateValue.IsUnknown())
	switch {
	case useDefault:
		resp.PlanValue = m.value
	case useState:
		resp.PlanValue = req.StateValue
	}
}

// Set applies value on create only.
func Set(value types.Set) planmodifier.Set { return setModifier{value} }

type setModifier struct{ value types.Set }

func (m setModifier) Description(context.Context) string             { return describe(m.value) }
func (m setModifier) MarkdownDescription(ctx context.Context) string { return m.Description(ctx) }

func (m setModifier) PlanModifySet(_ context.Context, req planmodifier.SetRequest, resp *planmodifier.SetResponse) {
	useDefault, useState := decide(req.State, req.Plan, req.ConfigValue.IsNull(), req.PlanValue.IsUnknown(),
		!req.StateValue.IsNull() && !req.StateValue.IsUnknown())
	switch {
	case useDefault:
		resp.PlanValue = m.value
	case useState:
		resp.PlanValue = req.StateValue
	}
}

// List applies value on create only.
func List(value types.List) planmodifier.List { return listModifier{value} }

type listModifier struct{ value types.List }

func (m listModifier) Description(context.Context) string             { return describe(m.value) }
func (m listModifier) MarkdownDescription(ctx context.Context) string { return m.Description(ctx) }

func (m listModifier) PlanModifyList(_ context.Context, req planmodifier.ListRequest, resp *planmodifier.ListResponse) {
	useDefault, useState := decide(req.State, req.Plan, req.ConfigValue.IsNull(), req.PlanValue.IsUnknown(),
		!req.StateValue.IsNull() && !req.StateValue.IsUnknown())
	switch {
	case useDefault:
		resp.PlanValue = m.value
	case useState:
		resp.PlanValue = req.StateValue
	}
}
