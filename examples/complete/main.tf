terraform {
  required_version = ">= 1.8"

  required_providers {
    hikvision = {
      source  = "TwelveNights/hikvision"
      version = "~> 0.1"
    }
  }
}

provider "hikvision" {
  url       = "http://192.0.2.10"
  username  = "admin"
  auth_mode = "auto"
  # Supply password via HIKVISION_PASSWORD
}

data "hikvision_device_info" "nvr" {}

data "hikvision_channels" "all" {}

locals {
  online_channels = {
    for ch in data.hikvision_channels.all.channels :
    "ch${ch.channel_id}" => ch if ch.online
  }
}

resource "hikvision_system_time" "nvr" {
  time_mode    = "NTP"
  time_zone    = "CST+0:00:00"
  ntp_host     = "pool.ntp.org"
  ntp_port     = 123
  ntp_interval = 1440
}

resource "hikvision_network_extension" "nvr" {
  virtual_host = false
}

resource "hikvision_supplement_light" "cam" {
  for_each = local.online_channels

  channel_id             = each.value.channel_id
  mode                   = "irLight"
  brightness_mode        = "auto"
  white_light_brightness = 100
  ir_light_brightness    = 100
}

resource "hikvision_ircut_filter" "cam" {
  for_each = local.online_channels

  channel_id                = each.value.channel_id
  mode                      = "auto"
  night_to_day_filter_level = 4
  night_to_day_filter_time  = 5
}

resource "hikvision_video_overlay" "cam" {
  for_each = local.online_channels

  channel_id           = each.value.channel_id
  date_time_enabled    = true
  date_style           = "YYYY-MM-DD"
  time_style           = "24hour"
  display_week         = true
  channel_name_enabled = true
}

resource "hikvision_streaming_channel" "main" {
  for_each = local.online_channels

  stream_id       = each.value.channel_id * 100 + 1
  video_codec     = "H.265"
  quality_control = "VBR"
  fixed_quality   = 60
  vbr_upper_cap   = 5120
  smart_codec     = false
  audio_enabled   = true
}

resource "hikvision_record_track" "main" {
  for_each = local.online_channels

  track_id               = each.value.channel_id * 100 + 1
  enabled                = true
  default_recording_mode = "CMR"
  enable_schedule        = true
  save_audio             = true
  pre_record_seconds     = 5
  post_record_seconds    = 60
}

resource "hikvision_motion_detection" "cam" {
  for_each = local.online_channels

  channel_id        = each.value.channel_id
  enabled           = true
  sensitivity_level = 60
  target_type       = "human,vehicle"
}

resource "hikvision_network_interface" "lan" {
  interface_id     = 1
  upnp_enabled     = false
  zeroconf_enabled = false
}

# Generic escape hatch for any other ISAPI XML endpoint
resource "hikvision_isapi_xml" "custom" {
  path = "/ISAPI/System/Network/extension"
  fields = {
    "multicastAddress/ipVersion" = "dual"
  }
}

output "nvr_model" {
  value = data.hikvision_device_info.nvr.model
}
