package provider

import (
	"context"

	"github.com/TwelveNights/terraform-provider-hikvision/internal/client"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var (
	_ resource.Resource                = &deviceInfoResource{}
	_ resource.ResourceWithConfigure   = &deviceInfoResource{}
	_ resource.ResourceWithImportState = &deviceInfoResource{}
)

type deviceInfoResource struct {
	client *client.Client
}

type deviceInfoModel struct {
	ID         types.String `tfsdk:"id"`
	DeviceName types.String `tfsdk:"device_name"`
	DeviceID   types.String `tfsdk:"device_id"`
}

func NewDeviceInfoResource() resource.Resource { return &deviceInfoResource{} }

func (r *deviceInfoResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_device_info"
}

func (r *deviceInfoResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages mutable device identity fields on /ISAPI/System/deviceInfo.",
		Attributes: map[string]schema.Attribute{
			"id":          idAttribute(),
			"device_name": schema.StringAttribute{Optional: true, Description: "Device display name."},
			"device_id":   schema.StringAttribute{Optional: true, Description: "Numeric or string device ID."},
		},
	}
}

func (r *deviceInfoResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.client = configureClient(req, resp)
}

func (r *deviceInfoResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan deviceInfoModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	r.apply(ctx, &plan, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	plan.ID = types.StringValue("device_info")
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *deviceInfoResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state deviceInfoModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	importAll := state.DeviceName.IsNull() && state.DeviceID.IsNull()
	doc, err := r.client.GetXML(ctx, "/ISAPI/System/deviceInfo")
	if err != nil {
		resp.Diagnostics.AddError("Failed to read /ISAPI/System/deviceInfo", err.Error())
		return
	}
	readString(doc, "deviceName", &state.DeviceName, importAll)
	readString(doc, "deviceID", &state.DeviceID, importAll)
	state.ID = types.StringValue("device_info")
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *deviceInfoResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan deviceInfoModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	r.apply(ctx, &plan, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	plan.ID = types.StringValue("device_info")
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *deviceInfoResource) Delete(_ context.Context, _ resource.DeleteRequest, _ *resource.DeleteResponse) {
}

func (r *deviceInfoResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}

func (r *deviceInfoResource) apply(ctx context.Context, plan *deviceInfoModel, diags *diag.Diagnostics) {
	res, err := r.client.PatchXML(ctx, "/ISAPI/System/deviceInfo", func(doc *client.XMLNode) (bool, error) {
		var changed bool
		setOptString(doc, "deviceName", plan.DeviceName, &changed)
		setOptString(doc, "deviceID", plan.DeviceID, &changed)
		return changed, nil
	})
	if err != nil {
		diags.AddError("Failed to update /ISAPI/System/deviceInfo", err.Error())
		return
	}
	warnIfRebootRequired(res, "/ISAPI/System/deviceInfo", diags)
	if res.Changed {
		verifyString(res.Doc, "deviceName", "device_name", plan.DeviceName, diags)
		verifyString(res.Doc, "deviceID", "device_id", plan.DeviceID, diags)
	}
}
