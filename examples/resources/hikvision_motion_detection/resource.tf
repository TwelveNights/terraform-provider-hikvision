resource "hikvision_motion_detection" "cam1" {
  channel_id         = 1
  enabled            = true
  enable_highlight   = false
  sensitivity_level  = 60
  target_type        = "human,vehicle"
  sampling_interval  = 2
  start_trigger_time = 500
  end_trigger_time   = 500
}
