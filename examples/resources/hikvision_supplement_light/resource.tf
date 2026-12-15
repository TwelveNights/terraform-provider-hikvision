resource "hikvision_supplement_light" "cam1" {
  channel_id             = 1
  mode                   = "irLight"
  brightness_mode        = "auto"
  white_light_brightness = 100
  ir_light_brightness    = 100
}
