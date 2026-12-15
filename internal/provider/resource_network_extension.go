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
	_ resource.Resource                = &networkExtensionResource{}
	_ resource.ResourceWithConfigure   = &networkExtensionResource{}
	_ resource.ResourceWithImportState = &networkExtensionResource{}
)

type networkExtensionResource struct {
	client *client.Client
}

type networkExtensionModel struct {
	ID               types.String `tfsdk:"id"`
	VirtualHost      types.Bool   `tfsdk:"virtual_host"`
	MulticastAddress types.String `tfsdk:"multicast_address"`
}

func NewNetworkExtensionResource() resource.Resource { return &networkExtensionResource{} }

func (r *networkExtensionResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_network_extension"
}

func (r *networkExtensionResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages NVR network extension settings (/ISAPI/System/Network/extension), including Virtual Host and multicast address.",
		Attributes: map[string]schema.Attribute{
			"id":                idAttribute(),
			"virtual_host":      schema.BoolAttribute{Required: true, Description: "Enable Hikvision Virtual Host (PoE camera port forwarding)."},
			"multicast_address": schema.StringAttribute{Optional: true, Description: "Multicast IP address (e.g. 0.0.0.0 to disable)."},
		},
	}
}

func (r *networkExtensionResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.client = configureClient(req, resp)
}

func (r *networkExtensionResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan networkExtensionModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	r.apply(ctx, &plan, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	plan.ID = types.StringValue("network_extension")
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *networkExtensionResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state networkExtensionModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	importAll := state.VirtualHost.IsNull()
	doc, err := r.client.GetXML(ctx, "/ISAPI/System/Network/extension")
	if err != nil {
		resp.Diagnostics.AddError("Failed to read /ISAPI/System/Network/extension", err.Error())
		return
	}
	readBool(doc, "enVirtualHost", &state.VirtualHost, true, &resp.Diagnostics)
	readString(doc, "multicastAddress/ipAddress", &state.MulticastAddress, importAll)
	state.ID = types.StringValue("network_extension")
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *networkExtensionResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan networkExtensionModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	r.apply(ctx, &plan, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	plan.ID = types.StringValue("network_extension")
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *networkExtensionResource) Delete(_ context.Context, _ resource.DeleteRequest, _ *resource.DeleteResponse) {
}

func (r *networkExtensionResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}

func (r *networkExtensionResource) apply(ctx context.Context, plan *networkExtensionModel, diags *diag.Diagnostics) {
	res, err := r.client.PatchXML(ctx, "/ISAPI/System/Network/extension", func(doc *client.XMLNode) (bool, error) {
		var changed bool
		setOptBool(doc, "enVirtualHost", plan.VirtualHost, &changed)
		setOptString(doc, "multicastAddress/ipAddress", plan.MulticastAddress, &changed)
		return changed, nil
	})
	if err != nil {
		diags.AddError("Failed to update /ISAPI/System/Network/extension", err.Error())
		return
	}
	warnIfRebootRequired(res, "/ISAPI/System/Network/extension", diags)
	if res.Changed {
		verifyBool(res.Doc, "enVirtualHost", "virtual_host", plan.VirtualHost, diags)
		verifyString(res.Doc, "multicastAddress/ipAddress", "multicast_address", plan.MulticastAddress, diags)
	}
}
