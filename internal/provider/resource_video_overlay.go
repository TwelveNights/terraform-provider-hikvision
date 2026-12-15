package provider

import (
	"context"
	"fmt"
	"strconv"

	"github.com/TwelveNights/terraform-provider-hikvision/internal/client"
	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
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
	_ resource.Resource                = &videoOverlayResource{}
	_ resource.ResourceWithConfigure   = &videoOverlayResource{}
	_ resource.ResourceWithImportState = &videoOverlayResource{}
)

type videoOverlayResource struct {
	client *client.Client
}

type videoOverlayModel struct {
	ID                 types.String `tfsdk:"id"`
	ChannelID          types.Int64  `tfsdk:"channel_id"`
	DateTimeEnabled    types.Bool   `tfsdk:"date_time_enabled"`
	DateStyle          types.String `tfsdk:"date_style"`
	TimeStyle          types.String `tfsdk:"time_style"`
	DisplayWeek        types.Bool   `tfsdk:"display_week"`
	ChannelNameEnabled types.Bool   `tfsdk:"channel_name_enabled"`
}

func NewVideoOverlayResource() resource.Resource { return &videoOverlayResource{} }

func (r *videoOverlayResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_video_overlay"
}

func (r *videoOverlayResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages a camera's OSD overlays (/ISAPI/ContentMgmt/InputProxy/channels/{channel_id}/video/overlays).",
		Attributes: map[string]schema.Attribute{
			"id": idAttribute(),
			"channel_id": schema.Int64Attribute{
				Required:      true,
				Description:   "1-based camera channel ID.",
				PlanModifiers: []planmodifier.Int64{int64planmodifier.RequiresReplace()},
				Validators:    []validator.Int64{int64validator.AtLeast(1)},
			},
			"date_time_enabled": schema.BoolAttribute{Optional: true, Description: "Show date/time OSD."},
			"date_style":        schema.StringAttribute{Optional: true, Description: "Date format (e.g. MM-DD-YYYY, YYYY-MM-DD, DD-MM-YYYY)."},
			"time_style": schema.StringAttribute{
				Optional:    true,
				Description: "Time format: 24hour or 12hour.",
				Validators:  []validator.String{stringvalidator.OneOf("24hour", "12hour")},
			},
			"display_week":         schema.BoolAttribute{Optional: true, Description: "Show day of week on OSD."},
			"channel_name_enabled": schema.BoolAttribute{Optional: true, Description: "Show channel name OSD."},
		},
	}
}

func (r *videoOverlayResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.client = configureClient(req, resp)
}

func (r *videoOverlayResource) endpoint(id int64) string {
	return fmt.Sprintf("/ISAPI/ContentMgmt/InputProxy/channels/%d/video/overlays", id)
}

func (r *videoOverlayResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan videoOverlayModel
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

func (r *videoOverlayResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state videoOverlayModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	importAll := state.DateTimeEnabled.IsNull() && state.DateStyle.IsNull() &&
		state.TimeStyle.IsNull() && state.DisplayWeek.IsNull() && state.ChannelNameEnabled.IsNull()

	doc, err := r.client.GetXML(ctx, r.endpoint(state.ChannelID.ValueInt64()))
	if err != nil {
		resp.Diagnostics.AddError("Failed to read video overlay", err.Error())
		return
	}
	readBool(doc, "DateTimeOverlay/enabled", &state.DateTimeEnabled, importAll, &resp.Diagnostics)
	readString(doc, "DateTimeOverlay/dateStyle", &state.DateStyle, importAll)
	readString(doc, "DateTimeOverlay/timeStyle", &state.TimeStyle, importAll)
	readBool(doc, "DateTimeOverlay/displayWeek", &state.DisplayWeek, importAll, &resp.Diagnostics)
	readBool(doc, "channelNameOverlay/enabled", &state.ChannelNameEnabled, importAll, &resp.Diagnostics)
	state.ID = types.StringValue(strconv.FormatInt(state.ChannelID.ValueInt64(), 10))
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *videoOverlayResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan videoOverlayModel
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

func (r *videoOverlayResource) Delete(_ context.Context, _ resource.DeleteRequest, _ *resource.DeleteResponse) {
}

func (r *videoOverlayResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	n, err := strconv.ParseInt(req.ID, 10, 64)
	if err != nil {
		resp.Diagnostics.AddError("Invalid channel ID", fmt.Sprintf("Expected integer channel ID, got %q: %v", req.ID, err))
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), req.ID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("channel_id"), n)...)
}

func (r *videoOverlayResource) apply(ctx context.Context, plan *videoOverlayModel, diags *diag.Diagnostics) {
	ep := r.endpoint(plan.ChannelID.ValueInt64())
	res, err := r.client.PatchXML(ctx, ep, func(doc *client.XMLNode) (bool, error) {
		var changed bool
		setOptBool(doc, "DateTimeOverlay/enabled", plan.DateTimeEnabled, &changed)
		setOptString(doc, "DateTimeOverlay/dateStyle", plan.DateStyle, &changed)
		setOptString(doc, "DateTimeOverlay/timeStyle", plan.TimeStyle, &changed)
		setOptBool(doc, "DateTimeOverlay/displayWeek", plan.DisplayWeek, &changed)
		setOptBool(doc, "channelNameOverlay/enabled", plan.ChannelNameEnabled, &changed)
		return changed, nil
	})
	if err != nil {
		diags.AddError("Failed to update video overlay", err.Error())
		return
	}
	warnIfRebootRequired(res, ep, diags)
	if res.Changed {
		verifyBool(res.Doc, "DateTimeOverlay/enabled", "date_time_enabled", plan.DateTimeEnabled, diags)
		verifyString(res.Doc, "DateTimeOverlay/dateStyle", "date_style", plan.DateStyle, diags)
		verifyString(res.Doc, "DateTimeOverlay/timeStyle", "time_style", plan.TimeStyle, diags)
		verifyBool(res.Doc, "DateTimeOverlay/displayWeek", "display_week", plan.DisplayWeek, diags)
		verifyBool(res.Doc, "channelNameOverlay/enabled", "channel_name_enabled", plan.ChannelNameEnabled, diags)
	}
}
