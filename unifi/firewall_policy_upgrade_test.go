package unifi

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/path"
	fwresource "github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

func TestFirewallPolicyServesTheUpgradedSchemaVersion(t *testing.T) {
	r := newFirewallPolicyKitResource()
	if got := servedSchemaVersion(t, r); got != 2 {
		t.Errorf("served schema version = %d, want 2; Terraform skips every upgrader "+
			"for a version it isn't told about", got)
	}
	upgraders := r.UpgradeState(context.Background())
	for _, version := range []int64{0, 1} {
		if _, ok := upgraders[version]; !ok {
			t.Errorf("no state upgrader is registered for version %d", version)
		}
	}
}

// firewallPolicyRemovedMembers is prior state for the three attributes
// go-unifi v1.117 removed because the controller doesn't store them, set on
// the side that lost them, next to the same names on the side that kept them.
const firewallPolicyRemovedMembers = `
		"client_macs": ["00:11:22:33:44:55"],
		"match_mac": true,
		"web_domains": ["example.com"],`

// v1 state differs from v2 only by the three removed attributes, which the
// upgrade drops while keeping the same names on the side that still has them.
func TestFirewallPolicyUpgradeFromV1DropsTheRemovedAttributes(t *testing.T) {
	state := upgradeRawState(t, newFirewallPolicyKitResource(), 1, `{
		"id": "fp-1",
		"name": "web",
		"source": {
			"zone_id": "z1",
			"matching_target": "CLIENT",`+firewallPolicyRemovedMembers+`
			"port": "80,443"
		},
		"destination": {
			"zone_id": "z2",
			"matching_target": "WEB",`+firewallPolicyRemovedMembers+`
			"port": null
		}
	}`)

	assertFirewallPolicyKeptMembers(t, state)

	var sourcePort, destinationPort types.String
	upgradedAttribute(t, state, path.Root("source").AtName("port"), &sourcePort)
	upgradedAttribute(t, state, path.Root("destination").AtName("port"), &destinationPort)
	if sourcePort.ValueString() != "80,443" {
		t.Errorf("source.port = %s, want 80,443", sourcePort)
	}
	if !destinationPort.IsNull() {
		t.Errorf("destination.port = %s, want null", destinationPort)
	}
}

// v0 stored port as a number, where 0 meant "no port". The upgrade to v2 both
// converts it and drops the removed attributes.
func TestFirewallPolicyUpgradeFromV0ConvertsPortsAndDropsTheRemovedAttributes(t *testing.T) {
	for _, c := range []struct {
		name   string
		stored string
		want   types.String
	}{
		{"a port", `443`, types.StringValue("443")},
		{"zero means no port", `0`, types.StringNull()},
		{"null", `null`, types.StringNull()},
	} {
		t.Run(c.name, func(t *testing.T) {
			state := upgradeRawState(t, newFirewallPolicyKitResource(), 0, `{
				"id": "fp-0",
				"name": "legacy",
				"source": {
					"zone_id": "z1",
					"matching_target": "CLIENT",`+firewallPolicyRemovedMembers+`
					"port": `+c.stored+`
				},
				"destination": {
					"zone_id": "z2",
					"matching_target": "WEB",`+firewallPolicyRemovedMembers+`
					"port": `+c.stored+`
				}
			}`)

			assertFirewallPolicyKeptMembers(t, state)
			for _, side := range []string{"source", "destination"} {
				var got types.String
				upgradedAttribute(t, state, path.Root(side).AtName("port"), &got)
				if !got.Equal(c.want) {
					t.Errorf("%s.port = %s, want %s", side, got, c.want)
				}
			}
		})
	}
}

func TestFirewallPolicyUpgradeKeepsNullEndpoints(t *testing.T) {
	for _, version := range []int64{0, 1} {
		state := upgradeRawState(t, newFirewallPolicyKitResource(), version,
			`{"id": "fp-2", "name": "empty", "source": null}`)
		for _, side := range []string{"source", "destination"} {
			var got types.Object
			upgradedAttribute(t, state, path.Root(side), &got)
			if !got.IsNull() {
				t.Errorf("from v%d: %s = %s, want null", version, side, got)
			}
		}
	}
}

func TestFirewallPolicyUpgradeIgnoresMissingRawState(t *testing.T) {
	ctx := context.Background()
	for version, upgrader := range newFirewallPolicyKitResource().UpgradeState(ctx) {
		resp := &fwresource.UpgradeStateResponse{}
		upgrader.StateUpgrader(ctx, fwresource.UpgradeStateRequest{}, resp)
		if resp.Diagnostics.HasError() || resp.DynamicValue != nil {
			t.Errorf("from v%d: an upgrade with no prior state produced %v, %v",
				version, resp.DynamicValue, resp.Diagnostics)
		}
	}
}

// assertFirewallPolicyKeptMembers checks the members that survive v2 on the
// side that still has them -- client_macs and match_mac on a source,
// web_domains on a destination -- and that their removed counterparts can't
// be read at all.
func assertFirewallPolicyKeptMembers(t *testing.T, state tfsdk.State) {
	t.Helper()
	ctx := context.Background()
	var clientMACs, webDomains []string
	var matchMAC types.Bool
	upgradedAttribute(t, state, path.Root("source").AtName("client_macs"), &clientMACs)
	upgradedAttribute(t, state, path.Root("source").AtName("match_mac"), &matchMAC)
	upgradedAttribute(t, state, path.Root("destination").AtName("web_domains"), &webDomains)
	if len(clientMACs) != 1 || clientMACs[0] != "00:11:22:33:44:55" {
		t.Errorf("source.client_macs = %v, want [00:11:22:33:44:55]", clientMACs)
	}
	if !matchMAC.ValueBool() {
		t.Errorf("source.match_mac = %s, want true", matchMAC)
	}
	if len(webDomains) != 1 || webDomains[0] != "example.com" {
		t.Errorf("destination.web_domains = %v, want [example.com]", webDomains)
	}
	for _, removed := range []path.Path{
		path.Root("source").AtName("web_domains"),
		path.Root("destination").AtName("client_macs"),
		path.Root("destination").AtName("match_mac"),
	} {
		var value types.List
		if diags := state.GetAttribute(ctx, removed, &value); !diags.HasError() {
			t.Errorf("%s survived the upgrade", removed)
		}
	}
}
