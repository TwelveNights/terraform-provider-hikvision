package provider

import (
	"context"
	"strconv"

	"github.com/TwelveNights/terraform-provider-hikvision/internal/client"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var (
	_ datasource.DataSource              = &channelsDataSource{}
	_ datasource.DataSourceWithConfigure = &channelsDataSource{}
)

type channelsDataSource struct {
	client *client.Client
}

type channelItemModel struct {
	ChannelID       types.Int64  `tfsdk:"channel_id"`
	Name            types.String `tfsdk:"name"`
	IPAddress       types.String `tfsdk:"ip_address"`
	ManagePort      types.Int64  `tfsdk:"manage_port"`
	ProxyProtocol   types.String `tfsdk:"proxy_protocol"`
	Model           types.String `tfsdk:"model"`
	SerialNumber    types.String `tfsdk:"serial_number"`
	FirmwareVersion types.String `tfsdk:"firmware_version"`
	Online          types.Bool   `tfsdk:"online"`
}

type channelsDataSourceModel struct {
	ID       types.String       `tfsdk:"id"`
	Channels []channelItemModel `tfsdk:"channels"`
}

func NewChannelsDataSource() datasource.DataSource { return &channelsDataSource{} }

func (d *channelsDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_channels"
}

func (d *channelsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Lists all NVR InputProxy camera channels from /ISAPI/ContentMgmt/InputProxy/channels.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{Computed: true},
			"channels": schema.ListNestedAttribute{
				Computed: true,
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"channel_id":       schema.Int64Attribute{Computed: true},
						"name":             schema.StringAttribute{Computed: true},
						"ip_address":       schema.StringAttribute{Computed: true},
						"manage_port":      schema.Int64Attribute{Computed: true},
						"proxy_protocol":   schema.StringAttribute{Computed: true},
						"model":            schema.StringAttribute{Computed: true},
						"serial_number":    schema.StringAttribute{Computed: true},
						"firmware_version": schema.StringAttribute{Computed: true},
						"online":           schema.BoolAttribute{Computed: true, Description: "True when the NVR reports a camera model or serial number for this channel."},
					},
				},
			},
		},
	}
}

func (d *channelsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = configureDataSourceClient(req, resp)
}

func (d *channelsDataSource) Read(ctx context.Context, _ datasource.ReadRequest, resp *datasource.ReadResponse) {
	doc, err := d.client.GetXML(ctx, "/ISAPI/ContentMgmt/InputProxy/channels")
	if err != nil {
		resp.Diagnostics.AddError("Failed to read /ISAPI/ContentMgmt/InputProxy/channels", err.Error())
		return
	}

	nodes := doc.FindAll("InputProxyChannel")
	items := make([]channelItemModel, 0, len(nodes))
	for _, ch := range nodes {
		idStr, _ := ch.Get("id")
		idNum, _ := strconv.ParseInt(idStr, 10, 64)
		portStr, _ := ch.Get("sourceInputPortDescriptor/managePortNo")
		portNum, _ := strconv.ParseInt(portStr, 10, 64)

		name, _ := ch.Get("name")
		ipAddr, _ := ch.Get("sourceInputPortDescriptor/ipAddress")
		proto, _ := ch.Get("sourceInputPortDescriptor/proxyProtocol")
		model, _ := ch.Get("sourceInputPortDescriptor/model")
		serial, _ := ch.Get("sourceInputPortDescriptor/serialNumber")
		fw, _ := ch.Get("sourceInputPortDescriptor/firmwareVersion")

		items = append(items, channelItemModel{
			ChannelID:       types.Int64Value(idNum),
			Name:            types.StringValue(name),
			IPAddress:       types.StringValue(ipAddr),
			ManagePort:      types.Int64Value(portNum),
			ProxyProtocol:   types.StringValue(proto),
			Model:           types.StringValue(model),
			SerialNumber:    types.StringValue(serial),
			FirmwareVersion: types.StringValue(fw),
			Online:          types.BoolValue(model != "" || serial != ""),
		})
	}

	state := channelsDataSourceModel{
		ID:       types.StringValue("channels"),
		Channels: items,
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}
