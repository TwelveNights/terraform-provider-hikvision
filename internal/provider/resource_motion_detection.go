package provider

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/TwelveNights/terraform-provider-hikvision/internal/client"
	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var (
	_ resource.Resource                = &motionDetectionResource{}
	_ resource.ResourceWithConfigure   = &motionDetectionResource{}
	_ resource.ResourceWithImportState = &motionDetectionResource{}
)

type motionDetectionResource struct {
	client *client.Client
}

type motionDetectionModel struct {
	ID               types.String `tfsdk:"id"`
	ChannelID        types.Int64  `tfsdk:"channel_id"`
	ChannelType      types.String `tfsdk:"channel_type"`
	Enabled          types.Bool   `tfsdk:"enabled"`
	EnableHighlight  types.Bool   `tfsdk:"enable_highlight"`
	SensitivityLevel types.Int64  `tfsdk:"sensitivity_level"`
	TargetType       types.String `tfsdk:"target_type"`
	SamplingInterval types.Int64  `tfsdk:"sampling_interval"`
	StartTriggerTime types.Int64  `tfsdk:"start_trigger_time"`
	EndTriggerTime   types.Int64  `tfsdk:"end_trigger_time"`
}

func NewMotionDetectionResource() resource.Resource { return &motionDetectionResource{} }

func (r *motionDetectionResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_motion_detection"
}

func (r *motionDetectionResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages motion detection (VMD) settings for an NVR digital channel (/ISAPI/ContentMgmt/InputProxy/channels/{channel_id}/video/motionDetection) or standalone/analog channel (/ISAPI/System/Video/inputs/channels/{channel_id}/motionDetection).",
		Attributes: map[string]schema.Attribute{
			"id": idAttribute(),
			"channel_id": schema.Int64Attribute{
				Required:      true,
				Description:   "1-based camera channel ID.",
				PlanModifiers: []planmodifier.Int64{int64planmodifier.RequiresReplace()},
				Validators:    []validator.Int64{int64validator.AtLeast(1)},
			},
			"channel_type": schema.StringAttribute{
				Optional:      true,
				Computed:      true,
				Default:       stringdefault.StaticString("digital"),
				Description:   "Endpoint variant: digital (default; NVR InputProxy) or analog (standalone camera / analog input).",
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
				Validators:    []validator.String{stringvalidator.OneOf("digital", "analog")},
			},
			"enabled":          schema.BoolAttribute{Required: true, Description: "Enable motion detection on this channel."},
			"enable_highlight": schema.BoolAttribute{Optional: true, Description: "Enable dynamic motion highlight overlay."},
			"sensitivity_level": schema.Int64Attribute{
				Optional:    true,
				Description: "Motion detection sensitivity (0-100).",
				Validators:  []validator.Int64{int64validator.Between(0, 100)},
			},
			"target_type":        schema.StringAttribute{Optional: true, Description: "Smart target filter (e.g. human, vehicle, or human,vehicle)."},
			"sampling_interval":  schema.Int64Attribute{Optional: true, Description: "Sampling interval in seconds.", Validators: []validator.Int64{int64validator.AtLeast(1)}},
			"start_trigger_time": schema.Int64Attribute{Optional: true, Description: "Start trigger threshold in milliseconds.", Validators: []validator.Int64{int64validator.AtLeast(0)}},
			"end_trigger_time":   schema.Int64Attribute{Optional: true, Description: "End trigger threshold in milliseconds.", Validators: []validator.Int64{int64validator.AtLeast(0)}},
		},
	}
}

func (r *motionDetectionResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.client = configureClient(req, resp)
}

func (r *motionDetectionResource) endpoint(id int64, chType string) string {
	if chType == "analog" {
		return fmt.Sprintf("/ISAPI/System/Video/inputs/channels/%d/motionDetection", id)
	}
	return fmt.Sprintf("/ISAPI/ContentMgmt/InputProxy/channels/%d/video/motionDetection", id)
}

func (r *motionDetectionResource) resourceID(id int64, chType string) string {
	if chType == "" {
		chType = "digital"
	}
	return fmt.Sprintf("%s:%d", chType, id)
}

func motionTargetTypePath(doc *client.XMLNode) string {
	if doc.Has("MotionDetectionLayout/targetType") {
		return "MotionDetectionLayout/targetType"
	}
	if doc.Has("MotionDetectionLayout/layout/targetType") {
		return "MotionDetectionLayout/layout/targetType"
	}
	return "MotionDetectionLayout/targetType"
}

func (r *motionDetectionResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan motionDetectionModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	r.apply(ctx, &plan, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	plan.ID = types.StringValue(r.resourceID(plan.ChannelID.ValueInt64(), plan.ChannelType.ValueString()))
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *motionDetectionResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state motionDetectionModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	chType := state.ChannelType.ValueString()
	if chType == "" {
		chType = "digital"
		state.ChannelType = types.StringValue(chType)
	}
	importAll := state.Enabled.IsNull()

	doc, err := r.client.GetXML(ctx, r.endpoint(state.ChannelID.ValueInt64(), chType))
	if err != nil {
		resp.Diagnostics.AddError("Failed to read motion detection", err.Error())
		return
	}
	readBool(doc, "enabled", &state.Enabled, true, &resp.Diagnostics)
	readBool(doc, "enableHighlight", &state.EnableHighlight, importAll, &resp.Diagnostics)
	readInt64(doc, "MotionDetectionLayout/sensitivityLevel", &state.SensitivityLevel, importAll, &resp.Diagnostics)
	readString(doc, motionTargetTypePath(doc), &state.TargetType, importAll)
	readInt64(doc, "samplingInterval", &state.SamplingInterval, importAll, &resp.Diagnostics)
	readInt64(doc, "startTriggerTime", &state.StartTriggerTime, importAll, &resp.Diagnostics)
	readInt64(doc, "endTriggerTime", &state.EndTriggerTime, importAll, &resp.Diagnostics)
	state.ID = types.StringValue(r.resourceID(state.ChannelID.ValueInt64(), chType))
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *motionDetectionResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan motionDetectionModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	r.apply(ctx, &plan, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	plan.ID = types.StringValue(r.resourceID(plan.ChannelID.ValueInt64(), plan.ChannelType.ValueString()))
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *motionDetectionResource) Delete(_ context.Context, _ resource.DeleteRequest, _ *resource.DeleteResponse) {
}

func (r *motionDetectionResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	chType := "digital"
	rawID := req.ID
	if parts := strings.SplitN(req.ID, ":", 2); len(parts) == 2 {
		chType = parts[0]
		rawID = parts[1]
	}
	if chType != "digital" && chType != "analog" {
		resp.Diagnostics.AddError("Invalid channel_type in import ID", fmt.Sprintf("Expected 'digital:<id>', 'analog:<id>', or '<id>', got %q", req.ID))
		return
	}
	n, err := strconv.ParseInt(rawID, 10, 64)
	if err != nil {
		resp.Diagnostics.AddError("Invalid channel ID", fmt.Sprintf("Expected integer channel ID in %q: %v", req.ID, err))
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), r.resourceID(n, chType))...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("channel_type"), chType)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("channel_id"), n)...)
}

func (r *motionDetectionResource) apply(ctx context.Context, plan *motionDetectionModel, diags *diag.Diagnostics) {
	ep := r.endpoint(plan.ChannelID.ValueInt64(), plan.ChannelType.ValueString())
	res, err := r.client.PatchXML(ctx, ep, func(doc *client.XMLNode) (bool, error) {
		var changed bool
		setOptBool(doc, "enabled", plan.Enabled, &changed)
		setOptBool(doc, "enableHighlight", plan.EnableHighlight, &changed)
		setOptInt64(doc, "MotionDetectionLayout/sensitivityLevel", plan.SensitivityLevel, &changed)
		setOptString(doc, motionTargetTypePath(doc), plan.TargetType, &changed)
		setOptInt64(doc, "samplingInterval", plan.SamplingInterval, &changed)
		setOptInt64(doc, "startTriggerTime", plan.StartTriggerTime, &changed)
		setOptInt64(doc, "endTriggerTime", plan.EndTriggerTime, &changed)
		return changed, nil
	})
	if err != nil {
		diags.AddError("Failed to update motion detection", err.Error())
		return
	}
	warnIfRebootRequired(res, ep, diags)
	if res.Changed {
		verifyBool(res.Doc, "enabled", "enabled", plan.Enabled, diags)
		verifyBool(res.Doc, "enableHighlight", "enable_highlight", plan.EnableHighlight, diags)
		verifyInt64(res.Doc, "MotionDetectionLayout/sensitivityLevel", "sensitivity_level", plan.SensitivityLevel, diags)
		verifyString(res.Doc, motionTargetTypePath(res.Doc), "target_type", plan.TargetType, diags)
		verifyInt64(res.Doc, "samplingInterval", "sampling_interval", plan.SamplingInterval, diags)
		verifyInt64(res.Doc, "startTriggerTime", "start_trigger_time", plan.StartTriggerTime, diags)
		verifyInt64(res.Doc, "endTriggerTime", "end_trigger_time", plan.EndTriggerTime, diags)
	}
}
