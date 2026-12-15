resource "hikvision_record_track" "cam1_main" {
  track_id               = 101
  enabled                = true
  duration               = "P0DT0H"
  default_recording_mode = "CMR"
  enable_schedule        = true
  save_audio             = true
  pre_record_seconds     = 5
  post_record_seconds    = 60
}
