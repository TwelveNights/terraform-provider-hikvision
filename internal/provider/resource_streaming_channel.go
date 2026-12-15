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
	_ resource.Resource                = &streamingChannelResource{}
	_ resource.ResourceWithConfigure   = &streamingChannelResource{}
	_ resource.ResourceWithImportState = &streamingChannelResource{}
)

type streamingChannelResource struct {
	client *client.Client
}

type streamingChannelModel struct {
	ID             types.String `tfsdk:"id"`
	StreamID       types.Int64  `tfsdk:"stream_id"`
	VideoCodec     types.String `tfsdk:"video_codec"`
	Width          types.Int64  `tfsdk:"width"`
	Height         types.Int64  `tfsdk:"height"`
	QualityControl types.String `tfsdk:"quality_control"`
	FixedQuality   types.Int64  `tfsdk:"fixed_quality"`
	VBRUpperCap    types.Int64  `tfsdk:"vbr_upper_cap"`
	MaxFrameRate   types.Int64  `tfsdk:"max_frame_rate"`
	GovLength      types.Int64  `tfsdk:"gov_length"`
	SmartCodec     types.Bool   `tfsdk:"smart_codec"`
	AudioEnabled   types.Bool   `tfsdk:"audio_enabled"`
	AudioCodec     types.String `tfsdk:"audio_codec"`
}

func NewStreamingChannelResource() resource.Resource { return &streamingChannelResource{} }

func (r *streamingChannelResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_streaming_channel"
}

func (r *streamingChannelResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages a camera stream's encoding settings (/ISAPI/ContentMgmt/StreamingProxy/channels/{stream_id}).",
		Attributes: map[string]schema.Attribute{
			"id": idAttribute(),
			"stream_id": schema.Int64Attribute{
				Required:      true,
				Description:   "Stream ID (e.g. 101 for ch1 main stream, 102 for ch1 sub-stream, 201 for ch2 main).",
				PlanModifiers: []planmodifier.Int64{int64planmodifier.RequiresReplace()},
				Validators:    []validator.Int64{int64validator.AtLeast(101)},
			},
			"video_codec": schema.StringAttribute{Optional: true, Description: "Video codec (e.g. H.265, H.264)."},
			"width":       schema.Int64Attribute{Optional: true, Description: "Video width in pixels.", Validators: []validator.Int64{int64validator.AtLeast(1)}},
			"height":      schema.Int64Attribute{Optional: true, Description: "Video height in pixels.", Validators: []validator.Int64{int64validator.AtLeast(1)}},
			"quality_control": schema.StringAttribute{
				Optional:    true,
				Description: "Bitrate control mode: VBR or CBR.",
				Validators:  []validator.String{stringvalidator.OneOf("VBR", "CBR")},
			},
			"fixed_quality":  schema.Int64Attribute{Optional: true, Description: "Video quality level (1-100).", Validators: []validator.Int64{int64validator.Between(1, 100)}},
			"vbr_upper_cap":  schema.Int64Attribute{Optional: true, Description: "Max VBR bitrate in kbps.", Validators: []validator.Int64{int64validator.AtLeast(32)}},
			"max_frame_rate": schema.Int64Attribute{Optional: true, Description: "Max frame rate (0 = full, otherwise fps * 100).", Validators: []validator.Int64{int64validator.AtLeast(0)}},
			"gov_length":     schema.Int64Attribute{Optional: true, Description: "I-frame interval (GOP length).", Validators: []validator.Int64{int64validator.AtLeast(1)}},
			"smart_codec":    schema.BoolAttribute{Optional: true, Description: "Enable H.265+/H.264+ SmartCodec."},
			"audio_enabled":  schema.BoolAttribute{Optional: true, Description: "Include audio in stream."},
			"audio_codec":    schema.StringAttribute{Optional: true, Description: "Audio codec (e.g. G.711ulaw, G.711alaw, AAC)."},
		},
	}
}

func (r *streamingChannelResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.client = configureClient(req, resp)
}

func (r *streamingChannelResource) endpoint(id int64) string {
	return fmt.Sprintf("/ISAPI/ContentMgmt/StreamingProxy/channels/%d", id)
}

func (r *streamingChannelResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan streamingChannelModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	r.apply(ctx, &plan, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	plan.ID = types.StringValue(strconv.FormatInt(plan.StreamID.ValueInt64(), 10))
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *streamingChannelResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state streamingChannelModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	importAll := state.VideoCodec.IsNull() && state.Width.IsNull() && state.Height.IsNull() &&
		state.QualityControl.IsNull() && state.FixedQuality.IsNull() && state.VBRUpperCap.IsNull() &&
		state.MaxFrameRate.IsNull() && state.GovLength.IsNull() && state.SmartCodec.IsNull() &&
		state.AudioEnabled.IsNull() && state.AudioCodec.IsNull()

	doc, err := r.client.GetXML(ctx, r.endpoint(state.StreamID.ValueInt64()))
	if err != nil {
		resp.Diagnostics.AddError("Failed to read streaming channel", err.Error())
		return
	}
	readString(doc, "Video/videoCodecType", &state.VideoCodec, importAll)
	readInt64(doc, "Video/videoResolutionWidth", &state.Width, importAll, &resp.Diagnostics)
	readInt64(doc, "Video/videoResolutionHeight", &state.Height, importAll, &resp.Diagnostics)
	readString(doc, "Video/videoQualityControlType", &state.QualityControl, importAll)
	readInt64(doc, "Video/fixedQuality", &state.FixedQuality, importAll, &resp.Diagnostics)
	readInt64(doc, "Video/vbrUpperCap", &state.VBRUpperCap, importAll, &resp.Diagnostics)
	readInt64(doc, "Video/maxFrameRate", &state.MaxFrameRate, importAll, &resp.Diagnostics)
	readInt64(doc, "Video/GovLength", &state.GovLength, importAll, &resp.Diagnostics)
	readBool(doc, "Video/SmartCodec/enabled", &state.SmartCodec, importAll, &resp.Diagnostics)
	readBool(doc, "Audio/enabled", &state.AudioEnabled, importAll, &resp.Diagnostics)
	readString(doc, "Audio/audioCompressionType", &state.AudioCodec, importAll)
	state.ID = types.StringValue(strconv.FormatInt(state.StreamID.ValueInt64(), 10))
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *streamingChannelResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan streamingChannelModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	r.apply(ctx, &plan, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	plan.ID = types.StringValue(strconv.FormatInt(plan.StreamID.ValueInt64(), 10))
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *streamingChannelResource) Delete(_ context.Context, _ resource.DeleteRequest, _ *resource.DeleteResponse) {
}

func (r *streamingChannelResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	n, err := strconv.ParseInt(req.ID, 10, 64)
	if err != nil {
		resp.Diagnostics.AddError("Invalid stream ID", fmt.Sprintf("Expected integer stream ID, got %q: %v", req.ID, err))
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), req.ID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("stream_id"), n)...)
}

func (r *streamingChannelResource) apply(ctx context.Context, plan *streamingChannelModel, diags *diag.Diagnostics) {
	ep := r.endpoint(plan.StreamID.ValueInt64())
	res, err := r.client.PatchXML(ctx, ep, func(doc *client.XMLNode) (bool, error) {
		var changed bool
		setOptString(doc, "Video/videoCodecType", plan.VideoCodec, &changed)
		setOptInt64(doc, "Video/videoResolutionWidth", plan.Width, &changed)
		setOptInt64(doc, "Video/videoResolutionHeight", plan.Height, &changed)
		setOptString(doc, "Video/videoQualityControlType", plan.QualityControl, &changed)
		setOptInt64(doc, "Video/fixedQuality", plan.FixedQuality, &changed)
		setOptInt64(doc, "Video/vbrUpperCap", plan.VBRUpperCap, &changed)
		setOptInt64(doc, "Video/maxFrameRate", plan.MaxFrameRate, &changed)
		setOptInt64(doc, "Video/GovLength", plan.GovLength, &changed)
		setOptBool(doc, "Video/SmartCodec/enabled", plan.SmartCodec, &changed)
		setOptBool(doc, "Audio/enabled", plan.AudioEnabled, &changed)
		setOptString(doc, "Audio/audioCompressionType", plan.AudioCodec, &changed)
		return changed, nil
	})
	if err != nil {
		diags.AddError("Failed to update streaming channel", err.Error())
		return
	}
	warnIfRebootRequired(res, ep, diags)
	if res.Changed {
		verifyString(res.Doc, "Video/videoCodecType", "video_codec", plan.VideoCodec, diags)
		verifyInt64(res.Doc, "Video/videoResolutionWidth", "width", plan.Width, diags)
		verifyInt64(res.Doc, "Video/videoResolutionHeight", "height", plan.Height, diags)
		verifyString(res.Doc, "Video/videoQualityControlType", "quality_control", plan.QualityControl, diags)
		verifyInt64(res.Doc, "Video/fixedQuality", "fixed_quality", plan.FixedQuality, diags)
		verifyInt64(res.Doc, "Video/vbrUpperCap", "vbr_upper_cap", plan.VBRUpperCap, diags)
		verifyInt64(res.Doc, "Video/maxFrameRate", "max_frame_rate", plan.MaxFrameRate, diags)
		verifyInt64(res.Doc, "Video/GovLength", "gov_length", plan.GovLength, diags)
		verifyBool(res.Doc, "Video/SmartCodec/enabled", "smart_codec", plan.SmartCodec, diags)
		verifyBool(res.Doc, "Audio/enabled", "audio_enabled", plan.AudioEnabled, diags)
		verifyString(res.Doc, "Audio/audioCompressionType", "audio_codec", plan.AudioCodec, diags)
	}
}
