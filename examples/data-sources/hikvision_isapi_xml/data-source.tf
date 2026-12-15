data "hikvision_isapi_xml" "time" {
  path  = "/ISAPI/System/time"
  paths = ["timeMode", "timeZone"]
}
