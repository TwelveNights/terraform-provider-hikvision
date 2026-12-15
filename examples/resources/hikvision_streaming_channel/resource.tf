resource "hikvision_streaming_channel" "cam1_main" {
  stream_id       = 101
  video_codec     = "H.265"
  width           = 1920
  height          = 1080
  quality_control = "VBR"
  fixed_quality   = 60
  vbr_upper_cap   = 5120
  max_frame_rate  = 0
  gov_length      = 50
  smart_codec     = false
  audio_enabled   = true
  audio_codec     = "G.711ulaw"
}
