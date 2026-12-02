package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework-jsontypes/jsontypes"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"

	pgql "github.com/partite-ai/terraform-provider-partiteai/internal/graphql"
)

// Ensure provider defined types fully satisfy framework interfaces.
var _ datasource.DataSource = &MeshDataSource{}

func NewMeshDataSource() datasource.DataSource {
	return &MeshDataSource{
		BaseDataSource: NewBaseDataSource("mesh"),
	}
}

// MeshDataSource defines the data source implementation.
type MeshDataSource struct {
	BaseDataSource
}

// MeshDataSourceModel describes the data source data model.
type MeshDataSourceModel struct {
	MeshBaseModel
}

// meshResponsesDataSourceAttribute is the responses of a mesh input or link.
func meshResponsesDataSourceAttribute(description string) schema.SetNestedAttribute {
	return schema.SetNestedAttribute{
		MarkdownDescription: description,
		Computed:            true,
		NestedObject: schema.NestedAttributeObject{
			Attributes: map[string]schema.Attribute{
				"name": schema.StringAttribute{
					Computed:            true,
					MarkdownDescription: "The name of the response.",
				},
				"description": schema.StringAttribute{
					Computed:            true,
					MarkdownDescription: "When to answer this way.",
				},
				"message_type": schema.StringAttribute{
					CustomType:          jsontypes.NormalizedType{},
					Computed:            true,
					MarkdownDescription: "The JSON Schema of the response message.",
				},
			},
		},
	}
}

func (d *MeshDataSource) Schema(ctx context.Context, req datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "A mesh, with the model set, inputs and links of its latest version.",
		Attributes: standardDataSourceSchemaAttributes(map[string]schema.Attribute{
			"model_set_id": schema.StringAttribute{
				MarkdownDescription: "The ID of the model set of the latest version",
				Computed:            true,
			},
			"latest_version_id": schema.StringAttribute{
				MarkdownDescription: "The ID of the latest version",
				Computed:            true,
			},
			"inputs": schema.SetNestedAttribute{
				MarkdownDescription: "Where requests enter the latest version",
				Computed:            true,
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"name": schema.StringAttribute{
							Computed:            true,
							MarkdownDescription: "The name of the input.",
						},
						"agent_version_id": schema.StringAttribute{
							Computed:            true,
							MarkdownDescription: "The agent version that takes the requests that enter at this input.",
						},
						"responses": meshResponsesDataSourceAttribute("What the mesh can answer a request that enters at this input with."),
					},
				},
			},
			"links": schema.SetNestedAttribute{
				MarkdownDescription: "What one agent of the latest version can send another",
				Computed:            true,
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"name": schema.StringAttribute{
							Computed:            true,
							MarkdownDescription: "The name of the tool the agent at the start of the link calls to use it.",
						},
						"description": schema.StringAttribute{
							Computed:            true,
							MarkdownDescription: "When and how to use the link.",
						},
						"from_agent_version_id": schema.StringAttribute{
							Computed:            true,
							MarkdownDescription: "The agent version the link starts from.",
						},
						"to_agent_version_id": schema.StringAttribute{
							Computed:            true,
							MarkdownDescription: "The agent version the link goes to.",
						},
						"transfers_control": schema.BoolAttribute{
							Computed:            true,
							MarkdownDescription: "Whether the agent at the end of the link takes over.",
						},
						"responses": meshResponsesDataSourceAttribute("What the agent at the end of the link can send back."),
					},
				},
			},
			"memory_store_id": schema.StringAttribute{
				MarkdownDescription: "ID of the memory store the mesh reads and writes, if it has one",
				Computed:            true,
			},
			"boundary_ids": schema.SetAttribute{
				MarkdownDescription: "IDs of the boundaries every conversation on the mesh is checked against",
				ElementType:         types.StringType,
				Computed:            true,
			},
		}),
	}
}

func (d *MeshDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var data MeshDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	logDataSourceOperation(ctx, "reading", "mesh", data.Id.ValueString())

	meshResp, err := pgql.GetMesh(ctx, d.GetClient(), data.Id.ValueString())
	if err != nil {
		handleAPIErrorWithDetails(&resp.Diagnostics, err, "read", "mesh", data.Id.ValueString())
		return
	}

	// Use the shared mapping from the base model
	resp.Diagnostics.Append(data.MapFromGraphQL(ctx, *meshResp.Mesh)...)
	if resp.Diagnostics.HasError() {
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}
