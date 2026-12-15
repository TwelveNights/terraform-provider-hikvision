package provider

import (
	"context"

	"github.com/TwelveNights/terraform-provider-hikvision/internal/client"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var (
	_ datasource.DataSource              = &deviceInfoDataSource{}
	_ datasource.DataSourceWithConfigure = &deviceInfoDataSource{}
)

type deviceInfoDataSource struct {
	client *client.Client
}

type deviceInfoDataSourceModel struct {
	ID                   types.String `tfsdk:"id"`
	DeviceName           types.String `tfsdk:"device_name"`
	DeviceID             types.String `tfsdk:"device_id"`
	Model                types.String `tfsdk:"model"`
	SerialNumber         types.String `tfsdk:"serial_number"`
	MACAddress           types.String `tfsdk:"mac_address"`
	FirmwareVersion      types.String `tfsdk:"firmware_version"`
	FirmwareReleasedDate types.String `tfsdk:"firmware_released_date"`
	DeviceType           types.String `tfsdk:"device_type"`
}

func NewDeviceInfoDataSource() datasource.DataSource { return &deviceInfoDataSource{} }

func (d *deviceInfoDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_device_info"
}

func (d *deviceInfoDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Reads Hikvision device metadata from /ISAPI/System/deviceInfo.",
		Attributes: map[string]schema.Attribute{
			"id":                     schema.StringAttribute{Computed: true},
			"device_name":            schema.StringAttribute{Computed: true},
			"device_id":              schema.StringAttribute{Computed: true},
			"model":                  schema.StringAttribute{Computed: true},
			"serial_number":          schema.StringAttribute{Computed: true},
			"mac_address":            schema.StringAttribute{Computed: true},
			"firmware_version":       schema.StringAttribute{Computed: true},
			"firmware_released_date": schema.StringAttribute{Computed: true},
			"device_type":            schema.StringAttribute{Computed: true},
		},
	}
}

func (d *deviceInfoDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = configureDataSourceClient(req, resp)
}

func (d *deviceInfoDataSource) Read(ctx context.Context, _ datasource.ReadRequest, resp *datasource.ReadResponse) {
	doc, err := d.client.GetXML(ctx, "/ISAPI/System/deviceInfo")
	if err != nil {
		resp.Diagnostics.AddError("Failed to read /ISAPI/System/deviceInfo", err.Error())
		return
	}

	str := func(p string) types.String {
		v, _ := doc.Get(p)
		return types.StringValue(v)
	}

	state := deviceInfoDataSourceModel{
		ID:                   str("serialNumber"),
		DeviceName:           str("deviceName"),
		DeviceID:             str("deviceID"),
		Model:                str("model"),
		SerialNumber:         str("serialNumber"),
		MACAddress:           str("macAddress"),
		FirmwareVersion:      str("firmwareVersion"),
		FirmwareReleasedDate: str("firmwareReleasedDate"),
		DeviceType:           str("deviceType"),
	}
	if state.ID.ValueString() == "" {
		state.ID = types.StringValue("device_info")
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}
