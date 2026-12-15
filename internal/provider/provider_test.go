package provider

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-framework/resource"
)

func TestProviderSchemasValid(t *testing.T) {
	ctx := context.Background()
	p := New("test")()

	var pResp provider.SchemaResponse
	p.Schema(ctx, provider.SchemaRequest{}, &pResp)
	if pResp.Diagnostics.HasError() {
		t.Fatalf("provider schema errors: %v", pResp.Diagnostics)
	}

	resources := p.Resources(ctx)
	if len(resources) != 12 {
		t.Fatalf("expected 12 resources, got %d", len(resources))
	}
	seenRes := make(map[string]bool)
	for _, fn := range resources {
		r := fn()
		var mResp resource.MetadataResponse
		r.Metadata(ctx, resource.MetadataRequest{ProviderTypeName: "hikvision"}, &mResp)
		if mResp.TypeName == "" || seenRes[mResp.TypeName] {
			t.Fatalf("invalid or duplicate resource type name %q", mResp.TypeName)
		}
		seenRes[mResp.TypeName] = true

		var sResp resource.SchemaResponse
		r.Schema(ctx, resource.SchemaRequest{}, &sResp)
		if sResp.Diagnostics.HasError() {
			t.Fatalf("schema errors for resource %s: %v", mResp.TypeName, sResp.Diagnostics)
		}
		if _, ok := sResp.Schema.Attributes["id"]; !ok {
			t.Fatalf("resource %s missing id attribute", mResp.TypeName)
		}
	}

	dataSources := p.DataSources(ctx)
	if len(dataSources) != 3 {
		t.Fatalf("expected 3 data sources, got %d", len(dataSources))
	}
	seenDS := make(map[string]bool)
	for _, fn := range dataSources {
		d := fn()
		var mResp datasource.MetadataResponse
		d.Metadata(ctx, datasource.MetadataRequest{ProviderTypeName: "hikvision"}, &mResp)
		if mResp.TypeName == "" || seenDS[mResp.TypeName] {
			t.Fatalf("invalid or duplicate data source type name %q", mResp.TypeName)
		}
		seenDS[mResp.TypeName] = true

		var sResp datasource.SchemaResponse
		d.Schema(ctx, datasource.SchemaRequest{}, &sResp)
		if sResp.Diagnostics.HasError() {
			t.Fatalf("schema errors for data source %s: %v", mResp.TypeName, sResp.Diagnostics)
		}
	}
}
