resource "hikvision_isapi_xml" "custom" {
  path = "/ISAPI/ContentMgmt/record/tracks/101"
  fields = {
    "CustomExtensionList/CustomExtension/SaveAudio"            = "true"
    "CustomExtensionList/CustomExtension/PreRecordTimeSeconds" = "5"
  }
}
