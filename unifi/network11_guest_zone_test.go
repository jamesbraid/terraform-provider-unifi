package unifi

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	ui "github.com/ubiquiti-community/go-unifi/unifi"
)

// guestZoneHook runs networkGuestZone over a stub inner hook that only sets
// the purpose, against a fake controller holding the built-in zones.
func guestZoneHook(t *testing.T, version, purpose string, config *netModel) *ui.Network {
	t.Helper()
	api := guestZoneServer(t, `[{"_id":"u-internal","name":"Internal","zone_key":"internal"},{"_id":"u-hotspot","name":"Hotspot","zone_key":"hotspot"}]`)
	inner := func(_ context.Context, _, _ *netModel, _ netModel, sdk *ui.Network, _ any) diag.Diagnostics {
		sdk.Purpose = purpose
		return nil
	}
	hook := networkGuestZone(api, func() string { return version },
		func(*netModel) string { return "default" }, inner)
	sdk := &ui.Network{}
	if diags := hook(context.Background(), config, &netModel{}, netModel{}, sdk, nil); diags.HasError() {
		t.Fatalf("hook: %v", diags)
	}
	return sdk
}

func unsetZone() *netModel { return &netModel{FirewallZoneID: types.StringNull()} }

func TestGuestNetworkGoesToTheHotspotZoneOnNetwork11(t *testing.T) {
	sdk := guestZoneHook(t, "11.0.104", ui.PurposeGuest, unsetZone())
	if sdk.FirewallZoneID == nil || *sdk.FirewallZoneID != "u-hotspot" {
		t.Errorf("firewall_zone_id = %v, want u-hotspot; without it 11.x stores the network as corporate", sdk.FirewallZoneID)
	}
}

func TestGuestZoneLeavesEverythingElseAlone(t *testing.T) {
	for name, testCase := range map[string]struct {
		version, purpose string
		config           *netModel
	}{
		"10.6 guest":         {"10.6.109", ui.PurposeGuest, unsetZone()},
		"11.x corporate":     {"11.0.104", ui.PurposeCorporate, unsetZone()},
		"zone set in config": {"11.0.104", ui.PurposeGuest, &netModel{FirewallZoneID: types.StringValue("u-internal")}},
		"unknown version":    {"", ui.PurposeGuest, unsetZone()},
	} {
		t.Run(name, func(t *testing.T) {
			if sdk := guestZoneHook(t, testCase.version, testCase.purpose, testCase.config); sdk.FirewallZoneID != nil {
				t.Errorf("firewall_zone_id = %q, want it left unset", *sdk.FirewallZoneID)
			}
		})
	}
}

func guestZoneServer(t *testing.T, zones string) *ui.ApiClient {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case req.URL.Path == "/proxy/network/status":
			_, _ = w.Write([]byte(`{"meta":{"server_version":"11.0.104"}}`))
		case strings.HasSuffix(req.URL.Path, "/firewall/zone"):
			_, _ = w.Write([]byte(zones))
		default:
			t.Errorf("unexpected request: %s %s", req.Method, req.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(server.Close)
	api, err := ui.New(context.Background(), &ui.Config{BaseURL: server.URL, APIKey: "test-key"})
	if err != nil {
		t.Fatalf("create the API client: %v", err)
	}
	return api
}
