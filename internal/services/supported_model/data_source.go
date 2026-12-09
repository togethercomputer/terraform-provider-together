package supported_model

import (
	"context"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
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

type DeploymentProfileModel struct {
	ProfileID    types.String `tfsdk:"profile_id"`
	Model        types.String `tfsdk:"model"`
	Config       types.String `tfsdk:"config"`
	GPUType      types.String `tfsdk:"gpu_type"`
	GPUCount     types.Int64  `tfsdk:"gpu_count"`
	Parallelism  types.String `tfsdk:"parallelism"`
	Quantization types.String `tfsdk:"quantization"`
}

type Model struct {
	ID                 types.String             `tfsdk:"id"`
	Name               types.String             `tfsdk:"name"`
	DisplayName        types.String             `tfsdk:"display_name"`
	ResourceName       types.String             `tfsdk:"resource_name"`
	BaseModel          types.String             `tfsdk:"base_model"`
	Status             types.String             `tfsdk:"status"`
	Publisher          types.String             `tfsdk:"publisher"`
	Description        types.String             `tfsdk:"description"`
	DeploymentProfiles []DeploymentProfileModel `tfsdk:"deployment_profiles"`
	// Convenience: first profile's model/config for simple deploy examples.
	Model  types.String `tfsdk:"model"`
	Config types.String `tfsdk:"config"`
}

func (d *DataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_supported_model"
}

func (d *DataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Looks up a Together-hosted base model from the supported-model catalog by `id` or `name`. Exposes deployable `model` / `config` resource names from certified deployment profiles.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				MarkdownDescription: "Catalog model ID. Exactly one of `id` or `name` must be set.",
				Optional:            true,
				Computed:            true,
			},
			"name": schema.StringAttribute{
				MarkdownDescription: "Catalog HF / inference model name (exact match). Exactly one of `id` or `name` must be set.",
				Optional:            true,
				Computed:            true,
			},
			"display_name": schema.StringAttribute{
				MarkdownDescription: "Human-readable catalog display name.",
				Computed:            true,
			},
			"resource_name": schema.StringAttribute{
				MarkdownDescription: "Resolved base model resource path when available.",
				Computed:            true,
			},
			"base_model": schema.StringAttribute{
				MarkdownDescription: "Base model resource path from the catalog entry.",
				Computed:            true,
			},
			"status": schema.StringAttribute{
				MarkdownDescription: "Catalog recommendation status.",
				Computed:            true,
			},
			"publisher": schema.StringAttribute{
				MarkdownDescription: "Organization or publisher associated with the model.",
				Computed:            true,
			},
			"description": schema.StringAttribute{
				MarkdownDescription: "Human-readable model description.",
				Computed:            true,
			},
			"model": schema.StringAttribute{
				MarkdownDescription: "Deployable model resource from the first certified deployment profile (convenience).",
				Computed:            true,
			},
			"config": schema.StringAttribute{
				MarkdownDescription: "Certified config revision from the first certified deployment profile (convenience).",
				Computed:            true,
			},
			"deployment_profiles": schema.ListNestedAttribute{
				MarkdownDescription: "Certified deployment profiles for the model.",
				Computed:            true,
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"profile_id": schema.StringAttribute{
							Computed: true,
						},
						"model": schema.StringAttribute{
							Computed: true,
						},
						"config": schema.StringAttribute{
							Computed: true,
						},
						"gpu_type": schema.StringAttribute{
							Computed: true,
						},
						"gpu_count": schema.Int64Attribute{
							Computed: true,
						},
						"parallelism": schema.StringAttribute{
							Computed: true,
						},
						"quantization": schema.StringAttribute{
							Computed: true,
						},
					},
				},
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

	idSet := !data.ID.IsNull() && !data.ID.IsUnknown() && data.ID.ValueString() != ""
	nameSet := !data.Name.IsNull() && !data.Name.IsUnknown() && data.Name.ValueString() != ""
	if idSet == nameSet {
		resp.Diagnostics.AddError("invalid configuration", "Exactly one of `id` or `name` must be set.")
		return
	}

	wantID := ""
	wantName := ""
	if idSet {
		wantID = data.ID.ValueString()
	} else {
		wantName = data.Name.ValueString()
	}

	pager := d.client.Models.ListSupportedAutoPaging(
		ctx,
		together.ModelListSupportedParams{
			Product: together.ModelListSupportedParamsProductProductDedicated,
			Limit:   together.Int(100),
		},
		option.WithMiddleware(logging.Middleware(ctx)),
	)

	var match *together.SupportedModel
	for pager.Next() {
		m := pager.Current()
		if wantID != "" && m.ID == wantID {
			match = &m
			break
		}
		if wantName != "" && (m.Name == wantName || strings.EqualFold(m.Name, wantName)) {
			match = &m
			break
		}
	}
	if err := pager.Err(); err != nil {
		resp.Diagnostics.AddError("failed to list supported models", err.Error())
		return
	}
	if match == nil {
		key := wantID
		if key == "" {
			key = wantName
		}
		resp.Diagnostics.AddError("supported model not found", fmt.Sprintf("No dedicated supported model matched %q.", key))
		return
	}

	data.ID = types.StringValue(match.ID)
	data.Name = types.StringValue(match.Name)
	data.DisplayName = types.StringValue(match.DisplayName)
	data.BaseModel = types.StringValue(match.BaseModel)
	data.ResourceName = types.StringValue(match.BaseModel)
	data.Status = types.StringValue(string(match.Status))
	data.Publisher = types.StringValue(match.Publisher)
	if match.Description != "" {
		data.Description = types.StringValue(match.Description)
	} else {
		data.Description = types.StringNull()
	}

	profiles := make([]DeploymentProfileModel, 0, len(match.DeploymentProfiles))
	for _, p := range match.DeploymentProfiles {
		profiles = append(profiles, DeploymentProfileModel{
			ProfileID:    types.StringValue(p.ProfileID),
			Model:        types.StringValue(p.Model),
			Config:       types.StringValue(p.Config),
			GPUType:      types.StringValue(p.GPUType),
			GPUCount:     types.Int64Value(p.GPUCount),
			Parallelism:  types.StringValue(p.Parallelism),
			Quantization: types.StringValue(p.Quantization),
		})
	}
	data.DeploymentProfiles = profiles
	if len(profiles) > 0 {
		data.Model = profiles[0].Model
		data.Config = profiles[0].Config
		if data.ResourceName.ValueString() == "" && profiles[0].Model.ValueString() != "" {
			data.ResourceName = profiles[0].Model
		}
	} else {
		data.Model = types.StringNull()
		data.Config = types.StringNull()
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}
