package provider

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"sync"
	"testing"

	"github.com/TwelveNights/terraform-provider-hikvision/internal/client"
	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
)

var testAccProtoV6ProviderFactories = map[string]func() (tfprotov6.ProviderServer, error){
	"hikvision": providerserver.NewProtocol6WithError(New("test")()),
}

func ensureTerraformCLI(t *testing.T) {
	t.Helper()
	if os.Getenv("TF_ACC_TERRAFORM_PATH") != "" {
		return
	}
	if _, err := exec.LookPath("terraform"); err == nil {
		return
	}
	if tofuPath, err := exec.LookPath("tofu"); err == nil {
		t.Setenv("TF_ACC_TERRAFORM_PATH", tofuPath)
		t.Setenv("TF_ACC_PROVIDER_HOST", "registry.opentofu.org")
		t.Setenv("TF_ACC_PROVIDER_NAMESPACE", "hashicorp")
		return
	}
	t.Skip("neither terraform nor tofu found on PATH")
}

type mockNVR struct {
	mu       sync.Mutex
	store    map[string]string
	onPut    func(path string, body string) string // optional normalization hook
	server   *httptest.Server
	username string
	password string
}

func newMockNVR(t *testing.T) *mockNVR {
	t.Helper()
	m := &mockNVR{
		username: "admin",
		password: "acc-password",
		store: map[string]string{
			"/ISAPI/System/deviceInfo": `<?xml version="1.0" encoding="UTF-8"?>
<DeviceInfo version="2.0" xmlns="http://www.std-cgi.com/ver20/XMLSchema">
<deviceName>NVR-01</deviceName>
<deviceID>1</deviceID>
<model>DS-7604NI-K1</model>
<serialNumber>SN-ACC-0001</serialNumber>
<macAddress>00:00:5e:00:53:01</macAddress>
<firmwareVersion>V4.0.0</firmwareVersion>
<firmwareReleasedDate>build 240101</firmwareReleasedDate>
<deviceType>NVR</deviceType>
</DeviceInfo>`,
			"/ISAPI/System/time": `<?xml version="1.0" encoding="UTF-8"?>
<Time version="1.0" xmlns="http://www.std-cgi.com/ver20/XMLSchema">
<timeMode>NTP</timeMode>
<timeZone>CST+0:00:00</timeZone>
</Time>`,
			"/ISAPI/System/time/ntpServers": `<?xml version="1.0" encoding="UTF-8"?>
<NTPServerList version="1.0" xmlns="http://www.std-cgi.com/ver20/XMLSchema">
<NTPServer version="1.0" xmlns="http://www.std-cgi.com/ver20/XMLSchema">
<id>1</id>
<addressingFormatType>hostname</addressingFormatType>
<hostName>pool.ntp.org</hostName>
<portNo>123</portNo>
<synchronizeInterval>1440</synchronizeInterval>
</NTPServer>
</NTPServerList>`,
			"/ISAPI/System/Network/extension": `<?xml version="1.0" encoding="UTF-8"?>
<networkExtension version="1.0" xmlns="http://www.std-cgi.com/ver20/XMLSchema">
<multicastAddress><ipVersion>dual</ipVersion><ipAddress>0.0.0.0</ipAddress></multicastAddress>
<enVirtualHost>false</enVirtualHost>
</networkExtension>`,
			"/ISAPI/System/Network/interfaces/1": `<?xml version="1.0" encoding="UTF-8"?>
<NetworkInterface version="1.0" xmlns="http://www.std-cgi.com/ver20/XMLSchema">
<id>1</id>
<IPAddress version="1.0" xmlns="http://www.std-cgi.com/ver20/XMLSchema">
<ipVersion>dual</ipVersion>
<addressingType>static</addressingType>
<ipAddress>192.0.2.10</ipAddress>
<subnetMask>255.255.255.0</subnetMask>
<Ipv6Mode><ipV6AddressingType>ra</ipV6AddressingType></Ipv6Mode>
<DefaultGateway><ipAddress>192.0.2.1</ipAddress></DefaultGateway>
<PrimaryDNS><ipAddress>192.0.2.53</ipAddress></PrimaryDNS>
<SecondaryDNS><ipAddress>0.0.0.0</ipAddress></SecondaryDNS>
</IPAddress>
<Discovery version="1.0" xmlns="http://www.std-cgi.com/ver20/XMLSchema">
<UPnP><enabled>false</enabled></UPnP>
<Zeroconf><enabled>false</enabled></Zeroconf>
</Discovery>
<Link version="1.0" xmlns="http://www.std-cgi.com/ver20/XMLSchema">
<MACAddress>00:00:5e:00:53:01</MACAddress>
<autoNegotiation>true</autoNegotiation>
<MTU>1500</MTU>
</Link>
</NetworkInterface>`,
			"/ISAPI/ContentMgmt/InputProxy/channels": `<?xml version="1.0" encoding="UTF-8"?>
<InputProxyChannelList version="1.0" xmlns="http://www.std-cgi.com/ver20/XMLSchema">
<InputProxyChannel version="1.0" xmlns="http://www.std-cgi.com/ver20/XMLSchema">
<id>1</id><name>Camera 01</name>
<sourceInputPortDescriptor>
<proxyProtocol>HIKVISION</proxyProtocol><ipAddress>198.51.100.11</ipAddress><managePortNo>8000</managePortNo>
<model>DS-2CD2043G2-I</model><serialNumber>SN-CAM-1</serialNumber><firmwareVersion>V5.7.0</firmwareVersion>
</sourceInputPortDescriptor>
<enableAnr>false</enableAnr><enableTiming>true</enableTiming>
</InputProxyChannel>
<InputProxyChannel version="1.0" xmlns="http://www.std-cgi.com/ver20/XMLSchema">
<id>2</id><name>Offline Cam</name>
<sourceInputPortDescriptor>
<proxyProtocol>HIKVISION</proxyProtocol><ipAddress>198.51.100.12</ipAddress><managePortNo>8000</managePortNo>
<model></model><serialNumber></serialNumber><firmwareVersion></firmwareVersion>
</sourceInputPortDescriptor>
</InputProxyChannel>
</InputProxyChannelList>`,
			"/ISAPI/ContentMgmt/InputProxy/channels/1": `<?xml version="1.0" encoding="UTF-8"?>
<InputProxyChannel version="1.0" xmlns="http://www.std-cgi.com/ver20/XMLSchema">
<id>1</id><name>Camera 01</name><enableAnr>false</enableAnr><enableTiming>true</enableTiming>
</InputProxyChannel>`,
			"/ISAPI/Image/channels/1/supplementLight": `<?xml version="1.0" encoding="UTF-8"?>
<SupplementLight version="2.0" xmlns="http://www.std-cgi.com/ver20/XMLSchema">
<supplementLightMode>eventIntelligence</supplementLightMode>
<mixedLightBrightnessRegulatMode>auto</mixedLightBrightnessRegulatMode>
<whiteLightBrightness>100</whiteLightBrightness>
<irLightBrightness>100</irLightBrightness>
</SupplementLight>`,
			"/ISAPI/Image/channels/1/ircutFilter": `<?xml version="1.0" encoding="UTF-8"?>
<IrcutFilter version="2.0" xmlns="http://www.std-cgi.com/ver20/XMLSchema">
<IrcutFilterType>auto</IrcutFilterType>
<nightToDayFilterLevel>4</nightToDayFilterLevel>
<nightToDayFilterTime>5</nightToDayFilterTime>
</IrcutFilter>`,
			"/ISAPI/ContentMgmt/InputProxy/channels/1/video/overlays": `<?xml version="1.0" encoding="UTF-8"?>
<VideoOverlay version="1.0" xmlns="http://www.std-cgi.com/ver20/XMLSchema">
<DateTimeOverlay><enabled>true</enabled><dateStyle>MM-DD-YYYY</dateStyle><timeStyle>24hour</timeStyle><displayWeek>true</displayWeek></DateTimeOverlay>
<channelNameOverlay><enabled>true</enabled></channelNameOverlay>
</VideoOverlay>`,
			"/ISAPI/ContentMgmt/StreamingProxy/channels/101": `<?xml version="1.0" encoding="UTF-8"?>
<StreamingChannel version="2.0" xmlns="http://www.isapi.org/ver20/XMLSchema">
<id>101</id><enabled>true</enabled>
<Video>
<videoCodecType>H.265</videoCodecType><videoResolutionWidth>1920</videoResolutionWidth><videoResolutionHeight>1080</videoResolutionHeight>
<videoQualityControlType>VBR</videoQualityControlType><fixedQuality>60</fixedQuality><vbrUpperCap>5120</vbrUpperCap>
<maxFrameRate>0</maxFrameRate><GovLength>50</GovLength><SmartCodec><enabled>false</enabled></SmartCodec>
</Video>
<Audio><enabled>true</enabled><audioCompressionType>G.711ulaw</audioCompressionType></Audio>
</StreamingChannel>`,
			"/ISAPI/ContentMgmt/record/tracks/101": `<?xml version="1.0" encoding="UTF-8"?>
<Track version="1.0" xmlns="http://www.std-cgi.com/ver20/XMLSchema">
<id>101</id><Enable>false</Enable><Duration>P0DT0H</Duration><DefaultRecordingMode>CMR</DefaultRecordingMode>
<CustomExtensionList><CustomExtension>
<enableSchedule>true</enableSchedule><SaveAudio>true</SaveAudio>
<PreRecordTimeSeconds>5</PreRecordTimeSeconds><PostRecordTimeSeconds>60</PostRecordTimeSeconds>
</CustomExtension></CustomExtensionList>
</Track>`,
			"/ISAPI/ContentMgmt/InputProxy/channels/1/video/motionDetection": `<?xml version="1.0" encoding="UTF-8"?>
<MotionDetection version="2.0" xmlns="http://www.isapi.org/ver20/XMLSchema">
<enabled>true</enabled><enableHighlight>false</enableHighlight>
<samplingInterval>2</samplingInterval><startTriggerTime>500</startTriggerTime><endTriggerTime>500</endTriggerTime>
<MotionDetectionLayout version="2.0">
<sensitivityLevel>60</sensitivityLevel>
<layout><gridMap>ffff</gridMap></layout>
<targetType>human,vehicle</targetType>
</MotionDetectionLayout>
</MotionDetection>`,
			"/ISAPI/System/Video/inputs/channels/1/motionDetection": `<?xml version="1.0" encoding="UTF-8"?>
<MotionDetection version="2.0" xmlns="http://www.isapi.org/ver20/XMLSchema">
<enabled>true</enabled>
<MotionDetectionLayout version="2.0"><sensitivityLevel>50</sensitivityLevel><layout><targetType>vehicle</targetType></layout></MotionDetectionLayout>
</MotionDetection>`,
		},
	}

	const (
		sid  = "mock-sid"
		chal = "mock-chal"
		salt = "mock-salt"
		tag  = "mock-tag"
		cook = "WebSession_mock=ok"
	)
	shaHex := func(s string) string {
		h := sha256.Sum256([]byte(s))
		return hex.EncodeToString(h[:])
	}
	wantHash := shaHex(m.username + salt + m.password)
	wantHash = shaHex(wantHash + chal)
	for i := 2; i < 10; i++ {
		wantHash = shaHex(wantHash)
	}

	m.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/ISAPI/Security/sessionLogin/capabilities":
			w.Header().Set("Content-Type", "application/xml")
			_, _ = io.WriteString(w, fmt.Sprintf(
				`<SessionLoginCap><sessionID>%s</sessionID><challenge>%s</challenge><iterations>10</iterations><isIrreversible>true</isIrreversible><salt>%s</salt><isSessionIDValidLongTerm>false</isSessionIDValidLongTerm><isSupportSessionTag>true</isSupportSessionTag><sessionIDVersion>2</sessionIDVersion></SessionLoginCap>`,
				sid, chal, salt,
			))
			return
		case "/ISAPI/Security/sessionLogin":
			b, _ := io.ReadAll(r.Body)
			doc, err := client.ParseXML(b)
			if err != nil {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			u, _ := doc.Get("userName")
			p, _ := doc.Get("password")
			if u != m.username || p != wantHash {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			w.Header().Set("Set-Cookie", cook+"; Path=/; HttpOnly")
			_, _ = io.WriteString(w, fmt.Sprintf(`<SessionLogin><statusValue>200</statusValue><sessionTag>%s</sessionTag></SessionLogin>`, tag))
			return
		}

		if !strings.Contains(r.Header.Get("Cookie"), cook) || r.Header.Get("SessionTag") != tag {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}

		m.mu.Lock()
		defer m.mu.Unlock()
		switch r.Method {
		case http.MethodGet:
			body, ok := m.store[r.URL.Path]
			if !ok {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			w.Header().Set("Content-Type", "application/xml")
			_, _ = io.WriteString(w, body)
		case http.MethodPut:
			b, _ := io.ReadAll(r.Body)
			body := string(b)
			if m.onPut != nil {
				body = m.onPut(r.URL.Path, body)
			}
			m.store[r.URL.Path] = body
			w.Header().Set("Content-Type", "application/xml")
			_, _ = io.WriteString(w, `<ResponseStatus version="1.0"><statusCode>1</statusCode><statusString>OK</statusString></ResponseStatus>`)
		}
	}))
	t.Cleanup(m.server.Close)
	return m
}

func (m *mockNVR) providerConfig() string {
	return fmt.Sprintf(`
provider "hikvision" {
  url      = %q
  username = %q
  password = %q
}
`, m.server.URL, m.username, m.password)
}

func TestAccMock_DataSourcesAndAllResourcesLifecycle(t *testing.T) {
	ensureTerraformCLI(t)
	nvr := newMockNVR(t)

	cfgCreate := nvr.providerConfig() + `
data "hikvision_device_info" "this" {}
data "hikvision_channels" "this" {}
data "hikvision_isapi_xml" "time" {
  path  = "/ISAPI/System/time"
  paths = ["timeMode"]
}

resource "hikvision_device_info" "this" {
  device_name = "Lab NVR"
  device_id   = "2"
}

resource "hikvision_system_time" "this" {
  time_mode    = "NTP"
  time_zone    = "CST+0:00:00"
  ntp_host     = "192.0.2.1"
  ntp_port     = 123
  ntp_interval = 60
}

resource "hikvision_network_extension" "this" {
  virtual_host      = true
  multicast_address = "0.0.0.0"
}

resource "hikvision_network_interface" "lan" {
  interface_id         = 1
  primary_dns          = "192.0.2.53"
  upnp_enabled         = false
  zeroconf_enabled     = false
  ipv6_addressing_type = "ra"
  mtu                  = 1500
}

resource "hikvision_channel" "ch1" {
  channel_id    = 1
  name          = "Front Porch"
  enable_anr    = true
  enable_timing = true
}

resource "hikvision_supplement_light" "ch1" {
  channel_id             = 1
  mode                   = "irLight"
  brightness_mode        = "auto"
  white_light_brightness = 100
  ir_light_brightness    = 80
}

resource "hikvision_ircut_filter" "ch1" {
  channel_id                = 1
  mode                      = "auto"
  night_to_day_filter_level = 5
  night_to_day_filter_time  = 10
}

resource "hikvision_video_overlay" "ch1" {
  channel_id           = 1
  date_time_enabled    = true
  date_style           = "YYYY-MM-DD"
  time_style           = "24hour"
  display_week         = false
  channel_name_enabled = true
}

resource "hikvision_streaming_channel" "ch1" {
  stream_id       = 101
  video_codec     = "H.265"
  width           = 1920
  height          = 1080
  quality_control = "VBR"
  fixed_quality   = 60
  vbr_upper_cap   = 4096
  max_frame_rate  = 0
  gov_length      = 50
  smart_codec     = false
  audio_enabled   = true
  audio_codec     = "G.711ulaw"
}

resource "hikvision_record_track" "ch1" {
  track_id               = 101
  enabled                = true
  duration               = "P0DT0H"
  default_recording_mode = "CMR"
  enable_schedule        = true
  save_audio             = true
  pre_record_seconds     = 10
  post_record_seconds    = 120
}

resource "hikvision_motion_detection" "ch1" {
  channel_id         = 1
  enabled            = true
  enable_highlight   = true
  sensitivity_level  = 70
  target_type        = "human"
  sampling_interval  = 2
  start_trigger_time = 500
  end_trigger_time   = 500
}

resource "hikvision_motion_detection" "analog1" {
  channel_id        = 1
  channel_type      = "analog"
  enabled           = false
  sensitivity_level = 40
  target_type       = "vehicle"
}

resource "hikvision_isapi_xml" "custom" {
  path = "/ISAPI/System/Network/extension"
  fields = {
    "multicastAddress/ipVersion" = "dual"
  }
}
`

	cfgUpdate := strings.ReplaceAll(cfgCreate, `mode                   = "irLight"`, `mode                   = "close"`)
	cfgUpdate = strings.ReplaceAll(cfgUpdate, `pre_record_seconds     = 10`, `pre_record_seconds     = 15`)
	cfgUpdate = strings.ReplaceAll(cfgUpdate, `ntp_host     = "192.0.2.1"`, `ntp_host     = "pool.ntp.org"`)

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: cfgCreate,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("data.hikvision_device_info.this", "model", "DS-7604NI-K1"),
					resource.TestCheckResourceAttr("data.hikvision_channels.this", "channels.#", "2"),
					resource.TestCheckResourceAttr("data.hikvision_channels.this", "channels.0.online", "true"),
					resource.TestCheckResourceAttr("data.hikvision_channels.this", "channels.1.online", "false"),
					resource.TestCheckResourceAttr("data.hikvision_isapi_xml.time", "values.timeMode", "NTP"),
					resource.TestCheckResourceAttr("hikvision_device_info.this", "device_name", "Lab NVR"),
					resource.TestCheckResourceAttr("hikvision_system_time.this", "ntp_host", "192.0.2.1"),
					resource.TestCheckResourceAttr("hikvision_network_interface.lan", "primary_dns", "192.0.2.53"),
					resource.TestCheckResourceAttr("hikvision_network_interface.lan", "mtu", "1500"),
					resource.TestCheckResourceAttr("hikvision_channel.ch1", "name", "Front Porch"),
					resource.TestCheckResourceAttr("hikvision_supplement_light.ch1", "mode", "irLight"),
					resource.TestCheckResourceAttr("hikvision_record_track.ch1", "pre_record_seconds", "10"),
					resource.TestCheckResourceAttr("hikvision_motion_detection.ch1", "sensitivity_level", "70"),
					resource.TestCheckResourceAttr("hikvision_motion_detection.ch1", "target_type", "human"),
					resource.TestCheckResourceAttr("hikvision_motion_detection.analog1", "id", "analog:1"),
					resource.TestCheckResourceAttr("hikvision_isapi_xml.custom", "fields.multicastAddress/ipVersion", "dual"),
				),
			},
			// Verify update preserves id (UseStateForUnknown) and applies cleanly.
			{
				Config: cfgUpdate,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction("hikvision_supplement_light.ch1", plancheck.ResourceActionUpdate),
						plancheck.ExpectResourceAction("hikvision_record_track.ch1", plancheck.ResourceActionUpdate),
					},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("hikvision_supplement_light.ch1", "mode", "close"),
					resource.TestCheckResourceAttr("hikvision_record_track.ch1", "pre_record_seconds", "15"),
					resource.TestCheckResourceAttr("hikvision_system_time.this", "ntp_host", "pool.ntp.org"),
				),
			},
			// Simulate out-of-band UI drift and confirm Terraform detects and remediates it.
			{
				PreConfig: func() {
					nvr.mu.Lock()
					defer nvr.mu.Unlock()
					nvr.store["/ISAPI/Image/channels/1/supplementLight"] = strings.ReplaceAll(
						nvr.store["/ISAPI/Image/channels/1/supplementLight"],
						"<supplementLightMode>close</supplementLightMode>",
						"<supplementLightMode>eventIntelligence</supplementLightMode>",
					)
				},
				Config: cfgUpdate,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction("hikvision_supplement_light.ch1", plancheck.ResourceActionUpdate),
					},
				},
				Check: resource.TestCheckResourceAttr("hikvision_supplement_light.ch1", "mode", "close"),
			},
			// Verify terraform import round-trip.
			{
				ResourceName:      "hikvision_record_track.ch1",
				ImportState:       true,
				ImportStateVerify: true,
			},
			{
				ResourceName:      "hikvision_motion_detection.ch1",
				ImportState:       true,
				ImportStateVerify: true,
			},
			{
				ResourceName:      "hikvision_supplement_light.ch1",
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

func TestAccMock_ReadAfterWriteNormalizationDetected(t *testing.T) {
	ensureTerraformCLI(t)
	nvr := newMockNVR(t)
	// Simulate Hikvision firmware clamping vbrUpperCap 5000 -> 5120 on PUT.
	nvr.onPut = func(path, body string) string {
		if path == "/ISAPI/ContentMgmt/StreamingProxy/channels/101" {
			return strings.ReplaceAll(body, "<vbrUpperCap>5000</vbrUpperCap>", "<vbrUpperCap>5120</vbrUpperCap>")
		}
		return body
	}

	cfg := nvr.providerConfig() + `
resource "hikvision_streaming_channel" "ch1" {
  stream_id     = 101
  vbr_upper_cap = 5000
}
`
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config:      cfg,
				ExpectError: regexp.MustCompile(`(?s)Device Normalized or Clamped Value.*vbr_upper_cap.*5000.*5120`),
			},
		},
	})
}
