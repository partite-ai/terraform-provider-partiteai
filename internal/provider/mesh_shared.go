package provider

import (
	"context"
	"encoding/json"

	"github.com/hashicorp/terraform-plugin-framework-jsontypes/jsontypes"
	"github.com/hashicorp/terraform-plugin-framework-timetypes/timetypes"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"

	pgql "github.com/partite-ai/terraform-provider-partiteai/internal/graphql"
)

// MeshBaseModel contains the common fields for mesh resources and data sources.
// The model set, inputs and links are those of the mesh's latest version.
type MeshBaseModel struct {
	Id              types.String      `tfsdk:"id"`
	Name            types.String      `tfsdk:"name"`
	Description     types.String      `tfsdk:"description"`
	Tags            types.List        `tfsdk:"tags"`
	CreatedAt       timetypes.RFC3339 `tfsdk:"created_at"`
	UpdatedAt       timetypes.RFC3339 `tfsdk:"updated_at"`
	ModelSetId      types.String      `tfsdk:"model_set_id"`
	LatestVersionId types.String      `tfsdk:"latest_version_id"`
	MemoryStoreId   types.String      `tfsdk:"memory_store_id"`
	BoundaryIds     types.Set         `tfsdk:"boundary_ids"`
	Inputs          types.Set         `tfsdk:"inputs"`
	Links           types.Set         `tfsdk:"links"`
}

// meshInputModel is one element of a mesh's inputs.
type meshInputModel struct {
	Name           string              `tfsdk:"name"`
	AgentVersionId string              `tfsdk:"agent_version_id"`
	Responses      []meshResponseModel `tfsdk:"responses"`
}

// meshLinkModel is one element of a mesh's links.
type meshLinkModel struct {
	Name               string              `tfsdk:"name"`
	Description        types.String        `tfsdk:"description"`
	FromAgentVersionId string              `tfsdk:"from_agent_version_id"`
	ToAgentVersionId   string              `tfsdk:"to_agent_version_id"`
	TransfersControl   bool                `tfsdk:"transfers_control"`
	Responses          []meshResponseModel `tfsdk:"responses"`
}

// meshResponseModel is one response of a mesh input or link.
type meshResponseModel struct {
	Name        string               `tfsdk:"name"`
	Description string               `tfsdk:"description"`
	MessageType jsontypes.Normalized `tfsdk:"message_type"`
}

func newMeshResponseModel(name, description string, messageType json.RawMessage) meshResponseModel {
	return meshResponseModel{
		Name:        name,
		Description: description,
		MessageType: jsontypes.NewNormalizedValue(string(messageType)),
	}
}

func (m *meshInputModel) FromGQL(src pgql.MeshInputDetails) diag.Diagnostics {
	m.Name = src.Name
	m.AgentVersionId = src.AgentVersion.Id
	m.Responses = make([]meshResponseModel, 0, len(src.InputResponses))
	for _, response := range src.InputResponses {
		m.Responses = append(m.Responses, newMeshResponseModel(response.Name, response.Description, response.MessageType))
	}
	return nil
}

func (m *meshLinkModel) FromGQL(src pgql.MeshLinkDetails) diag.Diagnostics {
	m.Name = src.Name
	m.Description = types.StringPointerValue(src.Description)
	m.FromAgentVersionId = src.FromAgentVersion.Id
	m.ToAgentVersionId = src.ToAgentVersion.Id
	m.TransfersControl = src.TransfersControl
	m.Responses = make([]meshResponseModel, 0, len(src.LinkResponses))
	for _, response := range src.LinkResponses {
		m.Responses = append(m.Responses, newMeshResponseModel(response.Name, response.Description, response.MessageType))
	}
	return nil
}

// MapFromGraphQL maps a GraphQL MeshDetails response to the MeshBaseModel.
func (m *MeshBaseModel) MapFromGraphQL(ctx context.Context, meshDetails pgql.MeshDetails) diag.Diagnostics {
	m.MemoryStoreId = types.StringNull()
	if meshDetails.MemoryStore != nil {
		m.MemoryStoreId = types.StringValue(meshDetails.MemoryStore.Id)
	}
	return setFields(
		ctx,
		&m.Id, meshDetails.Id,
		&m.Name, meshDetails.Name,
		&m.Description, meshDetails.Description,
		&m.Tags, meshDetails.Tags,
		&m.CreatedAt, meshDetails.CreatedAt,
		&m.UpdatedAt, meshDetails.UpdatedAt,
		&m.LatestVersionId, meshDetails.LatestVersion.Id,
		&m.ModelSetId, meshDetails.LatestVersion.ModelSet.Id,
		&m.BoundaryIds, boundaryIDs(meshDetails.Boundaries),
		&m.Inputs, newStructSliceMappable(meshDetails.LatestVersion.Inputs, meshInputModel{}),
		&m.Links, newStructSliceMappable(meshDetails.LatestVersion.Links, meshLinkModel{}),
	)
}

// meshGraphSettings is the graph a mesh's inputs and links describe, as the
// API takes it.
func meshGraphSettings(ctx context.Context, inputs, links types.Set) (pgql.MeshGraphSettings, diag.Diagnostics) {
	var diags diag.Diagnostics
	var inputModels []meshInputModel
	diags.Append(inputs.ElementsAs(ctx, &inputModels, false)...)
	var linkModels []meshLinkModel
	diags.Append(links.ElementsAs(ctx, &linkModels, false)...)
	if diags.HasError() {
		return pgql.MeshGraphSettings{}, diags
	}

	graph := pgql.MeshGraphSettings{
		Inputs: make([]pgql.MeshInputSettings, 0, len(inputModels)),
		Links:  make([]pgql.MeshLinkSettings, 0, len(linkModels)),
	}
	for _, input := range inputModels {
		responses := make([]pgql.NewInputResponse, 0, len(input.Responses))
		for _, response := range input.Responses {
			responses = append(responses, pgql.NewInputResponse{
				Name:        response.Name,
				Description: response.Description,
				MessageType: response.MessageType.ValueString(),
			})
		}
		graph.Inputs = append(graph.Inputs, pgql.MeshInputSettings{
			Name:           input.Name,
			AgentVersionID: input.AgentVersionId,
			Responses:      responses,
		})
	}
	for _, link := range linkModels {
		responses := make([]pgql.NewLinkResponse, 0, len(link.Responses))
		for _, response := range link.Responses {
			responses = append(responses, pgql.NewLinkResponse{
				Name:        response.Name,
				Description: response.Description,
				MessageType: response.MessageType.ValueString(),
			})
		}
		graph.Links = append(graph.Links, pgql.MeshLinkSettings{
			Name:               link.Name,
			Description:        pgql.OptPtr(link.Description.ValueStringPointer()),
			TransfersControl:   link.TransfersControl,
			FromAgentVersionID: link.FromAgentVersionId,
			ToAgentVersionID:   link.ToAgentVersionId,
			Responses:          responses,
		})
	}
	return graph, diags
}
