package unifi

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/path"
	fwresource "github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
)

// upgradeableResource is what a state upgrade test needs from a resource: the
// schema the provider serves, and the upgraders keyed by prior version.
type upgradeableResource interface {
	Schema(context.Context, fwresource.SchemaRequest, *fwresource.SchemaResponse)
	UpgradeState(context.Context) map[int64]fwresource.StateUpgrader
}

// servedSchemaVersion is the version the provider tells Terraform. It is read
// through the resource's own Schema, since that, not the kit's SchemaSpec, is
// what Terraform compares a stored version against.
func servedSchemaVersion(t *testing.T, r upgradeableResource) int64 {
	t.Helper()
	var resp fwresource.SchemaResponse
	r.Schema(context.Background(), fwresource.SchemaRequest{}, &resp)
	if resp.Diagnostics.HasError() {
		t.Fatalf("build the schema: %v", resp.Diagnostics)
	}
	return resp.Schema.Version
}

// upgradeRawState runs the upgrader registered for version against raw prior
// state and decodes the result against the served schema, which fails if the
// upgrade left a value of the old type or an attribute the schema dropped.
func upgradeRawState(t *testing.T, r upgradeableResource, version int64, raw string) tfsdk.State {
	t.Helper()
	ctx := context.Background()
	var schemaResp fwresource.SchemaResponse
	r.Schema(ctx, fwresource.SchemaRequest{}, &schemaResp)

	upgrader, ok := r.UpgradeState(ctx)[version]
	if !ok {
		t.Fatalf("no state upgrader is registered for version %d", version)
	}
	resp := &fwresource.UpgradeStateResponse{}
	upgrader.StateUpgrader(ctx, fwresource.UpgradeStateRequest{
		RawState: &tfprotov6.RawState{JSON: []byte(raw)},
	}, resp)
	if resp.Diagnostics.HasError() {
		t.Fatalf("upgrade from version %d: %v", version, resp.Diagnostics)
	}
	if resp.DynamicValue == nil {
		t.Fatalf("upgrade from version %d produced no state", version)
	}
	value, err := resp.DynamicValue.Unmarshal(schemaResp.Schema.Type().TerraformType(ctx))
	if err != nil {
		t.Fatalf("upgraded state does not decode against the served schema: %v", err)
	}
	return tfsdk.State{Schema: schemaResp.Schema, Raw: value}
}

// upgradedAttribute reads one attribute of upgraded state into target.
func upgradedAttribute(t *testing.T, state tfsdk.State, at path.Path, target any) {
	t.Helper()
	if diags := state.GetAttribute(context.Background(), at, target); diags.HasError() {
		t.Fatalf("read %s: %v", at, diags)
	}
}
