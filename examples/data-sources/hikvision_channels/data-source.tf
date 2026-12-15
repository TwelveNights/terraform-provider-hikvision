data "hikvision_channels" "all" {}

locals {
  online_channels = {
    for ch in data.hikvision_channels.all.channels :
    ch.channel_id => ch if ch.online
  }
}
