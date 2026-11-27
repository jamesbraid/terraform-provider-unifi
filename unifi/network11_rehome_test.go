package unifi

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework-nettypes/hwtypes"
	"github.com/hashicorp/terraform-plugin-framework/types"
	ui "github.com/ubiquiti-community/go-unifi/unifi"
)

// listServer answers every collection GET whose path contains fragment with
// body, a bare JSON array as the v2 endpoints return it.
func listServer(t *testing.T, fragment, body string) *ui.ApiClient {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case req.URL.Path == "/proxy/network/status":
			_, _ = w.Write([]byte(`{"meta":{"server_version":"11.0.104"}}`))
		case strings.Contains(req.URL.Path, fragment):
			_, _ = w.Write([]byte(body))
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

func TestFirewallZoneRehomeMatchesByName(t *testing.T) {
	api := listServer(t, "/firewall/zone",
		`[{"_id":"u-internal","name":"Internal"},{"_id":"u-iot","name":"IoT"}]`)
	rehome := firewallZoneRehome(api)
	zone, err := rehome(context.Background(), "default", &firewallZoneKitModel{Name: types.StringValue("IoT")})
	if err != nil || zone == nil || zone.ID != "u-iot" {
		t.Fatalf("got %+v, %v; want u-iot", zone, err)
	}
	zone, err = rehome(context.Background(), "default", &firewallZoneKitModel{Name: types.StringValue("Guest")})
	if err != nil || zone != nil {
		t.Errorf("unknown name: got %+v, %v; want no match", zone, err)
	}
}

func TestFirewallZoneRehomeRefusesADuplicateName(t *testing.T) {
	api := listServer(t, "/firewall/zone", `[{"_id":"u-1","name":"IoT"},{"_id":"u-2","name":"IoT"}]`)
	if zone, err := firewallZoneRehome(api)(context.Background(), "default",
		&firewallZoneKitModel{Name: types.StringValue("IoT")}); err == nil {
		t.Fatalf("two zones named IoT re-homed to %+v; want an error", zone)
	}
}

func TestDNSRecordRehomeMatchesKeyAndRecordTypeTogether(t *testing.T) {
	// The measured case: A and AAAA share a key.
	api := listServer(t, "/static-dns",
		`[{"_id":"u-a","key":"nas.lan","record_type":"A"},{"_id":"u-aaaa","key":"nas.lan","record_type":"AAAA"}]`)
	rehome := dnsRecordRehome(api)
	for recordType, want := range map[string]string{"A": "u-a", "AAAA": "u-aaaa"} {
		record, err := rehome(context.Background(), "default", &dnsRecordKitModel{
			Name: types.StringValue("nas.lan"), RecordType: types.StringValue(recordType),
		})
		if err != nil || record == nil || record.ID != want {
			t.Errorf("%s: got %+v, %v; want %s", recordType, record, err, want)
		}
	}
}

func TestPowerSupervisorRehomeMatchesByClientMAC(t *testing.T) {
	// This endpoint names its id "id", not "_id".
	api := listServer(t, "power",
		`[{"id":"u-ps","client_mac":"00:15:6d:00:00:09"},{"id":"u-other","client_mac":"00:15:6d:00:00:0a"}]`)
	supervisor, err := powerSupervisorRehome(api)(context.Background(), "default",
		&powerSupervisorKitModel{DeviceMAC: hwtypes.NewMACAddressValue("00:15:6D:00:00:09")})
	if err != nil || supervisor == nil || supervisor.ID != "u-ps" {
		t.Fatalf("got %+v, %v; want u-ps", supervisor, err)
	}
}

func TestAPGroupRehomeMatchesByName(t *testing.T) {
	api := listServer(t, "/apgroups",
		`[{"_id":"u-all","name":"All APs","attr_no_delete":true},{"_id":"u-office","name":"Office"}]`)
	group, err := apGroupRehome(api)(context.Background(), "default",
		&apGroupKitModel{Name: types.StringValue("Office")})
	if err != nil || group == nil || group.ID != "u-office" {
		t.Fatalf("got %+v, %v; want u-office", group, err)
	}
}

func TestSiteRehomeMatchesByShortName(t *testing.T) {
	api := listServer(t, "/self/sites", `{"meta":{"rc":"ok"},"data":[`+
		`{"_id":"u-default","name":"default","desc":"Default"},`+
		`{"_id":"u-lab","name":"lab1x2y3","desc":"Lab"}]}`)
	site, err := siteRehome(api)(context.Background(), "ignored",
		&siteKitModel{Name: types.StringValue("lab1x2y3")})
	if err != nil || site == nil || site.ID != "u-lab" {
		t.Fatalf("got %+v, %v; want u-lab", site, err)
	}
}
