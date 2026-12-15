package provider

import (
	"context"
	"regexp"

	"github.com/TwelveNights/terraform-provider-hikvision/internal/client"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var (
	_ datasource.DataSource              = &isapiXMLDataSource{}
	_ datasource.DataSourceWithConfigure = &isapiXMLDataSource{}
)

type isapiXMLDataSource struct {
	client *client.Client
}

type isapiXMLDataSourceModel struct {
	ID     types.String `tfsdk:"id"`
	Path   types.String `tfsdk:"path"`
	Paths  types.List   `tfsdk:"paths"`
	Values types.Map    `tfsdk:"values"`
}

func NewISAPIXMLDataSource() datasource.DataSource { return &isapiXMLDataSource{} }

func (d *isapiXMLDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_isapi_xml"
}

func (d *isapiXMLDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Reads selected slash-separated XML element values from any Hikvision ISAPI endpoint.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{Computed: true},
			"path": schema.StringAttribute{
				Required:    true,
				Description: "ISAPI endpoint path (e.g. /ISAPI/System/time).",
				Validators: []validator.String{
					stringvalidator.RegexMatches(regexp.MustCompile(`^/ISAPI/.+`), "must start with /ISAPI/"),
				},
			},
			"paths": schema.ListAttribute{
				Required:    true,
				ElementType: types.StringType,
				Description: "Slash-separated XML element paths relative to the root element to read.",
			},
			"values": schema.MapAttribute{
				Computed:    true,
				ElementType: types.StringType,
				Description: "Map of requested XML element paths to their current string values.",
			},
		},
	}
}

func (d *isapiXMLDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = configureDataSourceClient(req, resp)
}

func (d *isapiXMLDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var cfg isapiXMLDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}

	var elemPaths []string
	resp.Diagnostics.Append(cfg.Paths.ElementsAs(ctx, &elemPaths, false)...)
	if resp.Diagnostics.HasError() {
		return
	}

	doc, err := d.client.GetXML(ctx, cfg.Path.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Failed to read ISAPI XML", err.Error())
		return
	}

	vals := make(map[string]string, len(elemPaths))
	for _, p := range elemPaths {
		if v, ok := doc.Get(p); ok {
			vals[p] = v
		}
	}
	m, diags := types.MapValueFrom(ctx, types.StringType, vals)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	cfg.ID = cfg.Path
	cfg.Values = m
	resp.Diagnostics.Append(resp.State.Set(ctx, &cfg)...)
}
