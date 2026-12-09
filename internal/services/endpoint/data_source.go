package endpoint

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/togethercomputer/terraform-provider-together/internal/cidrtypes"
	"github.com/togethercomputer/terraform-provider-together/internal/logging"
	"github.com/togethercomputer/terraform-provider-together/internal/providerutil"
	"github.com/togethercomputer/together-go"
	"github.com/togethercomputer/together-go/option"
)

var (
	_ datasource.DataSource              = (*DataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*DataSource)(nil)
)

func NewDataSource() datasource.DataSource {
	return &DataSource{}
}

type DataSource struct {
	client *together.Client
}

func (d *DataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_endpoint"
}

func (d *DataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Looks up an existing Together dedicated inference endpoint by ID.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				MarkdownDescription: "Unique endpoint identifier.",
				Required:            true,
			},
			"project_id": schema.StringAttribute{
				MarkdownDescription: "Project that owns the endpoint. Optional override — defaults to the provider `project_id` / `TOGETHER_PROJECT_ID`, or the project inferred from the API key via whoami.",
				Optional:            true,
				Computed:            true,
			},
			"name": schema.StringAttribute{
				MarkdownDescription: "Endpoint name from the API (typically project-qualified).",
				Computed:            true,
			},
			"visibility": schema.StringAttribute{
				MarkdownDescription: "Who can discover the endpoint (`VISIBILITY_PRIVATE` or `VISIBILITY_INTERNAL`).",
				Computed:            true,
			},
			"ip_allowlist": schema.ListAttribute{
				MarkdownDescription: "CIDR ranges / addresses allowed to call this endpoint for inference (API `ipAllowlist.cidrs`). Null when unrestricted.",
				ElementType:         cidrtypes.CIDRType{},
				Computed:            true,
			},
			"created_at": schema.StringAttribute{
				MarkdownDescription: "Creation timestamp (RFC3339).",
				Computed:            true,
			},
			"updated_at": schema.StringAttribute{
				MarkdownDescription: "Last update timestamp (RFC3339).",
				Computed:            true,
			},
		},
	}
}

func (d *DataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	client, diags := providerutil.ClientFromProviderData(req.ProviderData)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() || client == nil {
		return
	}
	d.client = client
}

func (d *DataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var data Model
	resp.Diagnostics.Append(req.Config.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if data.ID.IsNull() || data.ID.ValueString() == "" {
		resp.Diagnostics.AddError("missing id", "The id attribute is required to look up an endpoint.")
		return
	}

	ep, err := d.client.Endpoints.Get(
		ctx,
		data.ID.ValueString(),
		together.EndpointGetParams{ProjectID: providerutil.ProjectIDOpt(data.ProjectID)},
		option.WithMiddleware(logging.Middleware(ctx)),
	)
	if err != nil {
		resp.Diagnostics.AddError("failed to read endpoint", fmt.Sprintf("Could not read endpoint %q: %s", data.ID.ValueString(), err.Error()))
		return
	}
	// Data source has no configured name; PreferConfiguredName keeps the API value.
	_ = flattenEndpoint(ctx, ep, &data)
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}
