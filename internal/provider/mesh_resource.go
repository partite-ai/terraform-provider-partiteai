package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework-jsontypes/jsontypes"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/setdefault"
	"github.com/hashicorp/terraform-plugin-framework/types"

	pgql "github.com/partite-ai/terraform-provider-partiteai/internal/graphql"
)

// Ensure provider defined types fully satisfy framework interfaces.
var _ resource.Resource = &MeshResource{}
var _ resource.ResourceWithImportState = &MeshResource{}

func NewMeshResource() resource.Resource {
	return &MeshResource{
		BaseResource: NewBaseResource("mesh"),
	}
}

// MeshResource defines the resource implementation.
type MeshResource struct {
	BaseResource
}

// MeshResourceModel describes the resource data model.
type MeshResourceModel struct {
	MeshBaseModel
}

func (r *MeshResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_mesh"
}

// meshResponsesAttribute is the responses of a mesh input or link.
func meshResponsesAttribute(description string) schema.SetNestedAttribute {
	return schema.SetNestedAttribute{
		MarkdownDescription: description,
		Required:            true,
		NestedObject: schema.NestedAttributeObject{
			Attributes: map[string]schema.Attribute{
				"name": schema.StringAttribute{
					Required:            true,
					MarkdownDescription: "The name of the response, unique within its input or link. Agents see it as one of the ways they can answer.",
				},
				"description": schema.StringAttribute{
					Required:            true,
					MarkdownDescription: "When to answer this way. Agents see it when they pick a response.",
				},
				"message_type": schema.StringAttribute{
					CustomType:          jsontypes.NormalizedType{},
					Required:            true,
					MarkdownDescription: "The JSON Schema of the response message.",
				},
			},
		},
	}
}

func (r *MeshResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "A mesh. Its model set, inputs and links make up its latest version. A change to any of them saves a new version of the mesh, which becomes the latest version. A saved version never changes. The name, description, tags, memory store and boundaries belong to the mesh and apply to all of its versions.\n\n" +
			"Name agent versions with the `version_id` of a `partiteai_agent`. Saving the agent makes a new agent version, and the mesh then saves a new version that uses it.\n\n" +
			"Older versions of the mesh keep the model set and agent versions they use, so a model set or an agent can't be deleted while any version of a mesh uses it. When the mesh stops using one that Terraform will delete, add it to the mesh's `depends_on`, so that a destroy deletes the mesh first. To delete it while the mesh stays, first delete the mesh versions that use it.",
		Attributes: standardSchemaAttributes(
			map[string]schema.Attribute{
				"model_set_id": schema.StringAttribute{
					MarkdownDescription: "ID of the model set of the mesh's latest version. Changing it saves a new version.",
					Required:            true,
				},
				"latest_version_id": schema.StringAttribute{
					MarkdownDescription: "ID of the mesh's latest version. It changes when `model_set_id`, `inputs` or `links` change.",
					Computed:            true,
					PlanModifiers:       []planmodifier.String{latestVersionIDModifier{}},
				},
				"memory_store_id": schema.StringAttribute{
					MarkdownDescription: "ID of the memory store the mesh reads and writes. Every version of the mesh uses the same store. Removing it detaches the store and keeps its records.",
					Optional:            true,
				},
				"boundary_ids": schema.SetAttribute{
					MarkdownDescription: "IDs of the boundaries every conversation on the mesh is checked against",
					ElementType:         types.StringType,
					Optional:            true,
					Computed:            true,
					Default:             setdefault.StaticValue(types.SetValueMust(types.StringType, nil)),
				},
				"inputs": schema.SetNestedAttribute{
					MarkdownDescription: "Where requests enter the mesh. Changing them saves a new version.",
					Required:            true,
					NestedObject: schema.NestedAttributeObject{
						Attributes: map[string]schema.Attribute{
							"name": schema.StringAttribute{
								Required:            true,
								MarkdownDescription: "The name of the input, unique within the mesh. Requests name the input they enter at.",
							},
							"agent_version_id": schema.StringAttribute{
								Required:            true,
								MarkdownDescription: "The agent version that takes the requests that enter at this input.",
							},
							"responses": meshResponsesAttribute("What the mesh can answer a request that enters at this input with. Can be empty."),
						},
					},
				},
				"links": schema.SetNestedAttribute{
					MarkdownDescription: "What one agent of the mesh can send another. Changing them saves a new version. Two links can't join the same pair of agent versions, and the agent version a link starts from has to be reached from an input.",
					Required:            true,
					NestedObject: schema.NestedAttributeObject{
						Attributes: map[string]schema.Attribute{
							"name": schema.StringAttribute{
								Required:            true,
								MarkdownDescription: "The name of the tool the agent at the start of the link calls to use it.",
							},
							"description": schema.StringAttribute{
								Optional:            true,
								MarkdownDescription: "When and how to use the link. The agent at the start of the link sees it.",
							},
							"from_agent_version_id": schema.StringAttribute{
								Required:            true,
								MarkdownDescription: "The agent version the link starts from.",
							},
							"to_agent_version_id": schema.StringAttribute{
								Required:            true,
								MarkdownDescription: "The agent version the link goes to.",
							},
							"transfers_control": schema.BoolAttribute{
								Required:            true,
								MarkdownDescription: "Whether the agent at the end of the link takes over. A link that doesn't transfer control returns to the agent it started from, and needs at least one response.",
							},
							"responses": meshResponsesAttribute("What the agent at the end of the link can send back. Empty only for a link that transfers control."),
						},
					},
				},
			},
		),
	}
}

func (r *MeshResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var data MeshResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	logResourceOperation(ctx, "creating", "mesh", "")

	var tags []*pgql.Tag
	if diag := data.Tags.ElementsAs(ctx, &tags, false); diag.HasError() {
		resp.Diagnostics.Append(diag...)
		return
	}
	boundaries, diags := boundaryAssociations(ctx, data.BoundaryIds)
	resp.Diagnostics.Append(diags...)
	graph, diags := meshGraphSettings(ctx, data.Inputs, data.Links)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	createResp, err := pgql.CreateMesh(ctx, r.GetClient(), &pgql.NewMesh{
		Name:          data.Name.ValueString(),
		Description:   pgql.OptPtr(data.Description.ValueStringPointer()),
		Tags:          tags,
		ModelSetID:    data.ModelSetId.ValueString(),
		MemoryStoreID: pgql.OptPtr(data.MemoryStoreId.ValueStringPointer()),
		Boundaries:    boundaries,
		Graph:         pgql.Opt(graph),
	})
	if err != nil {
		handleAPIError(&resp.Diagnostics, err, "create mesh")
		return
	}

	resp.Diagnostics.Append(r.mapFields(ctx, &data, createResp.CreateMesh.Mesh)...)

	logResourceOperation(ctx, "created", "mesh", data.Id.ValueString())
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

func (r *MeshResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var data MeshResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	logResourceOperation(ctx, "reading", "mesh", data.Id.ValueString())

	meshResp, err := pgql.GetMesh(ctx, r.GetClient(), data.Id.ValueString())
	if err != nil {
		handleAPIErrorWithDetails(&resp.Diagnostics, err, "read", "mesh", data.Id.ValueString())
		return
	}

	resp.Diagnostics.Append(r.mapFields(ctx, &data, *meshResp.Mesh)...)
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

func (r *MeshResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var planData, stateData MeshResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &planData)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &stateData)...)
	if resp.Diagnostics.HasError() {
		return
	}

	logResourceOperation(ctx, "updating", "mesh", planData.Id.ValueString())

	var update pgql.UpdateMesh
	if !planData.Name.Equal(stateData.Name) {
		update.Name = pgql.Opt(planData.Name.ValueString())
	}
	if !planData.Description.Equal(stateData.Description) {
		update.Description = pgql.OptNil(planData.Description.ValueStringPointer())
	}
	if !planData.ModelSetId.Equal(stateData.ModelSetId) {
		update.ModelSetID = pgql.Opt(planData.ModelSetId.ValueString())
	}
	if !planData.MemoryStoreId.Equal(stateData.MemoryStoreId) {
		update.MemoryStoreID = pgql.OptNil(planData.MemoryStoreId.ValueStringPointer())
	}
	if !planData.Tags.Equal(stateData.Tags) {
		var tags []*pgql.Tag
		if diag := planData.Tags.ElementsAs(ctx, &tags, false); diag.HasError() {
			resp.Diagnostics.Append(diag...)
			return
		}
		update.Tags = pgql.Opt(tags)
	}
	if !planData.BoundaryIds.Equal(stateData.BoundaryIds) {
		boundaries, diags := boundaryAssociations(ctx, planData.BoundaryIds)
		resp.Diagnostics.Append(diags...)
		if resp.Diagnostics.HasError() {
			return
		}
		update.Boundaries = pgql.Opt(boundaries)
	}
	// An agent version that was unknown at plan time can turn out to be the
	// one the mesh already uses, so the graph is sent only when it differs.
	if !planData.Inputs.Equal(stateData.Inputs) || !planData.Links.Equal(stateData.Links) {
		graph, diags := meshGraphSettings(ctx, planData.Inputs, planData.Links)
		resp.Diagnostics.Append(diags...)
		if resp.Diagnostics.HasError() {
			return
		}
		update.Graph = pgql.Opt(graph)
	}

	updateResp, err := pgql.ModifyMesh(ctx, r.GetClient(), planData.Id.ValueString(), &update)
	if err != nil {
		handleAPIErrorWithDetails(&resp.Diagnostics, err, "update", "mesh", planData.Id.ValueString())
		return
	}

	resp.Diagnostics.Append(r.mapFields(ctx, &planData, updateResp.UpdateMesh.Mesh)...)

	logResourceOperation(ctx, "updated", "mesh", planData.Id.ValueString())
	resp.Diagnostics.Append(resp.State.Set(ctx, &planData)...)
}

func (r *MeshResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var data MeshResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	logResourceOperation(ctx, "deleting", "mesh", data.Id.ValueString())

	_, err := pgql.DeleteMesh(ctx, r.GetClient(), data.Id.ValueString())
	if err != nil {
		handleAPIErrorWithDetails(&resp.Diagnostics, err, "delete", "mesh", data.Id.ValueString())
		return
	}

	logResourceOperation(ctx, "deleted", "mesh", data.Id.ValueString())
}

func (r *MeshResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}

func (r *MeshResource) mapFields(ctx context.Context, data *MeshResourceModel, meshDetails pgql.MeshDetails) diag.Diagnostics {
	return data.MapFromGraphQL(ctx, meshDetails)
}

// latestVersionIDModifier plans the mesh's latest version ID as unchanged
// unless the plan saves a new version, which a change to the model set, the
// inputs or the links does.
type latestVersionIDModifier struct{}

func (latestVersionIDModifier) Description(ctx context.Context) string {
	return "Stays the same unless model_set_id, inputs or links change."
}

func (m latestVersionIDModifier) MarkdownDescription(ctx context.Context) string {
	return m.Description(ctx)
}

func (latestVersionIDModifier) PlanModifyString(ctx context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	if req.StateValue.IsNull() || !req.PlanValue.IsUnknown() {
		return
	}
	var plannedModelSetID, currentModelSetID types.String
	var plannedInputs, currentInputs, plannedLinks, currentLinks types.Set
	resp.Diagnostics.Append(req.Plan.GetAttribute(ctx, path.Root("model_set_id"), &plannedModelSetID)...)
	resp.Diagnostics.Append(req.State.GetAttribute(ctx, path.Root("model_set_id"), &currentModelSetID)...)
	resp.Diagnostics.Append(req.Plan.GetAttribute(ctx, path.Root("inputs"), &plannedInputs)...)
	resp.Diagnostics.Append(req.State.GetAttribute(ctx, path.Root("inputs"), &currentInputs)...)
	resp.Diagnostics.Append(req.Plan.GetAttribute(ctx, path.Root("links"), &plannedLinks)...)
	resp.Diagnostics.Append(req.State.GetAttribute(ctx, path.Root("links"), &currentLinks)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if plannedModelSetID.Equal(currentModelSetID) && plannedInputs.Equal(currentInputs) && plannedLinks.Equal(currentLinks) {
		resp.PlanValue = req.StateValue
	}
}
