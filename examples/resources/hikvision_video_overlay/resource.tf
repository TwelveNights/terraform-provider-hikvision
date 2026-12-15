resource "hikvision_video_overlay" "cam1" {
  channel_id           = 1
  date_time_enabled    = true
  date_style           = "MM-DD-YYYY"
  time_style           = "24hour"
  display_week         = true
  channel_name_enabled = true
}
