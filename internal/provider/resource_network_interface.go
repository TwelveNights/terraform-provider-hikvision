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
	_ resource.Resource                = &networkInterfaceResource{}
	_ resource.ResourceWithConfigure   = &networkInterfaceResource{}
	_ resource.ResourceWithImportState = &networkInterfaceResource{}
)

type networkInterfaceResource struct {
	client *client.Client
}

type networkInterfaceModel struct {
	ID                 types.String `tfsdk:"id"`
	InterfaceID        types.Int64  `tfsdk:"interface_id"`
	AddressingType     types.String `tfsdk:"addressing_type"`
	IPAddress          types.String `tfsdk:"ip_address"`
	SubnetMask         types.String `tfsdk:"subnet_mask"`
	DefaultGateway     types.String `tfsdk:"default_gateway"`
	PrimaryDNS         types.String `tfsdk:"primary_dns"`
	SecondaryDNS       types.String `tfsdk:"secondary_dns"`
	IPv6AddressingType types.String `tfsdk:"ipv6_addressing_type"`
	UPnPEnabled        types.Bool   `tfsdk:"upnp_enabled"`
	ZeroconfEnabled    types.Bool   `tfsdk:"zeroconf_enabled"`
	AutoNegotiation    types.Bool   `tfsdk:"auto_negotiation"`
	MTU                types.Int64  `tfsdk:"mtu"`
}

func NewNetworkInterfaceResource() resource.Resource { return &networkInterfaceResource{} }

func (r *networkInterfaceResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_network_interface"
}

func (r *networkInterfaceResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages a device network interface (/ISAPI/System/Network/interfaces/{interface_id}), including DNS, UPnP, Zeroconf, IPv6 mode, and MTU. Note: changing ip_address, subnet_mask, or default_gateway can disconnect the active management session.",
		Attributes: map[string]schema.Attribute{
			"id": idAttribute(),
			"interface_id": schema.Int64Attribute{
				Required:      true,
				Description:   "1-based network interface ID (typically 1).",
				PlanModifiers: []planmodifier.Int64{int64planmodifier.RequiresReplace()},
				Validators:    []validator.Int64{int64validator.AtLeast(1)},
			},
			"addressing_type": schema.StringAttribute{
				Optional:    true,
				Description: "IPv4 addressing mode: static or dynamic (DHCP).",
				Validators:  []validator.String{stringvalidator.OneOf("static", "dynamic")},
			},
			"ip_address":      schema.StringAttribute{Optional: true, Description: "Static IPv4 address."},
			"subnet_mask":     schema.StringAttribute{Optional: true, Description: "IPv4 subnet mask."},
			"default_gateway": schema.StringAttribute{Optional: true, Description: "IPv4 default gateway."},
			"primary_dns":     schema.StringAttribute{Optional: true, Description: "Primary DNS server IPv4 address."},
			"secondary_dns":   schema.StringAttribute{Optional: true, Description: "Secondary DNS server IPv4 address."},
			"ipv6_addressing_type": schema.StringAttribute{
				Optional:    true,
				Description: "IPv6 addressing mode: ra, dhcp, or manual.",
				Validators:  []validator.String{stringvalidator.OneOf("ra", "dhcp", "manual")},
			},
			"upnp_enabled":     schema.BoolAttribute{Optional: true, Description: "Enable UPnP discovery / port mapping."},
			"zeroconf_enabled": schema.BoolAttribute{Optional: true, Description: "Enable Zeroconf / mDNS discovery."},
			"auto_negotiation": schema.BoolAttribute{Optional: true, Description: "Enable Ethernet link auto-negotiation."},
			"mtu": schema.Int64Attribute{
				Optional:    true,
				Description: "Interface MTU in bytes (500-1500).",
				Validators:  []validator.Int64{int64validator.Between(500, 1500)},
			},
		},
	}
}

func (r *networkInterfaceResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.client = configureClient(req, resp)
}

func (r *networkInterfaceResource) endpoint(id int64) string {
	return fmt.Sprintf("/ISAPI/System/Network/interfaces/%d", id)
}

func (r *networkInterfaceResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan networkInterfaceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	r.apply(ctx, &plan, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	plan.ID = types.StringValue(strconv.FormatInt(plan.InterfaceID.ValueInt64(), 10))
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *networkInterfaceResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state networkInterfaceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	importAll := state.AddressingType.IsNull() && state.IPAddress.IsNull() &&
		state.SubnetMask.IsNull() && state.DefaultGateway.IsNull() &&
		state.PrimaryDNS.IsNull() && state.SecondaryDNS.IsNull() &&
		state.IPv6AddressingType.IsNull() && state.UPnPEnabled.IsNull() &&
		state.ZeroconfEnabled.IsNull() && state.AutoNegotiation.IsNull() && state.MTU.IsNull()

	doc, err := r.client.GetXML(ctx, r.endpoint(state.InterfaceID.ValueInt64()))
	if err != nil {
		resp.Diagnostics.AddError("Failed to read network interface", err.Error())
		return
	}
	readString(doc, "IPAddress/addressingType", &state.AddressingType, importAll)
	readString(doc, "IPAddress/ipAddress", &state.IPAddress, importAll)
	readString(doc, "IPAddress/subnetMask", &state.SubnetMask, importAll)
	readString(doc, "IPAddress/DefaultGateway/ipAddress", &state.DefaultGateway, importAll)
	readString(doc, "IPAddress/PrimaryDNS/ipAddress", &state.PrimaryDNS, importAll)
	readString(doc, "IPAddress/SecondaryDNS/ipAddress", &state.SecondaryDNS, importAll)
	readString(doc, "IPAddress/Ipv6Mode/ipV6AddressingType", &state.IPv6AddressingType, importAll)
	readBool(doc, "Discovery/UPnP/enabled", &state.UPnPEnabled, importAll, &resp.Diagnostics)
	readBool(doc, "Discovery/Zeroconf/enabled", &state.ZeroconfEnabled, importAll, &resp.Diagnostics)
	readBool(doc, "Link/autoNegotiation", &state.AutoNegotiation, importAll, &resp.Diagnostics)
	readInt64(doc, "Link/MTU", &state.MTU, importAll, &resp.Diagnostics)
	state.ID = types.StringValue(strconv.FormatInt(state.InterfaceID.ValueInt64(), 10))
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *networkInterfaceResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan networkInterfaceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	r.apply(ctx, &plan, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	plan.ID = types.StringValue(strconv.FormatInt(plan.InterfaceID.ValueInt64(), 10))
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *networkInterfaceResource) Delete(_ context.Context, _ resource.DeleteRequest, _ *resource.DeleteResponse) {
}

func (r *networkInterfaceResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	n, err := strconv.ParseInt(req.ID, 10, 64)
	if err != nil {
		resp.Diagnostics.AddError("Invalid interface ID", fmt.Sprintf("Expected integer interface ID, got %q: %v", req.ID, err))
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), req.ID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("interface_id"), n)...)
}

func (r *networkInterfaceResource) apply(ctx context.Context, plan *networkInterfaceModel, diags *diag.Diagnostics) {
	ep := r.endpoint(plan.InterfaceID.ValueInt64())
	res, err := r.client.PatchXML(ctx, ep, func(doc *client.XMLNode) (bool, error) {
		var changed bool
		setOptString(doc, "IPAddress/addressingType", plan.AddressingType, &changed)
		setOptString(doc, "IPAddress/ipAddress", plan.IPAddress, &changed)
		setOptString(doc, "IPAddress/subnetMask", plan.SubnetMask, &changed)
		setOptString(doc, "IPAddress/DefaultGateway/ipAddress", plan.DefaultGateway, &changed)
		setOptString(doc, "IPAddress/PrimaryDNS/ipAddress", plan.PrimaryDNS, &changed)
		setOptString(doc, "IPAddress/SecondaryDNS/ipAddress", plan.SecondaryDNS, &changed)
		setOptString(doc, "IPAddress/Ipv6Mode/ipV6AddressingType", plan.IPv6AddressingType, &changed)
		setOptBool(doc, "Discovery/UPnP/enabled", plan.UPnPEnabled, &changed)
		setOptBool(doc, "Discovery/Zeroconf/enabled", plan.ZeroconfEnabled, &changed)
		setOptBool(doc, "Link/autoNegotiation", plan.AutoNegotiation, &changed)
		setOptInt64(doc, "Link/MTU", plan.MTU, &changed)
		return changed, nil
	})
	if err != nil {
		diags.AddError("Failed to update network interface", err.Error())
		return
	}
	warnIfRebootRequired(res, ep, diags)
	if res.Changed {
		verifyString(res.Doc, "IPAddress/addressingType", "addressing_type", plan.AddressingType, diags)
		verifyString(res.Doc, "IPAddress/ipAddress", "ip_address", plan.IPAddress, diags)
		verifyString(res.Doc, "IPAddress/subnetMask", "subnet_mask", plan.SubnetMask, diags)
		verifyString(res.Doc, "IPAddress/DefaultGateway/ipAddress", "default_gateway", plan.DefaultGateway, diags)
		verifyString(res.Doc, "IPAddress/PrimaryDNS/ipAddress", "primary_dns", plan.PrimaryDNS, diags)
		verifyString(res.Doc, "IPAddress/SecondaryDNS/ipAddress", "secondary_dns", plan.SecondaryDNS, diags)
		verifyString(res.Doc, "IPAddress/Ipv6Mode/ipV6AddressingType", "ipv6_addressing_type", plan.IPv6AddressingType, diags)
		verifyBool(res.Doc, "Discovery/UPnP/enabled", "upnp_enabled", plan.UPnPEnabled, diags)
		verifyBool(res.Doc, "Discovery/Zeroconf/enabled", "zeroconf_enabled", plan.ZeroconfEnabled, diags)
		verifyBool(res.Doc, "Link/autoNegotiation", "auto_negotiation", plan.AutoNegotiation, diags)
		verifyInt64(res.Doc, "Link/MTU", "mtu", plan.MTU, diags)
	}
}
