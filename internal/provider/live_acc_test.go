package provider

import (
	"os"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

// TestAccLive_DataSources runs read-only acceptance checks against real
// Hikvision hardware when TF_ACC=1, HIKVISION_URL, and HIKVISION_PASSWORD are
// set in the environment.
func TestAccLive_DataSources(t *testing.T) {
	if os.Getenv("TF_ACC") == "" {
		t.Skip("set TF_ACC=1 with HIKVISION_URL and HIKVISION_PASSWORD to run live hardware acceptance tests")
	}
	if os.Getenv("HIKVISION_URL") == "" || os.Getenv("HIKVISION_PASSWORD") == "" {
		t.Fatal("TF_ACC=1 requires HIKVISION_URL and HIKVISION_PASSWORD")
	}
	ensureTerraformCLI(t)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: `
provider "hikvision" {}
data "hikvision_device_info" "live" {}
data "hikvision_channels" "live" {}
data "hikvision_isapi_xml" "time" {
  path  = "/ISAPI/System/time"
  paths = ["timeMode"]
}
`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrSet("data.hikvision_device_info.live", "model"),
					resource.TestCheckResourceAttrSet("data.hikvision_device_info.live", "serial_number"),
					resource.TestCheckResourceAttrSet("data.hikvision_isapi_xml.time", "values.timeMode"),
				),
			},
		},
	})
}
