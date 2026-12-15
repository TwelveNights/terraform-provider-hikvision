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
	_ resource.Resource                = &ircutFilterResource{}
	_ resource.ResourceWithConfigure   = &ircutFilterResource{}
	_ resource.ResourceWithImportState = &ircutFilterResource{}
)

type ircutFilterResource struct {
	client *client.Client
}

type ircutFilterModel struct {
	ID                    types.String `tfsdk:"id"`
	ChannelID             types.Int64  `tfsdk:"channel_id"`
	Mode                  types.String `tfsdk:"mode"`
	NightToDayFilterLevel types.Int64  `tfsdk:"night_to_day_filter_level"`
	NightToDayFilterTime  types.Int64  `tfsdk:"night_to_day_filter_time"`
}

func NewIrcutFilterResource() resource.Resource { return &ircutFilterResource{} }

func (r *ircutFilterResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_ircut_filter"
}

func (r *ircutFilterResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages a camera's day/night IR-cut filter (/ISAPI/Image/channels/{channel_id}/ircutFilter).",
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
				Description: "Day/night switch mode: auto, day, night, or schedule.",
				Validators:  []validator.String{stringvalidator.OneOf("auto", "day", "night", "schedule")},
			},
			"night_to_day_filter_level": schema.Int64Attribute{
				Optional:    true,
				Description: "Sensitivity level (0-7).",
				Validators:  []validator.Int64{int64validator.Between(0, 7)},
			},
			"night_to_day_filter_time": schema.Int64Attribute{
				Optional:    true,
				Description: "Filtering time in seconds (5-120).",
				Validators:  []validator.Int64{int64validator.Between(5, 120)},
			},
		},
	}
}

func (r *ircutFilterResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.client = configureClient(req, resp)
}

func (r *ircutFilterResource) endpoint(id int64) string {
	return fmt.Sprintf("/ISAPI/Image/channels/%d/ircutFilter", id)
}

func (r *ircutFilterResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan ircutFilterModel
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

func (r *ircutFilterResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state ircutFilterModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	importAll := state.Mode.IsNull()
	doc, err := r.client.GetXML(ctx, r.endpoint(state.ChannelID.ValueInt64()))
	if err != nil {
		resp.Diagnostics.AddError("Failed to read IR-cut filter", err.Error())
		return
	}
	readString(doc, "IrcutFilterType", &state.Mode, true)
	readInt64(doc, "nightToDayFilterLevel", &state.NightToDayFilterLevel, importAll, &resp.Diagnostics)
	readInt64(doc, "nightToDayFilterTime", &state.NightToDayFilterTime, importAll, &resp.Diagnostics)
	state.ID = types.StringValue(strconv.FormatInt(state.ChannelID.ValueInt64(), 10))
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *ircutFilterResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan ircutFilterModel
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

func (r *ircutFilterResource) Delete(_ context.Context, _ resource.DeleteRequest, _ *resource.DeleteResponse) {
}

func (r *ircutFilterResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	n, err := strconv.ParseInt(req.ID, 10, 64)
	if err != nil {
		resp.Diagnostics.AddError("Invalid channel ID", fmt.Sprintf("Expected integer channel ID, got %q: %v", req.ID, err))
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), req.ID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("channel_id"), n)...)
}

func (r *ircutFilterResource) apply(ctx context.Context, plan *ircutFilterModel, diags *diag.Diagnostics) {
	ep := r.endpoint(plan.ChannelID.ValueInt64())
	res, err := r.client.PatchXML(ctx, ep, func(doc *client.XMLNode) (bool, error) {
		var changed bool
		setOptString(doc, "IrcutFilterType", plan.Mode, &changed)
		setOptInt64(doc, "nightToDayFilterLevel", plan.NightToDayFilterLevel, &changed)
		setOptInt64(doc, "nightToDayFilterTime", plan.NightToDayFilterTime, &changed)
		return changed, nil
	})
	if err != nil {
		diags.AddError("Failed to update IR-cut filter", err.Error())
		return
	}
	warnIfRebootRequired(res, ep, diags)
	if res.Changed {
		verifyString(res.Doc, "IrcutFilterType", "mode", plan.Mode, diags)
		verifyInt64(res.Doc, "nightToDayFilterLevel", "night_to_day_filter_level", plan.NightToDayFilterLevel, diags)
		verifyInt64(res.Doc, "nightToDayFilterTime", "night_to_day_filter_time", plan.NightToDayFilterTime, diags)
	}
}
