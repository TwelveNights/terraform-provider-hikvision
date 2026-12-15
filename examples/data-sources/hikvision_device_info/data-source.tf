data "hikvision_device_info" "nvr" {}

output "nvr_model" {
  value = data.hikvision_device_info.nvr.model
}
