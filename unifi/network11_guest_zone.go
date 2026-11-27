package unifi

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	ui "github.com/ubiquiti-community/go-unifi/unifi"
	"github.com/ubiquiti-community/terraform-provider-unifi/internal/resourcekit"
)

// networkGuestZone wraps the network's BeforeSend. On Network 11 a network's
// purpose follows its firewall zone: a guest network sent with no zone is
// stored as corporate in the Internal zone, and the next plan wants to change
// it back, forever. When the configuration leaves firewall_zone_id unset, a
// guest network is sent with the site's hotspot zone, the zone_key the
// controller gives the built-in guest zone.
func networkGuestZone(
	client *ui.ApiClient,
	version func() string,
	site func(*netModel) string,
	next func(ctx context.Context, config, effective *netModel, prior netModel, sdk *ui.Network, prefetched any) diag.Diagnostics,
) func(ctx context.Context, config, effective *netModel, prior netModel, sdk *ui.Network, prefetched any) diag.Diagnostics {
	return func(ctx context.Context, config, effective *netModel, prior netModel, sdk *ui.Network, prefetched any) diag.Diagnostics {
		diags := next(ctx, config, effective, prior, sdk, prefetched)
		if diags.HasError() || sdk.Purpose != ui.PurposeGuest {
			return diags
		}
		if config != nil && !config.FirewallZoneID.IsNull() {
			return diags
		}
		if resourcekit.ControllerMajor(version()) < 11 {
			return diags
		}
		zones, err := client.ListFirewallZone(ctx, site(effective))
		if err != nil {
			diags.AddError("Error Finding the Hotspot Zone",
				"A guest network on Network 11 must be placed in the hotspot zone, "+
					"and listing the site's zones failed: "+resourcekit.DiagErrorText(err))
			return diags
		}
		for i := range zones {
			if zones[i].ZoneKey == "hotspot" {
				sdk.FirewallZoneID = &zones[i].ID
				return diags
			}
		}
		diags.AddError("Error Finding the Hotspot Zone",
			"A guest network on Network 11 must be placed in the hotspot zone, and "+
				"this site has no zone with zone_key \"hotspot\". Set firewall_zone_id "+
				"explicitly.")
		return diags
	}
}
