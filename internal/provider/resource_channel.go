package provider

import (
	"context"
	"fmt"
	"strconv"

	"github.com/TwelveNights/terraform-provider-hikvision/internal/client"
	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var (
	_ resource.Resource                = &channelResource{}
	_ resource.ResourceWithConfigure   = &channelResource{}
	_ resource.ResourceWithImportState = &channelResource{}
)

type channelResource struct {
	client *client.Client
}

type channelModel struct {
	ID           types.String `tfsdk:"id"`
	ChannelID    types.Int64  `tfsdk:"channel_id"`
	Name         types.String `tfsdk:"name"`
	EnableANR    types.Bool   `tfsdk:"enable_anr"`
	EnableTiming types.Bool   `tfsdk:"enable_timing"`
}

func NewChannelResource() resource.Resource { return &channelResource{} }

func (r *channelResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_channel"
}

func (r *channelResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages an NVR InputProxy camera channel (/ISAPI/ContentMgmt/InputProxy/channels/{channel_id}).",
		Attributes: map[string]schema.Attribute{
			"id": idAttribute(),
			"channel_id": schema.Int64Attribute{
				Required:      true,
				Description:   "1-based NVR channel ID.",
				PlanModifiers: []planmodifier.Int64{int64planmodifier.RequiresReplace()},
				Validators:    []validator.Int64{int64validator.AtLeast(1)},
			},
			"name":          schema.StringAttribute{Required: true, Description: "Channel display name."},
			"enable_anr":    schema.BoolAttribute{Optional: true, Description: "Enable Automatic Network Replenishment (ANR)."},
			"enable_timing": schema.BoolAttribute{Optional: true, Description: "Sync camera clock with NVR."},
		},
	}
}

func (r *channelResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.client = configureClient(req, resp)
}

func (r *channelResource) endpoint(id int64) string {
	return fmt.Sprintf("/ISAPI/ContentMgmt/InputProxy/channels/%d", id)
}

func (r *channelResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan channelModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	r.apply(ctx, &plan, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	plan.ID = types.StringValue(strconv.FormatInt(plan.ChannelID.ValueInt64(), 10))
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *channelResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state channelModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	importAll := state.Name.IsNull()
	doc, err := r.client.GetXML(ctx, r.endpoint(state.ChannelID.ValueInt64()))
	if err != nil {
		resp.Diagnostics.AddError("Failed to read channel", err.Error())
		return
	}
	readString(doc, "name", &state.Name, true)
	readBool(doc, "enableAnr", &state.EnableANR, importAll, &resp.Diagnostics)
	readBool(doc, "enableTiming", &state.EnableTiming, importAll, &resp.Diagnostics)
	state.ID = types.StringValue(strconv.FormatInt(state.ChannelID.ValueInt64(), 10))
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *channelResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan channelModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	r.apply(ctx, &plan, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	plan.ID = types.StringValue(strconv.FormatInt(plan.ChannelID.ValueInt64(), 10))
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *channelResource) Delete(_ context.Context, _ resource.DeleteRequest, _ *resource.DeleteResponse) {
}

func (r *channelResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	n, err := strconv.ParseInt(req.ID, 10, 64)
	if err != nil {
		resp.Diagnostics.AddError("Invalid channel ID", fmt.Sprintf("Expected integer channel ID, got %q: %v", req.ID, err))
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), req.ID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("channel_id"), n)...)
}

func (r *channelResource) apply(ctx context.Context, plan *channelModel, diags *diag.Diagnostics) {
	ep := r.endpoint(plan.ChannelID.ValueInt64())
	res, err := r.client.PatchXML(ctx, ep, func(doc *client.XMLNode) (bool, error) {
		var changed bool
		setOptString(doc, "name", plan.Name, &changed)
		setOptBool(doc, "enableAnr", plan.EnableANR, &changed)
		setOptBool(doc, "enableTiming", plan.EnableTiming, &changed)
		return changed, nil
	})
	if err != nil {
		diags.AddError("Failed to update channel", err.Error())
		return
	}
	warnIfRebootRequired(res, ep, diags)
	if res.Changed {
		verifyString(res.Doc, "name", "name", plan.Name, diags)
		verifyBool(res.Doc, "enableAnr", "enable_anr", plan.EnableANR, diags)
		verifyBool(res.Doc, "enableTiming", "enable_timing", plan.EnableTiming, diags)
	}
}
