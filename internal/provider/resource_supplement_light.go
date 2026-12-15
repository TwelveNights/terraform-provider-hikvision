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
	_ resource.Resource                = &supplementLightResource{}
	_ resource.ResourceWithConfigure   = &supplementLightResource{}
	_ resource.ResourceWithImportState = &supplementLightResource{}
)

type supplementLightResource struct {
	client *client.Client
}

type supplementLightModel struct {
	ID                   types.String `tfsdk:"id"`
	ChannelID            types.Int64  `tfsdk:"channel_id"`
	Mode                 types.String `tfsdk:"mode"`
	BrightnessMode       types.String `tfsdk:"brightness_mode"`
	WhiteLightBrightness types.Int64  `tfsdk:"white_light_brightness"`
	IRLightBrightness    types.Int64  `tfsdk:"ir_light_brightness"`
}

func NewSupplementLightResource() resource.Resource { return &supplementLightResource{} }

func (r *supplementLightResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_supplement_light"
}

func (r *supplementLightResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages a camera's supplement light settings (/ISAPI/Image/channels/{channel_id}/supplementLight).",
		Attributes: map[string]schema.Attribute{
			"id": idAttribute(),
			"channel_id": schema.Int64Attribute{
				Required:      true,
				Description:   "1-based camera channel ID.",
				PlanModifiers: []planmodifier.Int64{int64planmodifier.RequiresReplace()},
				Validators:    []validator.Int64{int64validator.AtLeast(1)},
			},
			"mode": schema.StringAttribute{
				Required:    true,
				Description: "Supplement light mode: irLight, eventIntelligence, colorVuWhiteLight, or close.",
				Validators: []validator.String{
					stringvalidator.OneOf("irLight", "eventIntelligence", "colorVuWhiteLight", "close"),
				},
			},
			"brightness_mode": schema.StringAttribute{
				Optional:    true,
				Description: "Brightness regulation mode: auto or manual.",
				Validators:  []validator.String{stringvalidator.OneOf("auto", "manual")},
			},
			"white_light_brightness": schema.Int64Attribute{
				Optional:    true,
				Description: "White light brightness (0-100).",
				Validators:  []validator.Int64{int64validator.Between(0, 100)},
			},
			"ir_light_brightness": schema.Int64Attribute{
				Optional:    true,
				Description: "IR light brightness (0-100).",
				Validators:  []validator.Int64{int64validator.Between(0, 100)},
			},
		},
	}
}

func (r *supplementLightResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.client = configureClient(req, resp)
}

func (r *supplementLightResource) endpoint(id int64) string {
	return fmt.Sprintf("/ISAPI/Image/channels/%d/supplementLight", id)
}

func (r *supplementLightResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan supplementLightModel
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

func (r *supplementLightResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state supplementLightModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	importAll := state.Mode.IsNull()
	doc, err := r.client.GetXML(ctx, r.endpoint(state.ChannelID.ValueInt64()))
	if err != nil {
		resp.Diagnostics.AddError("Failed to read supplement light", err.Error())
		return
	}
	readString(doc, "supplementLightMode", &state.Mode, true)
	readString(doc, "mixedLightBrightnessRegulatMode", &state.BrightnessMode, importAll)
	readInt64(doc, "whiteLightBrightness", &state.WhiteLightBrightness, importAll, &resp.Diagnostics)
	readInt64(doc, "irLightBrightness", &state.IRLightBrightness, importAll, &resp.Diagnostics)
	state.ID = types.StringValue(strconv.FormatInt(state.ChannelID.ValueInt64(), 10))
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *supplementLightResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan supplementLightModel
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

func (r *supplementLightResource) Delete(_ context.Context, _ resource.DeleteRequest, _ *resource.DeleteResponse) {
}

func (r *supplementLightResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	n, err := strconv.ParseInt(req.ID, 10, 64)
	if err != nil {
		resp.Diagnostics.AddError("Invalid channel ID", fmt.Sprintf("Expected integer channel ID, got %q: %v", req.ID, err))
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), req.ID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("channel_id"), n)...)
}

func (r *supplementLightResource) apply(ctx context.Context, plan *supplementLightModel, diags *diag.Diagnostics) {
	ep := r.endpoint(plan.ChannelID.ValueInt64())
	res, err := r.client.PatchXML(ctx, ep, func(doc *client.XMLNode) (bool, error) {
		var changed bool
		setOptString(doc, "supplementLightMode", plan.Mode, &changed)
		setOptString(doc, "mixedLightBrightnessRegulatMode", plan.BrightnessMode, &changed)
		setOptInt64(doc, "whiteLightBrightness", plan.WhiteLightBrightness, &changed)
		setOptInt64(doc, "irLightBrightness", plan.IRLightBrightness, &changed)
		return changed, nil
	})
	if err != nil {
		diags.AddError("Failed to update supplement light", err.Error())
		return
	}
	warnIfRebootRequired(res, ep, diags)
	if res.Changed {
		verifyString(res.Doc, "supplementLightMode", "mode", plan.Mode, diags)
		verifyString(res.Doc, "mixedLightBrightnessRegulatMode", "brightness_mode", plan.BrightnessMode, diags)
		verifyInt64(res.Doc, "whiteLightBrightness", "white_light_brightness", plan.WhiteLightBrightness, diags)
		verifyInt64(res.Doc, "irLightBrightness", "ir_light_brightness", plan.IRLightBrightness, diags)
	}
}
