package unifi

import (
	"context"
	"testing"

	fwresource "github.com/hashicorp/terraform-plugin-framework/resource"
)

// These attributes may store the same controller value as unifi_setting's
// global_network, igmp_snooping and mdns sections, or as unifi_network's
// per-network fields. Until go-unifi publishes whether they do, and which
// route the controller's UI writes, a regeneration that makes one settable
// lets two resources write one value. Delete this test once the compiler
// reads that fact.
func TestGlobalConfigNetworkStaysReadOnlyUntilTheMirrorIsMeasured(t *testing.T) {
	resp := &fwresource.SchemaResponse{}
	newGlobalConfigNetworkKitResource().Schema(context.Background(), fwresource.SchemaRequest{}, resp)
	providerOwned := map[string]bool{"id": true, "site": true, "timeouts": true}
	checked := 0
	for name, attr := range resp.Schema.Attributes {
		if providerOwned[name] {
			continue
		}
		checked++
		if attr.IsOptional() || attr.IsRequired() {
			t.Errorf("unifi_global_config_network.%s became settable, but go-unifi has not "+
				"published whether it mirrors a unifi_setting or unifi_network field. Consume "+
				"that fact so only one resource writes the value, then delete this test", name)
		}
	}
	if checked == 0 {
		t.Fatal("unifi_global_config_network has no derived attributes; this test checked nothing")
	}
}
