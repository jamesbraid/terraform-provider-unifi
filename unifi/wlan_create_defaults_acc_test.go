package unifi

import (
	"context"
	"fmt"
	"reflect"
	"sort"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

// A WLAN created from a minimal configuration must store what the schema's
// defaults have always sent, attribute by attribute: making those defaults
// create-only may not change what a new WLAN gets.
func TestAccWLANFramework_createStoresTheDefaults(t *testing.T) {
	site := testAccDeviceSite()
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{{
			Config: `
data "unifi_client_qos_rate" "default" {
  name = "Default"
}

data "unifi_network" "default" {
  name = "Default"
}

resource "unifi_wlan" "fresh" {
  name          = "tfacc-create-defaults"
  security      = "wpapsk"
  passphrase    = "passphrase"
  user_group_id = data.unifi_client_qos_rate.default.id
  network_id    = data.unifi_network.default.id
}
`,
			Check: func(state *terraform.State) error {
				id := state.RootModule().Resources["unifi_wlan.fresh"].Primary.ID
				stored, err := testAccRawDeviceClient(t).GetWLAN(context.Background(), site, id)
				if err != nil {
					return err
				}
				var mismatched []string
				for attribute, held := range map[string]bool{
					"ap_group_mode":        stored.ApGroupMode == "all",
					"bss_transition":       !stored.BssTransition,
					"dtim_mode":            stored.DTIMMode == "default",
					"enabled":              stored.Enabled,
					"enhanced_iot":         !stored.EnhancedIot,
					"fast_roaming_enabled": !stored.FastRoamingEnabled,
					"group_rekey":          stored.GroupRekey != nil && *stored.GroupRekey == 3600,
					"hide_ssid":            !stored.HideSSID,
					"hotspot2conf_enabled": !stored.Hotspot2ConfEnabled,
					"is_guest":             !stored.IsGuest,
					"l2_isolation":         !stored.L2Isolation,
					"mac_filter.enabled":   !stored.MACFilterEnabled,
					// The nested default applies only inside a configured
					// mac_filter block; with none, the controller stores "".
					"mac_filter.policy":              stored.MACFilterPolicy == "",
					"mlo_enabled":                    !stored.MloEnabled,
					"multicast_enhance":              !stored.MulticastEnhanceEnabled,
					"nas_identifier_type":            stored.NasIDentifierType == "bssid",
					"no2ghz_oui":                     stored.No2GhzOui,
					"pmf_mode":                       stored.PMFMode == "disabled",
					"private_preshared_keys_enabled": !stored.PrivatePresharedKeysEnabled,
					"proxy_arp":                      !stored.ProxyArp,
					"radius_mac_auth_enabled":        !stored.RADIUSMACAuthEnabled,
					"uapsd":                          !stored.UapsdEnabled,
					"vlan_enabled":                   !stored.VLANEnabled,
					"wlan_band":                      stored.WLANBand == "both",
					"wlan_bands":                     reflect.DeepEqual(stored.WLANBands, []string{"2g", "5g"}),
					"wpa3_enhanced_192":              !stored.WPA3Enhanced192,
					"wpa3_fast_roaming":              !stored.WPA3FastRoaming,
					"wpa3_support":                   !stored.WPA3Support,
					"wpa3_transition":                !stored.WPA3Transition,
					"wpa_enc":                        stored.WPAEnc == "ccmp",
					"wpa_mode":                       stored.WPAMode == "wpa2",
				} {
					if !held {
						mismatched = append(mismatched, attribute)
					}
				}
				if len(mismatched) > 0 {
					sort.Strings(mismatched)
					return fmt.Errorf("a new WLAN stored a non-default %v: %+v", mismatched, stored)
				}
				return nil
			},
		}},
	})
}
