package provider

import (
	"context"
	"fmt"
	"net"
	"strings"

	"github.com/TwelveNights/terraform-provider-hikvision/internal/client"
	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var (
	_ resource.Resource                = &systemTimeResource{}
	_ resource.ResourceWithConfigure   = &systemTimeResource{}
	_ resource.ResourceWithImportState = &systemTimeResource{}
)

type systemTimeResource struct {
	client *client.Client
}

type systemTimeModel struct {
	ID          types.String `tfsdk:"id"`
	TimeMode    types.String `tfsdk:"time_mode"`
	TimeZone    types.String `tfsdk:"time_zone"`
	NTPHost     types.String `tfsdk:"ntp_host"`
	NTPPort     types.Int64  `tfsdk:"ntp_port"`
	NTPInterval types.Int64  `tfsdk:"ntp_interval"`
}

func NewSystemTimeResource() resource.Resource { return &systemTimeResource{} }

func (r *systemTimeResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_system_time"
}

func (r *systemTimeResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages device system time mode, timezone, and NTP server settings (/ISAPI/System/time and /ISAPI/System/time/ntpServers).",
		Attributes: map[string]schema.Attribute{
			"id": idAttribute(),
			"time_mode": schema.StringAttribute{
				Required:    true,
				Description: "Time sync mode: NTP or manual.",
				Validators:  []validator.String{stringvalidator.OneOf("NTP", "manual")},
			},
			"time_zone": schema.StringAttribute{
				Optional:    true,
				Description: "POSIX TZ string (e.g. CST+0:00:00 or EST+5:00:00DST01:00:00,M3.2.0/02:00:00,M11.1.0/02:00:00).",
			},
			"ntp_host": schema.StringAttribute{
				Optional:    true,
				Description: "NTP server hostname or IPv4 address.",
			},
			"ntp_port": schema.Int64Attribute{
				Optional:    true,
				Description: "NTP server UDP port (1-65535, default 123).",
				Validators:  []validator.Int64{int64validator.Between(1, 65535)},
			},
			"ntp_interval": schema.Int64Attribute{
				Optional:    true,
				Description: "NTP sync interval in minutes (>= 1).",
				Validators:  []validator.Int64{int64validator.AtLeast(1)},
			},
		},
	}
}

func (r *systemTimeResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.client = configureClient(req, resp)
}

func (r *systemTimeResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan systemTimeModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	r.apply(ctx, &plan, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	plan.ID = types.StringValue("system_time")
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *systemTimeResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state systemTimeModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	importAll := state.TimeMode.IsNull()
	timeDoc, err := r.client.GetXML(ctx, "/ISAPI/System/time")
	if err != nil {
		resp.Diagnostics.AddError("Failed to read /ISAPI/System/time", err.Error())
		return
	}
	readString(timeDoc, "timeMode", &state.TimeMode, true)
	readString(timeDoc, "timeZone", &state.TimeZone, importAll)

	if importAll || !state.NTPHost.IsNull() || !state.NTPPort.IsNull() || !state.NTPInterval.IsNull() {
		ntpDoc, err := r.client.GetXML(ctx, "/ISAPI/System/time/ntpServers")
		if err != nil {
			resp.Diagnostics.AddError("Failed to read /ISAPI/System/time/ntpServers", err.Error())
			return
		}
		addrType, _ := ntpDoc.Get("NTPServer/addressingFormatType")
		if addrType == "ipaddress" {
			readString(ntpDoc, "NTPServer/ipAddress", &state.NTPHost, importAll)
		} else {
			readString(ntpDoc, "NTPServer/hostName", &state.NTPHost, importAll)
		}
		readInt64(ntpDoc, "NTPServer/portNo", &state.NTPPort, importAll, &resp.Diagnostics)
		readInt64(ntpDoc, "NTPServer/synchronizeInterval", &state.NTPInterval, importAll, &resp.Diagnostics)
	}
	state.ID = types.StringValue("system_time")
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *systemTimeResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan systemTimeModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	r.apply(ctx, &plan, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	plan.ID = types.StringValue("system_time")
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *systemTimeResource) Delete(_ context.Context, _ resource.DeleteRequest, _ *resource.DeleteResponse) {
}

func (r *systemTimeResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}

func (r *systemTimeResource) apply(ctx context.Context, plan *systemTimeModel, diags *diag.Diagnostics) {
	res, err := r.client.PatchXML(ctx, "/ISAPI/System/time", func(doc *client.XMLNode) (bool, error) {
		var changed bool
		setOptString(doc, "timeMode", plan.TimeMode, &changed)
		setOptString(doc, "timeZone", plan.TimeZone, &changed)
		return changed, nil
	})
	if err != nil {
		diags.AddError("Failed to update /ISAPI/System/time", err.Error())
		return
	}
	warnIfRebootRequired(res, "/ISAPI/System/time", diags)
	if res.Changed {
		verifyString(res.Doc, "timeMode", "time_mode", plan.TimeMode, diags)
		verifyString(res.Doc, "timeZone", "time_zone", plan.TimeZone, diags)
	}

	if !plan.NTPHost.IsNull() || !plan.NTPPort.IsNull() || !plan.NTPInterval.IsNull() {
		ntpRes, err := r.client.PatchXML(ctx, "/ISAPI/System/time/ntpServers", func(doc *client.XMLNode) (bool, error) {
			var changed bool
			if !plan.NTPHost.IsNull() && !plan.NTPHost.IsUnknown() {
				host := plan.NTPHost.ValueString()
				if net.ParseIP(host) != nil {
					if doc.Set("NTPServer/addressingFormatType", "ipaddress") {
						changed = true
					}
					if doc.Set("NTPServer/ipAddress", host) {
						changed = true
					}
					if doc.Delete("NTPServer/hostName") {
						changed = true
					}
				} else {
					if doc.Set("NTPServer/addressingFormatType", "hostname") {
						changed = true
					}
					if doc.Set("NTPServer/hostName", host) {
						changed = true
					}
					if doc.Delete("NTPServer/ipAddress") {
						changed = true
					}
				}
			}
			setOptInt64(doc, "NTPServer/portNo", plan.NTPPort, &changed)
			setOptInt64(doc, "NTPServer/synchronizeInterval", plan.NTPInterval, &changed)
			return changed, nil
		})
		if err != nil {
			// Some NVR firmware returns HTTP 400 (badPort) on hostname NTP PUTs even
			// after persisting the new NTP server. Re-read and accept with a warning
			// only if every requested attribute actually persisted on the device.
			if strings.Contains(err.Error(), "badPort") {
				if reread, getErr := r.client.GetXML(ctx, "/ISAPI/System/time/ntpServers"); getErr == nil {
					var verifyDiags diag.Diagnostics
					verifyNTP(reread, plan, &verifyDiags)
					if !verifyDiags.HasError() {
						diags.AddWarning(
							"NTP Server Persisted With Firmware Warning",
							fmt.Sprintf("Device returned %v on PUT /ISAPI/System/time/ntpServers, but read-after-write confirmed the requested NTP settings were persisted.", err),
						)
						return
					}
				}
			}
			diags.AddError("Failed to update /ISAPI/System/time/ntpServers", err.Error())
			return
		}
		warnIfRebootRequired(ntpRes, "/ISAPI/System/time/ntpServers", diags)
		if ntpRes.Changed {
			verifyNTP(ntpRes.Doc, plan, diags)
		}
	}
}

func verifyNTP(doc *client.XMLNode, plan *systemTimeModel, diags *diag.Diagnostics) {
	if !plan.NTPHost.IsNull() && !plan.NTPHost.IsUnknown() {
		if net.ParseIP(plan.NTPHost.ValueString()) != nil {
			verifyString(doc, "NTPServer/ipAddress", "ntp_host", plan.NTPHost, diags)
		} else {
			verifyString(doc, "NTPServer/hostName", "ntp_host", plan.NTPHost, diags)
		}
	}
	verifyInt64(doc, "NTPServer/portNo", "ntp_port", plan.NTPPort, diags)
	verifyInt64(doc, "NTPServer/synchronizeInterval", "ntp_interval", plan.NTPInterval, diags)
}
