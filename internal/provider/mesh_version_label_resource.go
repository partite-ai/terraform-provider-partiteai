package provider

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"

	pgql "github.com/partite-ai/terraform-provider-partiteai/internal/graphql"
)

var _ resource.Resource = &MeshVersionLabelResource{}
var _ resource.ResourceWithImportState = &MeshVersionLabelResource{}

func NewMeshVersionLabelResource() resource.Resource {
	return &MeshVersionLabelResource{
		BaseResource: NewBaseResource("mesh_version_label"),
	}
}

type MeshVersionLabelResource struct {
	BaseResource
}

type MeshVersionLabelResourceModel struct {
	MeshVersionLabelBaseModel
}

func (r *MeshVersionLabelResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Labels a mesh version. Creating the resource labels the mesh's latest version at that time. The resource then follows that version by its ID.\n\n" +
			"* The resource names the mesh by `mesh_id`, so Terraform saves changes to the mesh's model set, inputs and links, which make a new latest version, before it labels.\n" +
			"* Changing `label` renames the label of that version. It does not move the label to a newer version. To move the label to the mesh's latest version, run `terraform apply -replace=<address>`. Terraform removes the label from the old version, then labels the latest.\n" +
			"* A version has at most one label, so creating the resource fails when the latest version already has another label. Save a new version of the mesh first.\n" +
			"* Destroying the resource removes the label. The version stays, with its conversations and evaluation runs. If you apply the same configuration again, the resource labels the mesh's latest version, which may not be the old one. To keep the label when you remove the resource, use a `removed` block that has `lifecycle { destroy = false }`.\n" +
			"* A webhook destination or a schedule that names a removed or renamed label fails on its next use.",
		Attributes: map[string]schema.Attribute{
			"mesh_version_id": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "The ID of the labeled mesh version.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"mesh_id": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "The ID of the mesh. Changing it replaces the resource.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"label": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "The label of the mesh version. Changing it renames the version.",
				Validators:          []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"ordinal": schema.Int64Attribute{
				Computed:            true,
				MarkdownDescription: "The ordinal of the labeled mesh version.",
				PlanModifiers:       []planmodifier.Int64{int64planmodifier.UseStateForUnknown()},
			},
		},
	}
}

func (r *MeshVersionLabelResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var data MeshVersionLabelResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	logResourceOperation(ctx, "creating", "mesh_version_label", "")

	latestResp, err := pgql.GetLatestMeshVersion(ctx, r.GetClient(), data.MeshId.ValueString())
	if err != nil {
		handleAPIErrorWithDetails(&resp.Diagnostics, err, "read the latest version of", "mesh", data.MeshId.ValueString())
		return
	}
	if latestResp.Mesh == nil {
		resp.Diagnostics.AddError("Not found", "No mesh has ID "+data.MeshId.ValueString())
		return
	}
	latest := latestResp.Mesh.LatestVersion
	if latest.Label != nil && *latest.Label != data.Label.ValueString() {
		resp.Diagnostics.AddError(
			"Latest version already labeled",
			fmt.Sprintf("The latest version of mesh %s already has the label %q, and a version has at most one label. Save a new version of the mesh first.", data.MeshId.ValueString(), *latest.Label),
		)
		return
	}

	// Without override, a label another version holds fails rather than moving.
	labelResp, err := pgql.LabelMeshVersion(ctx, r.GetClient(), latest.Id, data.Label.ValueString(), false)
	if err != nil {
		handleAPIError(&resp.Diagnostics, err, "create mesh version label")
		return
	}

	resp.Diagnostics.Append(data.MapFromGraphQL(ctx, labelResp.LabelMeshVersion)...)
	logResourceOperation(ctx, "created", "mesh_version_label", data.MeshVersionId.ValueString())
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

func (r *MeshVersionLabelResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var data MeshVersionLabelResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	logResourceOperation(ctx, "reading", "mesh_version_label", data.MeshVersionId.ValueString())

	versionResp, err := pgql.GetMeshVersion(ctx, r.GetClient(), data.MeshVersionId.ValueString())
	if err != nil {
		handleAPIErrorWithDetails(&resp.Diagnostics, err, "read", "mesh_version_label", data.MeshVersionId.ValueString())
		return
	}
	if versionResp.MeshVersion == nil {
		resp.State.RemoveResource(ctx)
		return
	}

	resp.Diagnostics.Append(data.MapFromGraphQL(ctx, *versionResp.MeshVersion)...)
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

func (r *MeshVersionLabelResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state MeshVersionLabelResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	logResourceOperation(ctx, "updating", "mesh_version_label", state.MeshVersionId.ValueString())

	labelResp, err := pgql.LabelMeshVersion(ctx, r.GetClient(), state.MeshVersionId.ValueString(), plan.Label.ValueString(), true)
	if err != nil {
		handleAPIErrorWithDetails(&resp.Diagnostics, err, "update", "mesh_version_label", state.MeshVersionId.ValueString())
		return
	}

	resp.Diagnostics.Append(plan.MapFromGraphQL(ctx, labelResp.LabelMeshVersion)...)
	logResourceOperation(ctx, "updated", "mesh_version_label", plan.MeshVersionId.ValueString())
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *MeshVersionLabelResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var data MeshVersionLabelResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	logResourceOperation(ctx, "deleting", "mesh_version_label", data.MeshVersionId.ValueString())

	if _, err := pgql.UnlabelMeshVersion(ctx, r.GetClient(), data.MeshVersionId.ValueString()); err != nil {
		handleAPIErrorWithDetails(&resp.Diagnostics, err, "delete", "mesh_version_label", data.MeshVersionId.ValueString())
		return
	}

	logResourceOperation(ctx, "deleted", "mesh_version_label", data.MeshVersionId.ValueString())
}

func (r *MeshVersionLabelResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("mesh_version_id"), req, resp)
}
