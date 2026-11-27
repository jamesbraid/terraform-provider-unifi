package unifi

import (
	"context"
	"fmt"
	"strings"

	ui "github.com/ubiquiti-community/go-unifi/unifi"
	"github.com/ubiquiti-community/terraform-provider-unifi/internal/resourcekit"
)

// The re-home keys below are the ones go-unifi's docs/network11-rekeying.md
// measured unique on an upgraded 11.0.104 controller, for collections whose
// old id answers 404 and that keep no legacy_id.

// firewallZoneRehome matches by name: unique on the measured site, and
// unchanged by the upgrade.
func firewallZoneRehome(
	client *ui.ApiClient,
) func(context.Context, string, *firewallZoneKitModel) (*ui.FirewallZone, error) {
	return func(ctx context.Context, site string, prior *firewallZoneKitModel) (*ui.FirewallZone, error) {
		name := prior.Name.ValueString()
		if name == "" {
			return nil, nil
		}
		zones, err := client.ListFirewallZone(ctx, site)
		if err != nil {
			return nil, err
		}
		return resourcekit.UniqueMatch(zones, fmt.Sprintf("zone name %q", name),
			func(z *ui.FirewallZone) bool { return z.Name == name })
	}
}

// dnsRecordRehome matches by key and record type together: an A and an AAAA
// record share a key.
func dnsRecordRehome(
	client *ui.ApiClient,
) func(context.Context, string, *dnsRecordKitModel) (*ui.DNSRecord, error) {
	return func(ctx context.Context, site string, prior *dnsRecordKitModel) (*ui.DNSRecord, error) {
		key, recordType := prior.Name.ValueString(), prior.RecordType.ValueString()
		if key == "" || recordType == "" {
			return nil, nil
		}
		records, err := client.ListDNSRecord(ctx, site)
		if err != nil {
			return nil, err
		}
		return resourcekit.UniqueMatch(records, fmt.Sprintf("DNS record %s %q", recordType, key),
			func(r *ui.DNSRecord) bool { return r.Key == key && r.RecordType == recordType })
	}
}

// powerSupervisorRehome matches by the supervised client's MAC; a
// supervisor has no name.
func powerSupervisorRehome(
	client *ui.ApiClient,
) func(context.Context, string, *powerSupervisorKitModel) (*ui.PowerSupervisor, error) {
	return func(ctx context.Context, site string, prior *powerSupervisorKitModel) (*ui.PowerSupervisor, error) {
		mac := strings.ToLower(prior.DeviceMAC.ValueString())
		if mac == "" {
			return nil, nil
		}
		supervisors, err := client.ListPowerSupervisors(ctx, site)
		if err != nil {
			return nil, err
		}
		return resourcekit.UniqueMatch(supervisors, fmt.Sprintf("power supervisor MAC %s", mac),
			func(s *ui.PowerSupervisor) bool { return strings.ToLower(s.ClientMAC) == mac })
	}
}

// apGroupRehome matches by name. UniqueMatch refuses a shared name, so a
// weak key can only stop the refresh, never point state at the wrong group.
func apGroupRehome(
	client *ui.ApiClient,
) func(context.Context, string, *apGroupKitModel) (*ui.APGroup, error) {
	return func(ctx context.Context, site string, prior *apGroupKitModel) (*ui.APGroup, error) {
		name := prior.Name.ValueString()
		if name == "" {
			return nil, nil
		}
		groups, err := client.ListAPGroup(ctx, site)
		if err != nil {
			return nil, err
		}
		return resourcekit.UniqueMatch(groups, fmt.Sprintf("AP group name %q", name),
			func(g *ui.APGroup) bool { return g.Name == name })
	}
}

// siteRehome matches by the site's short name ("default"), which the upgrade
// leaves alone and the controller keeps unique. Sites are controller-wide, so
// the kit's site argument does not apply.
func siteRehome(
	client *ui.ApiClient,
) func(context.Context, string, *siteKitModel) (*ui.Site, error) {
	return func(ctx context.Context, _ string, prior *siteKitModel) (*ui.Site, error) {
		name := prior.Name.ValueString()
		if name == "" {
			return nil, nil
		}
		sites, err := client.ListSites(ctx)
		if err != nil {
			return nil, err
		}
		return resourcekit.UniqueMatch(sites, fmt.Sprintf("site name %q", name),
			func(s *ui.Site) bool { return s.Name == name })
	}
}
