package provider

import (
	"context"
	"regexp"
	"sort"

	"github.com/TwelveNights/terraform-provider-hikvision/internal/client"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var (
	_ resource.Resource                = &isapiXMLResource{}
	_ resource.ResourceWithConfigure   = &isapiXMLResource{}
	_ resource.ResourceWithImportState = &isapiXMLResource{}
)

type isapiXMLResource struct {
	client *client.Client
}

type isapiXMLModel struct {
	ID     types.String `tfsdk:"id"`
	Path   types.String `tfsdk:"path"`
	Fields types.Map    `tfsdk:"fields"`
}

func NewISAPIXMLResource() resource.Resource { return &isapiXMLResource{} }

func (r *isapiXMLResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_isapi_xml"
}

func (r *isapiXMLResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Generic read-modify-write manager for any Hikvision ISAPI XML endpoint. Patches only the specified slash-separated element paths.",
		Attributes: map[string]schema.Attribute{
			"id": idAttribute(),
			"path": schema.StringAttribute{
				Required:      true,
				Description:   "ISAPI endpoint path (e.g. /ISAPI/ContentMgmt/record/tracks/101).",
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
				Validators: []validator.String{
					stringvalidator.RegexMatches(regexp.MustCompile(`^/ISAPI/.+`), "must start with /ISAPI/"),
				},
			},
			"fields": schema.MapAttribute{
				Required:    true,
				ElementType: types.StringType,
				Description: "Map of slash-separated XML element paths (relative to the root element) to their desired string values.",
			},
		},
	}
}

func (r *isapiXMLResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.client = configureClient(req, resp)
}

func (r *isapiXMLResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan isapiXMLModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	r.apply(ctx, &plan, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	plan.ID = plan.Path
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *isapiXMLResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state isapiXMLModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	doc, err := r.client.GetXML(ctx, state.Path.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Failed to read ISAPI XML", err.Error())
		return
	}

	if state.Fields.IsNull() || state.Fields.IsUnknown() {
		empty, diags := types.MapValueFrom(ctx, types.StringType, map[string]string{})
		resp.Diagnostics.Append(diags...)
		if resp.Diagnostics.HasError() {
			return
		}
		state.Fields = empty
		state.ID = state.Path
		resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
		return
	}

	var want map[string]string
	resp.Diagnostics.Append(state.Fields.ElementsAs(ctx, &want, false)...)
	if resp.Diagnostics.HasError() {
		return
	}

	actual := make(map[string]string, len(want))
	for k := range want {
		if v, ok := doc.Get(k); ok {
			actual[k] = v
		}
	}
	m, diags := types.MapValueFrom(ctx, types.StringType, actual)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	state.Fields = m
	state.ID = state.Path
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *isapiXMLResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan isapiXMLModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	r.apply(ctx, &plan, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	plan.ID = plan.Path
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *isapiXMLResource) Delete(_ context.Context, _ resource.DeleteRequest, _ *resource.DeleteResponse) {
}

func (r *isapiXMLResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), req.ID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("path"), req.ID)...)
}

func (r *isapiXMLResource) apply(ctx context.Context, plan *isapiXMLModel, diags *diag.Diagnostics) {
	var fields map[string]string
	diags.Append(plan.Fields.ElementsAs(ctx, &fields, false)...)
	if diags.HasError() {
		return
	}
	keys := make([]string, 0, len(fields))
	for k := range fields {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	ep := plan.Path.ValueString()
	res, err := r.client.PatchXML(ctx, ep, func(doc *client.XMLNode) (bool, error) {
		var changed bool
		for _, k := range keys {
			if doc.Set(k, fields[k]) {
				changed = true
			}
		}
		return changed, nil
	})
	if err != nil {
		diags.AddError("Failed to apply ISAPI XML fields", err.Error())
		return
	}
	warnIfRebootRequired(res, ep, diags)
	if res.Changed {
		for _, k := range keys {
			verifyString(res.Doc, k, "fields."+k, types.StringValue(fields[k]), diags)
		}
	}
}
