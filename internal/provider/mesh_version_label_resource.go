package provider

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework-validators/resourcevalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	pgql "github.com/partite-ai/terraform-provider-partiteai/internal/graphql"
)

var _ resource.Resource = &MeshVersionLabelResource{}
var _ resource.ResourceWithImportState = &MeshVersionLabelResource{}
var _ resource.ResourceWithModifyPlan = &MeshVersionLabelResource{}
var _ resource.ResourceWithConfigValidators = &MeshVersionLabelResource{}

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
		MarkdownDescription: "Gives a mesh version a label. Callers that ask for the label run that version.\n\n" +
			"* With `mesh_version_id`, the resource labels that version. Changing `mesh_version_id` moves the label to the new version. To label the mesh's latest version, use `partiteai_mesh.<name>.latest_version_id`. The label then moves to each new version the mesh saves.\n" +
			"* With `mesh_id` alone, creating the resource labels the mesh's latest version at that time, and the label stays on that version when the mesh saves new ones. The resource names the mesh, so Terraform saves changes to the mesh before it labels. To move the label later, set `mesh_version_id`.\n" +
			"* Changing `label` renames the label of the version.\n" +
			"* A label names one version of a mesh, so applying the resource moves the label from any other version of the mesh that has it.\n" +
			"* A version has at most one label. Creating the resource, or moving the label to another version, fails if the version has another label.\n" +
			"* Destroying the resource removes the label from its version. The version stays, with its conversations and evaluation runs.\n" +
			"* A webhook destination or a schedule that names a removed or renamed label fails on its next use.",
		Attributes: map[string]schema.Attribute{
			"mesh_version_id": schema.StringAttribute{
				Optional:            true,
				Computed:            true,
				MarkdownDescription: "The ID of the mesh version to label. Changing it moves the label to that version. Without it, the resource labels the latest version of `mesh_id` when it is created.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"mesh_id": schema.StringAttribute{
				Optional:            true,
				Computed:            true,
				MarkdownDescription: "The ID of the mesh. With `mesh_id` alone, creating the resource labels the mesh's latest version at that time. With `mesh_version_id` too, it must be the version's mesh. Changing it replaces the resource.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
					stringplanmodifier.RequiresReplaceIfConfigured(),
				},
			},
			"label": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "The label. Changing it renames the label of the version.",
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

func (r *MeshVersionLabelResource) ConfigValidators(ctx context.Context) []resource.ConfigValidator {
	return []resource.ConfigValidator{
		resourcevalidator.AtLeastOneOf(path.MatchRoot("mesh_id"), path.MatchRoot("mesh_version_id")),
	}
}

// ModifyPlan marks ordinal unknown when mesh_version_id changes, and mesh_id
// too when the configuration leaves it out. They are read from the new
// version when the label is applied.
func (r *MeshVersionLabelResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if req.State.Raw.IsNull() || req.Plan.Raw.IsNull() {
		return
	}
	var plannedVersionID, currentVersionID, configuredMeshID types.String
	resp.Diagnostics.Append(req.Plan.GetAttribute(ctx, path.Root("mesh_version_id"), &plannedVersionID)...)
	resp.Diagnostics.Append(req.State.GetAttribute(ctx, path.Root("mesh_version_id"), &currentVersionID)...)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("mesh_id"), &configuredMeshID)...)
	if resp.Diagnostics.HasError() || plannedVersionID.Equal(currentVersionID) {
		return
	}
	resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, path.Root("ordinal"), types.Int64Unknown())...)
	if configuredMeshID.IsNull() {
		resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, path.Root("mesh_id"), types.StringUnknown())...)
	}
}

// meshVersion reads a mesh version, or returns nil when there is none with
// this ID.
func (r *MeshVersionLabelResource) meshVersion(ctx context.Context, id string, diags *diag.Diagnostics) *pgql.MeshVersionDetails {
	versionResp, err := pgql.GetMeshVersion(ctx, r.GetClient(), id)
	if err != nil {
		handleAPIErrorWithDetails(diags, err, "read", "mesh version", id)
		return nil
	}
	return versionResp.MeshVersion
}

// label gives the version the label, and moves the label from any other
// version of the mesh that has it. A version has at most one label, so it
// fails if the version has a label other than ownLabel, the label the resource
// gave the version before.
func (r *MeshVersionLabelResource) label(ctx context.Context, data *MeshVersionLabelResourceModel, ownLabel string) diag.Diagnostics {
	var diags diag.Diagnostics
	versionID := data.MeshVersionId.ValueString()
	label := data.Label.ValueString()
	version := r.meshVersion(ctx, versionID, &diags)
	if diags.HasError() {
		return diags
	}
	if version == nil {
		diags.AddError("Not found", "No mesh version has ID "+versionID)
		return diags
	}
	if !data.MeshId.IsUnknown() && !data.MeshId.IsNull() && data.MeshId.ValueString() != version.Mesh.Id {
		diags.AddError(
			"Mesh version of another mesh",
			fmt.Sprintf("Mesh version %s belongs to mesh %s, not to mesh_id %s.", versionID, version.Mesh.Id, data.MeshId.ValueString()),
		)
		return diags
	}
	if version.Label != nil && *version.Label != label && *version.Label != ownLabel {
		diags.AddError(
			"Mesh version already labeled",
			fmt.Sprintf("Version %d of mesh %s already has the label %q, and a version has at most one label.", version.Ordinal, version.Mesh.Id, *version.Label),
		)
		return diags
	}
	labelResp, err := pgql.LabelMeshVersion(ctx, r.GetClient(), versionID, label, true)
	if err != nil {
		handleAPIErrorWithDetails(&diags, err, "label", "mesh version", versionID)
		return diags
	}
	diags.Append(data.MapFromGraphQL(ctx, labelResp.LabelMeshVersion)...)
	return diags
}

// unlabel removes the label from the version, if the version still has it.
func (r *MeshVersionLabelResource) unlabel(ctx context.Context, versionID, label string) diag.Diagnostics {
	var diags diag.Diagnostics
	version := r.meshVersion(ctx, versionID, &diags)
	if diags.HasError() || version == nil || version.Label == nil || *version.Label != label {
		return diags
	}
	if _, err := pgql.UnlabelMeshVersion(ctx, r.GetClient(), versionID); err != nil {
		handleAPIErrorWithDetails(&diags, err, "remove the label of", "mesh version", versionID)
	}
	return diags
}

func (r *MeshVersionLabelResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var data MeshVersionLabelResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	logResourceOperation(ctx, "creating", "mesh_version_label", data.MeshVersionId.ValueString())

	// Without mesh_version_id in the configuration, the resource labels the
	// mesh's latest version.
	if data.MeshVersionId.IsUnknown() {
		latestResp, err := pgql.GetLatestMeshVersion(ctx, r.GetClient(), data.MeshId.ValueString())
		if err != nil {
			handleAPIErrorWithDetails(&resp.Diagnostics, err, "read the latest version of", "mesh", data.MeshId.ValueString())
			return
		}
		if latestResp.Mesh == nil {
			resp.Diagnostics.AddError("Not found", "No mesh has ID "+data.MeshId.ValueString())
			return
		}
		data.MeshVersionId = types.StringValue(latestResp.Mesh.LatestVersion.Id)
	}
	resp.Diagnostics.Append(r.label(ctx, &data, "")...)
	if resp.Diagnostics.HasError() {
		return
	}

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

	version := r.meshVersion(ctx, data.MeshVersionId.ValueString(), &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	if version == nil {
		resp.State.RemoveResource(ctx)
		return
	}

	resp.Diagnostics.Append(data.MapFromGraphQL(ctx, *version)...)
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

func (r *MeshVersionLabelResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state MeshVersionLabelResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	logResourceOperation(ctx, "updating", "mesh_version_label", plan.MeshVersionId.ValueString())

	ownLabel := ""
	if plan.MeshVersionId.Equal(state.MeshVersionId) {
		ownLabel = state.Label.ValueString()
	}
	resp.Diagnostics.Append(r.label(ctx, &plan, ownLabel)...)
	if resp.Diagnostics.HasError() {
		return
	}
	// Moving the label within a mesh removes it from the old version. When the
	// label was renamed too, or the old version belongs to another mesh, the
	// old version still has it.
	if !plan.MeshVersionId.Equal(state.MeshVersionId) {
		resp.Diagnostics.Append(r.unlabel(ctx, state.MeshVersionId.ValueString(), state.Label.ValueString())...)
		if resp.Diagnostics.HasError() {
			return
		}
	}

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

	resp.Diagnostics.Append(r.unlabel(ctx, data.MeshVersionId.ValueString(), data.Label.ValueString())...)
	if resp.Diagnostics.HasError() {
		return
	}

	logResourceOperation(ctx, "deleted", "mesh_version_label", data.MeshVersionId.ValueString())
}

func (r *MeshVersionLabelResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("mesh_version_id"), req, resp)
}
