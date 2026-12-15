# terraform-provider-hikvision

An OpenTofu / Terraform provider for declaratively managing Hikvision NVRs and IP cameras via ISAPI.

## Features

- **Read-modify-write XML patching + read-after-write verification:** Fetches each endpoint's live XML, updates only the attributes declared in HCL, preserves namespaces/ordering/unknown firmware fields across upgrades, only issues a `PUT` when a value actually changed, and immediately re-reads the endpoint after every `PUT` so silent firmware clamping or normalization fails fast with an actionable error instead of causing perpetual drift.
- **Dual authentication (`auto` | `session` | `digest`):** Supports modern Hikvision `sessionLogin` v1/v2 (salted iterated SHA-256 + `WebSession` cookie + `SessionTag`) as well as RFC 2617/7616 HTTP Digest (`MD5` and `SHA-256`) with challenge caching and `stale="TRUE"` retry.
- **Lockout protection:** Serializes initial authentication and circuit-breaks immediately on `401` (surfacing remaining attempts or lock countdown) so parallel OpenTofu refreshes never trip Hikvision's 30-minute illegal-login lockout.
- **Embedded-NVR friendly:** Caps concurrent HTTP connections (`max_concurrency = 2` by default), serializes writes, retries transient `GET` resets, and surfaces `statusCode = 7` (`rebootRequired`) warnings.
- **Typed resources + generic escape hatch:** 12 typed resources with plan-time validation, 3 discovery/read data sources, plus `hikvision_isapi_xml` for any other `/ISAPI/...` XML endpoint.

## Quickstart

```hcl
terraform {
  required_providers {
    hikvision = {
      source  = "TwelveNights/hikvision"
      version = "~> 0.1"
    }
  }
}

provider "hikvision" {
  url      = "http://192.0.2.10"
  username = "admin" # or HIKVISION_USERNAME
  # Set password via HIKVISION_PASSWORD environment variable
}

data "hikvision_device_info" "nvr" {}

data "hikvision_channels" "all" {}

resource "hikvision_supplement_light" "cam" {
  for_each = { for ch in data.hikvision_channels.all.channels : ch.channel_id => ch if ch.online }

  channel_id      = each.value.channel_id
  mode            = "irLight"
  brightness_mode = "auto"
}
```

## Provider Configuration

| Attribute | Env Var | Default | Description |
|---|---|---|---|
| `url` | `HIKVISION_URL` | *(required)* | Base URL of the NVR or camera (e.g. `http://192.0.2.10`) |
| `username` | `HIKVISION_USERNAME` | `admin` | ISAPI username |
| `password` | `HIKVISION_PASSWORD` | *(required)* | ISAPI password (sensitive) |
| `auth_mode` | `HIKVISION_AUTH_MODE` | `auto` | `auto` (tries `sessionLogin`, falls back to `digest`), `session`, or `digest` |
| `insecure_skip_verify` | `HIKVISION_INSECURE` | `false` | Skip TLS certificate verification |
| `ca_cert_pem` | — | — | Optional PEM CA certificate for verifying HTTPS |
| `timeout_seconds` | — | `30` | Per-request timeout (1–300s) |
| `max_concurrency` | `HIKVISION_MAX_CONCURRENCY` | `2` | Max concurrent HTTP connections to the device (1–16) |

## Resources

- `hikvision_device_info` — device name & device ID (`/ISAPI/System/deviceInfo`)
- `hikvision_system_time` — time mode, POSIX timezone, and NTP server (`/ISAPI/System/time`, `/ISAPI/System/time/ntpServers`)
- `hikvision_network_extension` — Virtual Host & multicast address (`/ISAPI/System/Network/extension`)
- `hikvision_network_interface` — IPv4/IPv6 addressing, DNS, UPnP, Zeroconf, auto-negotiation, MTU (`/ISAPI/System/Network/interfaces/{id}`)
- `hikvision_channel` — NVR InputProxy channel name, ANR, clock sync (`/ISAPI/ContentMgmt/InputProxy/channels/{id}`)
- `hikvision_supplement_light` — IR / Smart / White / Off supplement light & brightness (`/ISAPI/Image/channels/{id}/supplementLight`)
- `hikvision_ircut_filter` — day/night IR-cut mode & sensitivity (`/ISAPI/Image/channels/{id}/ircutFilter`)
- `hikvision_video_overlay` — OSD date/time & channel name overlays (`/ISAPI/ContentMgmt/InputProxy/channels/{id}/video/overlays`)
- `hikvision_streaming_channel` — codec, resolution, bitrate, GOP, SmartCodec, audio (`/ISAPI/ContentMgmt/StreamingProxy/channels/{stream_id}`)
- `hikvision_record_track` — recording enable, retention duration, mode, schedule, audio, pre/post-record (`/ISAPI/ContentMgmt/record/tracks/{track_id}`)
- `hikvision_motion_detection` — VMD enable, highlight, sensitivity, target type, trigger timing (digital NVR proxy or analog/standalone)
- `hikvision_isapi_xml` — generic read-modify-write manager for any `/ISAPI/...` XML endpoint

## Data Sources

- `hikvision_device_info` — model, serial, firmware, MAC, device name
- `hikvision_channels` — discover all NVR channels and online status
- `hikvision_isapi_xml` — read arbitrary XML paths from any `/ISAPI/...` endpoint

## Development & Testing

```sh
# Unit tests + mock-NVR terraform-plugin-testing acceptance tests (uses terraform or tofu on PATH)
go vet ./...
go test -race -count=1 ./...

# Regenerate and validate Registry docs (enforced by CI)
go generate ./...
go run github.com/hashicorp/terraform-plugin-docs/cmd/tfplugindocs@v0.25.0 validate --provider-name hikvision

# Opt-in read-only acceptance test against real Hikvision hardware
TF_ACC=1 HIKVISION_URL=http://192.0.2.10 HIKVISION_PASSWORD=... go test -v ./internal/provider -run TestAccLive
```

## Singleton Resource Semantics

Because Hikvision hardware settings cannot be deleted on the device, `destroy` removes a resource from OpenTofu/Terraform state without modifying the device. All resources support `import`.
