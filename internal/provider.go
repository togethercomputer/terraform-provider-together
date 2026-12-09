// File generated from our OpenAPI spec by Stainless. See CONTRIBUTING.md for details.

package internal

import (
	"context"
	"os"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-framework/provider/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/togethercomputer/terraform-provider-together/internal/providerutil"
	"github.com/togethercomputer/terraform-provider-together/internal/services/endpoint"
	"github.com/togethercomputer/terraform-provider-together/internal/services/endpoint_deployment"
	"github.com/togethercomputer/terraform-provider-together/internal/services/model"
	"github.com/togethercomputer/terraform-provider-together/internal/services/supported_model"
	"github.com/togethercomputer/together-go"
	"github.com/togethercomputer/together-go/option"
)

var _ provider.ProviderWithConfigValidators = (*TogetherProvider)(nil)

// TogetherProvider defines the provider implementation.
type TogetherProvider struct {
	// version is set to the provider version on release, "dev" when the
	// provider is built and ran locally, and "test" when running acceptance
	// testing.
	version string
}

// TogetherProviderModel describes the provider data model.
type TogetherProviderModel struct {
	BaseURL   types.String `tfsdk:"base_url" json:"base_url,optional"`
	ProjectID types.String `tfsdk:"project_id" json:"project_id,optional"`
	APIKey    types.String `tfsdk:"api_key" json:"api_key,optional"`
}

func (p *TogetherProvider) Metadata(ctx context.Context, req provider.MetadataRequest, resp *provider.MetadataResponse) {
	// Short prefix for resource/data source types (tg_endpoint, …).
	// Registry source remains togethercomputer/together; required_providers local name is "tg".
	resp.TypeName = "tg"
	resp.Version = p.version
}

func ProviderSchema(ctx context.Context) schema.Schema {
	return schema.Schema{
		Attributes: map[string]schema.Attribute{
			"base_url": schema.StringAttribute{
				Description: "Set the base url that the provider connects to.",
				Optional:    true,
			},
			"project_id": schema.StringAttribute{
				Optional: true,
				Description: "Together project ID. Optional override — when omitted, the provider " +
					"infers it from the API key via whoami (or TOGETHER_PROJECT_ID).",
			},
			"api_key": schema.StringAttribute{
				Optional: true,
			},
		},
	}
}

func (p *TogetherProvider) Schema(ctx context.Context, req provider.SchemaRequest, resp *provider.SchemaResponse) {
	resp.Schema = ProviderSchema(ctx)
}

func (p *TogetherProvider) Configure(ctx context.Context, req provider.ConfigureRequest, resp *provider.ConfigureResponse) {

	var data TogetherProviderModel

	resp.Diagnostics.Append(req.Config.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	client, diags := ConfigureClient(ctx, data)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	resp.DataSourceData = client
	resp.ResourceData = client
}

// ConfigureClient builds the Together API client from provider config / env.
// When project_id is unset, it calls whoami with the API key and caches the
// inferred project id on the client via option.WithProjectID.
func ConfigureClient(ctx context.Context, data TogetherProviderModel) (*together.Client, diag.Diagnostics) {
	var diags diag.Diagnostics

	opts := []option.RequestOption{}

	if !data.BaseURL.IsNull() && !data.BaseURL.IsUnknown() {
		opts = append(opts, option.WithBaseURL(data.BaseURL.ValueString()))
	} else if o, ok := os.LookupEnv("TOGETHER_BASE_URL"); ok {
		opts = append(opts, option.WithBaseURL(o))
	}

	projectID := ""
	projectFromConfigOrEnv := false
	if !data.ProjectID.IsNull() && !data.ProjectID.IsUnknown() && data.ProjectID.ValueString() != "" {
		projectID = data.ProjectID.ValueString()
		projectFromConfigOrEnv = true
	} else if o, ok := os.LookupEnv("TOGETHER_PROJECT_ID"); ok && o != "" {
		projectID = o
		projectFromConfigOrEnv = true
	}

	if !data.APIKey.IsNull() && !data.APIKey.IsUnknown() {
		opts = append(opts, option.WithAPIKey(data.APIKey.ValueString()))
	} else if o, ok := os.LookupEnv("TOGETHER_API_KEY"); ok {
		opts = append(opts, option.WithAPIKey(o))
	} else {
		diags.AddAttributeError(
			path.Root("api_key"),
			"Missing api_key value",
			"The api_key field is required. Set it in provider configuration or via the \"TOGETHER_API_KEY\" environment variable.",
		)
		return nil, diags
	}

	if !projectFromConfigOrEnv {
		tmp := together.NewClient(opts...)
		whoami, err := tmp.Whoami(ctx)
		if err != nil {
			diags.AddError(
				"Failed to infer project_id",
				"Could not call whoami to resolve the project for this API key: "+err.Error()+
					". Set provider project_id or TOGETHER_PROJECT_ID, or fix API credentials.",
			)
			return nil, diags
		}
		inferred, err := providerutil.ProjectIDFromWhoami(whoami)
		if err != nil {
			diags.AddError(
				"Failed to infer project_id",
				err.Error(),
			)
			return nil, diags
		}
		projectID = inferred
	}

	if projectID != "" {
		opts = append(opts, option.WithProjectID(projectID))
	}

	client := together.NewClient(opts...)
	return &client, diags
}

func (p *TogetherProvider) ConfigValidators(_ context.Context) []provider.ConfigValidator {
	return []provider.ConfigValidator{}
}

func (p *TogetherProvider) Resources(ctx context.Context) []func() resource.Resource {
	return []func() resource.Resource{
		endpoint.NewResource,
		endpoint_deployment.NewResource,
		model.NewResource,
	}
}

func (p *TogetherProvider) DataSources(ctx context.Context) []func() datasource.DataSource {
	return []func() datasource.DataSource{
		endpoint.NewDataSource,
		supported_model.NewDataSource,
	}
}

func NewProvider(version string) func() provider.Provider {
	return func() provider.Provider {
		return &TogetherProvider{
			version: version,
		}
	}
}
