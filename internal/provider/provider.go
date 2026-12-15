package provider

import (
	"context"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/TwelveNights/terraform-provider-hikvision/internal/client"
	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-framework/provider/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var _ provider.Provider = &HikvisionProvider{}

type HikvisionProvider struct {
	version string
}

type hikvisionProviderModel struct {
	URL            types.String `tfsdk:"url"`
	Username       types.String `tfsdk:"username"`
	Password       types.String `tfsdk:"password"`
	AuthMode       types.String `tfsdk:"auth_mode"`
	Insecure       types.Bool   `tfsdk:"insecure_skip_verify"`
	CACertPEM      types.String `tfsdk:"ca_cert_pem"`
	TimeoutSeconds types.Int64  `tfsdk:"timeout_seconds"`
	MaxConcurrency types.Int64  `tfsdk:"max_concurrency"`
}

func New(version string) func() provider.Provider {
	return func() provider.Provider {
		return &HikvisionProvider{version: version}
	}
}

func (p *HikvisionProvider) Metadata(_ context.Context, _ provider.MetadataRequest, resp *provider.MetadataResponse) {
	resp.TypeName = "hikvision"
	resp.Version = p.version
}

func (p *HikvisionProvider) Schema(_ context.Context, _ provider.SchemaRequest, resp *provider.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Declarative management of Hikvision NVRs and IP cameras via ISAPI.",
		Attributes: map[string]schema.Attribute{
			"url": schema.StringAttribute{
				Optional:    true,
				Description: "Base URL of the Hikvision device (e.g. http://192.0.2.10). Defaults to HIKVISION_URL.",
			},
			"username": schema.StringAttribute{
				Optional:    true,
				Description: "ISAPI username. Defaults to HIKVISION_USERNAME or 'admin'.",
			},
			"password": schema.StringAttribute{
				Optional:    true,
				Sensitive:   true,
				Description: "ISAPI password. Defaults to HIKVISION_PASSWORD.",
			},
			"auth_mode": schema.StringAttribute{
				Optional:    true,
				Description: "Authentication mode: auto (default; tries sessionLogin then Digest), session, or digest. Defaults to HIKVISION_AUTH_MODE or 'auto'.",
				Validators: []validator.String{
					stringvalidator.OneOf("auto", "session", "digest"),
				},
			},
			"insecure_skip_verify": schema.BoolAttribute{
				Optional:    true,
				Description: "Skip TLS certificate verification. Defaults to HIKVISION_INSECURE.",
			},
			"ca_cert_pem": schema.StringAttribute{
				Optional:    true,
				Description: "Optional PEM-encoded CA certificate for validating the device's TLS certificate.",
			},
			"timeout_seconds": schema.Int64Attribute{
				Optional:    true,
				Description: "HTTP request timeout in seconds (default 30).",
				Validators: []validator.Int64{
					int64validator.Between(1, 300),
				},
			},
			"max_concurrency": schema.Int64Attribute{
				Optional:    true,
				Description: "Maximum concurrent HTTP connections to the device (default 2, recommended for embedded NVRs).",
				Validators: []validator.Int64{
					int64validator.Between(1, 16),
				},
			},
		},
	}
}

func (p *HikvisionProvider) Configure(ctx context.Context, req provider.ConfigureRequest, resp *provider.ConfigureResponse) {
	var cfg hikvisionProviderModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}

	rawURL := envOrString(cfg.URL, "HIKVISION_URL", "")
	username := envOrString(cfg.Username, "HIKVISION_USERNAME", "admin")
	password := envOrString(cfg.Password, "HIKVISION_PASSWORD", "")
	authMode := envOrString(cfg.AuthMode, "HIKVISION_AUTH_MODE", "auto")

	insecure := false
	if !cfg.Insecure.IsNull() && !cfg.Insecure.IsUnknown() {
		insecure = cfg.Insecure.ValueBool()
	} else if v := strings.ToLower(os.Getenv("HIKVISION_INSECURE")); v == "1" || v == "true" {
		insecure = true
	}

	timeout := 30 * time.Second
	if !cfg.TimeoutSeconds.IsNull() && !cfg.TimeoutSeconds.IsUnknown() {
		timeout = time.Duration(cfg.TimeoutSeconds.ValueInt64()) * time.Second
	}

	maxConc := 2
	if !cfg.MaxConcurrency.IsNull() && !cfg.MaxConcurrency.IsUnknown() {
		maxConc = int(cfg.MaxConcurrency.ValueInt64())
	} else if ev := os.Getenv("HIKVISION_MAX_CONCURRENCY"); ev != "" {
		if n, err := strconv.Atoi(ev); err == nil && n > 0 {
			maxConc = n
		}
	}

	if rawURL == "" {
		resp.Diagnostics.AddError("Missing Hikvision URL", "Set provider `url` or the HIKVISION_URL environment variable.")
	}
	if password == "" {
		resp.Diagnostics.AddError("Missing Hikvision Password", "Set provider `password` or the HIKVISION_PASSWORD environment variable.")
	}
	if resp.Diagnostics.HasError() {
		return
	}

	c, err := client.New(client.Config{
		BaseURL:        rawURL,
		Username:       username,
		Password:       password,
		AuthMode:       client.AuthMode(authMode),
		Insecure:       insecure,
		CACertPEM:      cfg.CACertPEM.ValueString(),
		Timeout:        timeout,
		MaxConcurrency: maxConc,
	})
	if err != nil {
		resp.Diagnostics.AddError("Failed to initialize Hikvision client", err.Error())
		return
	}

	resp.DataSourceData = c
	resp.ResourceData = c
}

func (p *HikvisionProvider) Resources(_ context.Context) []func() resource.Resource {
	return []func() resource.Resource{
		NewDeviceInfoResource,
		NewSystemTimeResource,
		NewNetworkExtensionResource,
		NewNetworkInterfaceResource,
		NewChannelResource,
		NewSupplementLightResource,
		NewIrcutFilterResource,
		NewVideoOverlayResource,
		NewStreamingChannelResource,
		NewRecordTrackResource,
		NewMotionDetectionResource,
		NewISAPIXMLResource,
	}
}

func (p *HikvisionProvider) DataSources(_ context.Context) []func() datasource.DataSource {
	return []func() datasource.DataSource{
		NewDeviceInfoDataSource,
		NewChannelsDataSource,
		NewISAPIXMLDataSource,
	}
}

func envOrString(v types.String, envKey, fallback string) string {
	if !v.IsNull() && !v.IsUnknown() && v.ValueString() != "" {
		return v.ValueString()
	}
	if ev := os.Getenv(envKey); ev != "" {
		return ev
	}
	return fallback
}
