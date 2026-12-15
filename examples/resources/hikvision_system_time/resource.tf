resource "hikvision_system_time" "nvr" {
  time_mode    = "NTP"
  time_zone    = "CST+0:00:00"
  ntp_host     = "pool.ntp.org"
  ntp_port     = 123
  ntp_interval = 1440
}
