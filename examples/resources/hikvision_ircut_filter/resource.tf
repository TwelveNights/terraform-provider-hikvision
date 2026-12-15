resource "hikvision_ircut_filter" "cam1" {
  channel_id                = 1
  mode                      = "auto"
  night_to_day_filter_level = 4
  night_to_day_filter_time  = 5
}
