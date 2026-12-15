# The site's global network configuration can be imported using its ID.
terraform import unifi_global_config_network.site 5f3e9b2c4ee8cb0f1f4a1234

# For a non-default site, prefix the ID with the site name and a colon.
terraform import unifi_global_config_network.site default:5f3e9b2c4ee8cb0f1f4a1234
