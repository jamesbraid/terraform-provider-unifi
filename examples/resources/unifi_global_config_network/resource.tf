# unifi_global_config_network adopts the site's one global network
# configuration. Destroying it leaves the configuration on the controller.
resource "unifi_global_config_network" "site" {}

# Which networks the gateway's mDNS proxy covers.
output "mdns_enabled_for" {
  value = unifi_global_config_network.site.mdns_enabled_for
}

# The networks it covers when mdns_enabled_for is "some".
output "mdns_networks" {
  value = unifi_global_config_network.site.mdns_enabled_for_network_ids
}
