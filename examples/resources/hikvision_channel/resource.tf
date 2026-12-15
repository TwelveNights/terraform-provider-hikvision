resource "hikvision_channel" "cam1" {
  channel_id    = 1
  name          = "Front Porch"
  enable_anr    = false
  enable_timing = true
}
