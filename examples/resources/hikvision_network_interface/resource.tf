resource "hikvision_network_interface" "lan" {
  interface_id         = 1
  primary_dns          = "192.0.2.53"
  upnp_enabled         = false
  zeroconf_enabled     = false
  ipv6_addressing_type = "ra"
  mtu                  = 1500
}
