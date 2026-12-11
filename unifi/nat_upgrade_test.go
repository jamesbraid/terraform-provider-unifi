package unifi

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/path"
	fwresource "github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

func TestNatServesTheUpgradedSchemaVersion(t *testing.T) {
	r := newNatKitResource()
	if got := servedSchemaVersion(t, r); got != 1 {
		t.Errorf("served schema version = %d, want 1; Terraform skips every upgrader "+
			"for a version it isn't told about", got)
	}
}

// v0 stored every port as a number. go-unifi v1.117 types them as strings,
// because that's what the controller stores and sends.
func TestNatUpgradeTurnsStoredPortNumbersIntoStrings(t *testing.T) {
	state := upgradeRawState(t, newNatKitResource(), 0, `{
		"id": "nat-1",
		"site": "default",
		"type": "DNAT",
		"protocol": "tcp",
		"port": 8080,
		"source_filter": {"filter_type": "ADDRESS_AND_PORT", "address": "10.0.0.0/24", "port": 53},
		"destination_filter": {"filter_type": "NONE", "port": null}
	}`)

	for _, c := range []struct {
		at   path.Path
		want types.String
	}{
		{path.Root("port"), types.StringValue("8080")},
		{path.Root("source_filter").AtName("port"), types.StringValue("53")},
		{path.Root("destination_filter").AtName("port"), types.StringNull()},
	} {
		var got types.String
		upgradedAttribute(t, state, c.at, &got)
		if !got.Equal(c.want) {
			t.Errorf("%s = %s, want %s", c.at, got, c.want)
		}
	}

	// Attributes the upgrade has no business touching come through as stored.
	var address types.String
	upgradedAttribute(t, state, path.Root("source_filter").AtName("address"), &address)
	if address.ValueString() != "10.0.0.0/24" {
		t.Errorf("source_filter.address = %s, want 10.0.0.0/24", address)
	}
}

func TestNatUpgradeKeepsAbsentPortsAndFiltersNull(t *testing.T) {
	state := upgradeRawState(t, newNatKitResource(), 0, `{
		"id": "nat-2",
		"site": "default",
		"type": "MASQUERADE",
		"port": null,
		"source_filter": null
	}`)

	var port types.String
	upgradedAttribute(t, state, path.Root("port"), &port)
	if !port.IsNull() {
		t.Errorf("port = %s, want null", port)
	}
	for _, filter := range []string{"source_filter", "destination_filter"} {
		var object types.Object
		upgradedAttribute(t, state, path.Root(filter), &object)
		if !object.IsNull() {
			t.Errorf("%s = %s, want null", filter, object)
		}
	}
}

func TestNatUpgradeIgnoresMissingRawState(t *testing.T) {
	ctx := context.Background()
	resp := &fwresource.UpgradeStateResponse{}
	newNatKitResource().UpgradeState(ctx)[0].StateUpgrader(ctx, fwresource.UpgradeStateRequest{}, resp)
	if resp.Diagnostics.HasError() || resp.DynamicValue != nil {
		t.Errorf("an upgrade with no prior state produced %v, %v", resp.DynamicValue, resp.Diagnostics)
	}
}
