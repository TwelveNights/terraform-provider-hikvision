package provider

import (
	"fmt"
	"strconv"

	"github.com/TwelveNights/terraform-provider-hikvision/internal/client"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

func idAttribute() schema.StringAttribute {
	return schema.StringAttribute{
		Computed:      true,
		Description:   "Terraform resource identifier.",
		PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
	}
}

func configureClient(req resource.ConfigureRequest, resp *resource.ConfigureResponse) *client.Client {
	if req.ProviderData == nil {
		return nil
	}
	c, ok := req.ProviderData.(*client.Client)
	if !ok {
		resp.Diagnostics.AddError(
			"Unexpected Provider Data Type",
			fmt.Sprintf("Expected *client.Client, got %T", req.ProviderData),
		)
		return nil
	}
	return c
}

func configureDataSourceClient(req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) *client.Client {
	if req.ProviderData == nil {
		return nil
	}
	c, ok := req.ProviderData.(*client.Client)
	if !ok {
		resp.Diagnostics.AddError(
			"Unexpected Provider Data Type",
			fmt.Sprintf("Expected *client.Client, got %T", req.ProviderData),
		)
		return nil
	}
	return c
}

func warnIfRebootRequired(res *client.PatchResult, path string, diags *diag.Diagnostics) {
	if res != nil && res.RebootRequired {
		diags.AddWarning(
			"Device Reboot Required",
			fmt.Sprintf("Hikvision reported statusCode=7 (rebootRequired) after updating %s; reboot the device for changes to take full effect.", path),
		)
	}
}

func setOptString(doc *client.XMLNode, xmlPath string, v types.String, changed *bool) {
	if !v.IsNull() && !v.IsUnknown() {
		if doc.Set(xmlPath, v.ValueString()) {
			*changed = true
		}
	}
}

func setOptInt64(doc *client.XMLNode, xmlPath string, v types.Int64, changed *bool) {
	if !v.IsNull() && !v.IsUnknown() {
		if doc.Set(xmlPath, strconv.FormatInt(v.ValueInt64(), 10)) {
			*changed = true
		}
	}
}

func setOptBool(doc *client.XMLNode, xmlPath string, v types.Bool, changed *bool) {
	if !v.IsNull() && !v.IsUnknown() {
		if doc.Set(xmlPath, strconv.FormatBool(v.ValueBool())) {
			*changed = true
		}
	}
}

func readString(doc *client.XMLNode, xmlPath string, dst *types.String, force bool) {
	if !force && dst.IsNull() {
		return
	}
	if v, ok := doc.Get(xmlPath); ok {
		*dst = types.StringValue(v)
	}
}

func readInt64(doc *client.XMLNode, xmlPath string, dst *types.Int64, force bool, diags *diag.Diagnostics) {
	if !force && dst.IsNull() {
		return
	}
	v, ok := doc.Get(xmlPath)
	if !ok || v == "" {
		return
	}
	n, err := strconv.ParseInt(v, 10, 64)
	if err != nil {
		diags.AddError("Invalid integer in ISAPI XML", fmt.Sprintf("Element %q value %q: %v", xmlPath, v, err))
		return
	}
	*dst = types.Int64Value(n)
}

func readBool(doc *client.XMLNode, xmlPath string, dst *types.Bool, force bool, diags *diag.Diagnostics) {
	if !force && dst.IsNull() {
		return
	}
	v, ok := doc.Get(xmlPath)
	if !ok || v == "" {
		return
	}
	b, err := strconv.ParseBool(v)
	if err != nil {
		diags.AddError("Invalid boolean in ISAPI XML", fmt.Sprintf("Element %q value %q: %v", xmlPath, v, err))
		return
	}
	*dst = types.BoolValue(b)
}

// verifyString checks that the device persisted the requested string value
// after a write. If the firmware clamped or normalized it, an actionable error
// is emitted instead of leaving silent perpetual drift.
func verifyString(doc *client.XMLNode, xmlPath, attr string, want types.String, diags *diag.Diagnostics) {
	if doc == nil || want.IsNull() || want.IsUnknown() {
		return
	}
	got, ok := doc.Get(xmlPath)
	if !ok {
		diags.AddError(
			"Device Read-After-Write Verification Failed",
			fmt.Sprintf("Attribute %q (XML %q) was missing in the device response after apply.", attr, xmlPath),
		)
		return
	}
	if got != want.ValueString() {
		diags.AddError(
			"Device Normalized or Clamped Value",
			fmt.Sprintf("Attribute %q (XML %q): requested %q, but device stored %q. Update your configuration to match the value supported by this firmware.", attr, xmlPath, want.ValueString(), got),
		)
	}
}

func verifyInt64(doc *client.XMLNode, xmlPath, attr string, want types.Int64, diags *diag.Diagnostics) {
	if doc == nil || want.IsNull() || want.IsUnknown() {
		return
	}
	gotStr, ok := doc.Get(xmlPath)
	if !ok {
		diags.AddError(
			"Device Read-After-Write Verification Failed",
			fmt.Sprintf("Attribute %q (XML %q) was missing in the device response after apply.", attr, xmlPath),
		)
		return
	}
	got, err := strconv.ParseInt(gotStr, 10, 64)
	if err != nil {
		diags.AddError("Invalid integer in ISAPI XML", fmt.Sprintf("Element %q value %q: %v", xmlPath, gotStr, err))
		return
	}
	if got != want.ValueInt64() {
		diags.AddError(
			"Device Normalized or Clamped Value",
			fmt.Sprintf("Attribute %q (XML %q): requested %d, but device stored %d. Update your configuration to match the value supported by this firmware.", attr, xmlPath, want.ValueInt64(), got),
		)
	}
}

func verifyBool(doc *client.XMLNode, xmlPath, attr string, want types.Bool, diags *diag.Diagnostics) {
	if doc == nil || want.IsNull() || want.IsUnknown() {
		return
	}
	gotStr, ok := doc.Get(xmlPath)
	if !ok {
		diags.AddError(
			"Device Read-After-Write Verification Failed",
			fmt.Sprintf("Attribute %q (XML %q) was missing in the device response after apply.", attr, xmlPath),
		)
		return
	}
	got, err := strconv.ParseBool(gotStr)
	if err != nil {
		diags.AddError("Invalid boolean in ISAPI XML", fmt.Sprintf("Element %q value %q: %v", xmlPath, gotStr, err))
		return
	}
	if got != want.ValueBool() {
		diags.AddError(
			"Device Normalized or Clamped Value",
			fmt.Sprintf("Attribute %q (XML %q): requested %t, but device stored %t. Update your configuration to match the value supported by this firmware.", attr, xmlPath, want.ValueBool(), got),
		)
	}
}
