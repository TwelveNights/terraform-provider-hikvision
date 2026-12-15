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
	_ resource.Resource                = &recordTrackResource{}
	_ resource.ResourceWithConfigure   = &recordTrackResource{}
	_ resource.ResourceWithImportState = &recordTrackResource{}
)

type recordTrackResource struct {
	client *client.Client
}

type recordTrackModel struct {
	ID                   types.String `tfsdk:"id"`
	TrackID              types.Int64  `tfsdk:"track_id"`
	Enabled              types.Bool   `tfsdk:"enabled"`
	Duration             types.String `tfsdk:"duration"`
	DefaultRecordingMode types.String `tfsdk:"default_recording_mode"`
	EnableSchedule       types.Bool   `tfsdk:"enable_schedule"`
	SaveAudio            types.Bool   `tfsdk:"save_audio"`
	PreRecordSeconds     types.Int64  `tfsdk:"pre_record_seconds"`
	PostRecordSeconds    types.Int64  `tfsdk:"post_record_seconds"`
}

func NewRecordTrackResource() resource.Resource { return &recordTrackResource{} }

func (r *recordTrackResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_record_track"
}

func (r *recordTrackResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages an NVR recording track's settings (/ISAPI/ContentMgmt/record/tracks/{track_id}).",
		Attributes: map[string]schema.Attribute{
			"id": idAttribute(),
			"track_id": schema.Int64Attribute{
				Required:      true,
				Description:   "Recording track ID (e.g. 101 for channel 1 main stream, 201 for channel 2).",
				PlanModifiers: []planmodifier.Int64{int64planmodifier.RequiresReplace()},
				Validators:    []validator.Int64{int64validator.AtLeast(101)},
			},
			"enabled":  schema.BoolAttribute{Optional: true, Description: "Whether the recording track is enabled."},
			"duration": schema.StringAttribute{Optional: true, Description: "Retention duration in ISO-8601 format (e.g. P0DT0H for unlimited / overwrite)."},
			"default_recording_mode": schema.StringAttribute{
				Optional:    true,
				Description: "Default recording mode (CMR, MOTION, ALARM, EDR, ALARMANDMOTION, or SMART).",
				Validators: []validator.String{
					stringvalidator.OneOf("CMR", "MOTION", "ALARM", "EDR", "ALARMANDMOTION", "SMART"),
				},
			},
			"enable_schedule": schema.BoolAttribute{Optional: true, Description: "Enable scheduled recording on this track."},
			"save_audio":      schema.BoolAttribute{Optional: true, Description: "Record audio alongside video."},
			"pre_record_seconds": schema.Int64Attribute{
				Optional:    true,
				Description: "Pre-event recording buffer in seconds (0-60).",
				Validators:  []validator.Int64{int64validator.Between(0, 60)},
			},
			"post_record_seconds": schema.Int64Attribute{
				Optional:    true,
				Description: "Post-event recording duration in seconds (5-600).",
				Validators:  []validator.Int64{int64validator.Between(5, 600)},
			},
		},
	}
}

func (r *recordTrackResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.client = configureClient(req, resp)
}

func (r *recordTrackResource) endpoint(id int64) string {
	return fmt.Sprintf("/ISAPI/ContentMgmt/record/tracks/%d", id)
}

func (r *recordTrackResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan recordTrackModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	r.apply(ctx, &plan, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	plan.ID = types.StringValue(strconv.FormatInt(plan.TrackID.ValueInt64(), 10))
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *recordTrackResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state recordTrackModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	importAll := state.Enabled.IsNull() && state.Duration.IsNull() &&
		state.DefaultRecordingMode.IsNull() && state.EnableSchedule.IsNull() &&
		state.SaveAudio.IsNull() && state.PreRecordSeconds.IsNull() && state.PostRecordSeconds.IsNull()

	doc, err := r.client.GetXML(ctx, r.endpoint(state.TrackID.ValueInt64()))
	if err != nil {
		resp.Diagnostics.AddError("Failed to read recording track", err.Error())
		return
	}
	readBool(doc, "Enable", &state.Enabled, importAll, &resp.Diagnostics)
	readString(doc, "Duration", &state.Duration, importAll)
	readString(doc, "DefaultRecordingMode", &state.DefaultRecordingMode, importAll)
	readBool(doc, "CustomExtensionList/CustomExtension/enableSchedule", &state.EnableSchedule, importAll, &resp.Diagnostics)
	readBool(doc, "CustomExtensionList/CustomExtension/SaveAudio", &state.SaveAudio, importAll, &resp.Diagnostics)
	readInt64(doc, "CustomExtensionList/CustomExtension/PreRecordTimeSeconds", &state.PreRecordSeconds, importAll, &resp.Diagnostics)
	readInt64(doc, "CustomExtensionList/CustomExtension/PostRecordTimeSeconds", &state.PostRecordSeconds, importAll, &resp.Diagnostics)
	state.ID = types.StringValue(strconv.FormatInt(state.TrackID.ValueInt64(), 10))
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *recordTrackResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan recordTrackModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	r.apply(ctx, &plan, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	plan.ID = types.StringValue(strconv.FormatInt(plan.TrackID.ValueInt64(), 10))
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *recordTrackResource) Delete(_ context.Context, _ resource.DeleteRequest, _ *resource.DeleteResponse) {
}

func (r *recordTrackResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	n, err := strconv.ParseInt(req.ID, 10, 64)
	if err != nil {
		resp.Diagnostics.AddError("Invalid track ID", fmt.Sprintf("Expected integer track ID, got %q: %v", req.ID, err))
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), req.ID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("track_id"), n)...)
}

func (r *recordTrackResource) apply(ctx context.Context, plan *recordTrackModel, diags *diag.Diagnostics) {
	ep := r.endpoint(plan.TrackID.ValueInt64())
	res, err := r.client.PatchXML(ctx, ep, func(doc *client.XMLNode) (bool, error) {
		var changed bool
		setOptBool(doc, "Enable", plan.Enabled, &changed)
		setOptString(doc, "Duration", plan.Duration, &changed)
		setOptString(doc, "DefaultRecordingMode", plan.DefaultRecordingMode, &changed)
		setOptBool(doc, "CustomExtensionList/CustomExtension/enableSchedule", plan.EnableSchedule, &changed)
		setOptBool(doc, "CustomExtensionList/CustomExtension/SaveAudio", plan.SaveAudio, &changed)
		setOptInt64(doc, "CustomExtensionList/CustomExtension/PreRecordTimeSeconds", plan.PreRecordSeconds, &changed)
		setOptInt64(doc, "CustomExtensionList/CustomExtension/PostRecordTimeSeconds", plan.PostRecordSeconds, &changed)
		return changed, nil
	})
	if err != nil {
		diags.AddError("Failed to update recording track", err.Error())
		return
	}
	warnIfRebootRequired(res, ep, diags)
	if res.Changed {
		verifyBool(res.Doc, "Enable", "enabled", plan.Enabled, diags)
		verifyString(res.Doc, "Duration", "duration", plan.Duration, diags)
		verifyString(res.Doc, "DefaultRecordingMode", "default_recording_mode", plan.DefaultRecordingMode, diags)
		verifyBool(res.Doc, "CustomExtensionList/CustomExtension/enableSchedule", "enable_schedule", plan.EnableSchedule, diags)
		verifyBool(res.Doc, "CustomExtensionList/CustomExtension/SaveAudio", "save_audio", plan.SaveAudio, diags)
		verifyInt64(res.Doc, "CustomExtensionList/CustomExtension/PreRecordTimeSeconds", "pre_record_seconds", plan.PreRecordSeconds, diags)
		verifyInt64(res.Doc, "CustomExtensionList/CustomExtension/PostRecordTimeSeconds", "post_record_seconds", plan.PostRecordSeconds, diags)
	}
}
