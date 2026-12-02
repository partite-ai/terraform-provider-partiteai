package provider

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

// labelMesh is a mesh with one input.
func labelMesh() string {
	return meshGraphConfig(meshGraphInput("It worked."), "")
}

// labelMeshChanged is labelMesh with a change to the input, so applying it
// saves a new version of the mesh.
func labelMeshChanged() string {
	return meshGraphConfig(meshGraphInput("It still works."), "")
}

func labelBlock(name, label string) string {
	return fmt.Sprintf(`
resource "partiteai_mesh_version_label" %q {
  mesh_id = partiteai_mesh.base.id
  label   = %q
}
`, name, label)
}

const labelA = "partiteai_mesh_version_label.a"

const labelDataSource = `
data "partiteai_mesh_version_label" "found" {
  mesh_id = partiteai_mesh_version_label.a.mesh_id
  label   = partiteai_mesh_version_label.a.label
}
`

func TestAccMeshVersionLabel_basic(t *testing.T) {
	renamed := labelMesh() + labelBlock("a", "new") + labelDataSource
	accTest(t,
		resource.TestStep{
			Config: labelMesh() + labelBlock("a", "old") + labelDataSource,
			Check: resource.ComposeTestCheckFunc(
				resource.TestCheckResourceAttr(labelA, "ordinal", "1"),
				resource.TestCheckResourceAttrPair("data.partiteai_mesh_version_label.found", "mesh_version_id", labelA, "mesh_version_id"),
				resource.TestCheckResourceAttr("data.partiteai_mesh_version_label.found", "ordinal", "1"),
			),
		},
		resource.TestStep{
			Config: renamed,
			ConfigPlanChecks: resource.ConfigPlanChecks{
				PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction(labelA, plancheck.ResourceActionUpdate),
				},
			},
			Check: resource.TestCheckResourceAttrPair("data.partiteai_mesh_version_label.found", "mesh_version_id", labelA, "mesh_version_id"),
		},
		resource.TestStep{
			Config:            renamed,
			ResourceName:      labelA,
			ImportState:       true,
			ImportStateVerify: true,
			ImportStateIdFunc: func(s *terraform.State) (string, error) {
				return s.RootModule().Resources[labelA].Primary.Attributes["mesh_version_id"], nil
			},
			ImportStateVerifyIdentifierAttribute: "mesh_version_id",
		},
	)
}

// The last step uses the label again. It succeeds only if the destroy removed
// the label from the first version.
func TestAccMeshVersionLabel_destroyRemovesTheLabel(t *testing.T) {
	accTest(t,
		resource.TestStep{
			Config: labelMesh() + labelBlock("a", "a-baseline"),
		},
		resource.TestStep{
			Config: labelMesh(),
		},
		resource.TestStep{
			Config: labelMesh() + labelBlock("a", "a-baseline"),
		},
	)
}

// A label stays on the version it labeled when the mesh saves a new one.
func TestAccMeshVersionLabel_staysOnItsVersion(t *testing.T) {
	accTest(t,
		resource.TestStep{
			Config: labelMesh() + labelBlock("a", "stable"),
			Check:  resource.TestCheckResourceAttrPair(labelA, "mesh_version_id", meshBase, "latest_version_id"),
		},
		resource.TestStep{
			Config: labelMeshChanged() + labelBlock("a", "stable"),
			ConfigPlanChecks: resource.ConfigPlanChecks{
				PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction(labelA, plancheck.ResourceActionNoop),
				},
			},
			Check: resource.ComposeTestCheckFunc(
				resource.TestCheckResourceAttr(labelA, "ordinal", "1"),
				labelIsNotOnTheLatestVersion(labelA),
			),
		},
	)
}

// A version has at most one label, so a second label for the same latest
// version is refused rather than replacing the first.
func TestAccMeshVersionLabel_secondLabelOnTheLatestVersionFails(t *testing.T) {
	accTest(t,
		resource.TestStep{
			Config: labelMesh() + labelBlock("a", "one") + `
resource "partiteai_mesh_version_label" "b" {
  mesh_id    = partiteai_mesh.base.id
  label      = "two"
  depends_on = [partiteai_mesh_version_label.a]
}
`,
			ExpectError: regexp.MustCompile(`(?s)already\s+has\s+the\s+label\s+"one"`),
		},
	)
}

// labelIsNotOnTheLatestVersion checks that the label's version is not the
// mesh's latest version.
func labelIsNotOnTheLatestVersion(name string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		label, ok := s.RootModule().Resources[name]
		if !ok {
			return fmt.Errorf("%s is not in state", name)
		}
		mesh, ok := s.RootModule().Resources[meshBase]
		if !ok {
			return fmt.Errorf("%s is not in state", meshBase)
		}
		if label.Primary.Attributes["mesh_version_id"] == mesh.Primary.Attributes["latest_version_id"] {
			return fmt.Errorf("%s labels the mesh's latest version", name)
		}
		return nil
	}
}

func TestAccMeshVersionLabel_emptyLabelFails(t *testing.T) {
	accTest(t,
		resource.TestStep{
			Config:      labelMesh() + labelBlock("a", ""),
			ExpectError: regexp.MustCompile(`(?is)length.*at least 1`),
		},
	)
}

func TestAccMeshVersionLabelDataSource_unknownLabelFails(t *testing.T) {
	accTest(t, resource.TestStep{
		Config: labelMesh() + `
data "partiteai_mesh_version_label" "missing" {
  mesh_id = partiteai_mesh.base.id
  label   = "missing"
}
`,
		ExpectError: regexp.MustCompile(`(?s)has no version with the label\s+"missing"`),
	})
}
