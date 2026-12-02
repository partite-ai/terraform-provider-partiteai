package provider

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

const meshBase = "partiteai_mesh.base"

// meshGraphToAgent is partiteai_agent.to, which the links of the graph tests
// go to. They start from partiteai_agent.base, where requests enter.
const meshGraphToAgent = `
resource "partiteai_agent" "to" {
  name               = "link-to"
  model_complexity   = "LOW"
  task_instructions  = "Answer."
  input_message_type = jsonencode({ type = "object", properties = {} })
}
`

// meshGraphConfig is partiteai_mesh.base with the given elements of inputs
// and links.
func meshGraphConfig(inputs, links string) string {
	return meshGraphConfigWithBaseAgent(baseAgent, inputs, links)
}

// meshGraphConfigWithBaseAgent is meshGraphConfig with the given block as
// partiteai_agent.base. An older version of the mesh can still use
// partiteai_agent.to after the links stop naming it, so the mesh depends on it
// and a destroy deletes the mesh first.
func meshGraphConfigWithBaseAgent(baseAgentBlock, inputs, links string) string {
	return baseChain + baseAgentBlock + meshGraphToAgent + `
resource "partiteai_mesh" "base" {
  name         = "base-mesh"
  model_set_id = partiteai_model_set.base.id
  depends_on   = [partiteai_agent.to]
  inputs       = [` + inputs + `]
  links        = [` + links + `]
}
`
}

// meshGraphInput is an input named acc_input on partiteai_agent.base, whose
// one response has the given description.
func meshGraphInput(responseDescription string) string {
	return fmt.Sprintf(`
    {
      name             = "acc_input"
      agent_version_id = partiteai_agent.base.version_id
      responses = [
        {
          name        = "success"
          description = %q
          message_type = jsonencode({
            type = "object"
            properties = {
              answer = { type = "string", description = "The answer." }
            }
            required = ["answer"]
          })
        },
      ]
    },
`, responseDescription)
}

// meshGraphCallLink is a link from partiteai_agent.base to
// partiteai_agent.to that returns control, with one response.
func meshGraphCallLink(name string) string {
	return fmt.Sprintf(`
    {
      name                  = %q
      description           = "From one agent to the next."
      from_agent_version_id = partiteai_agent.base.version_id
      to_agent_version_id   = partiteai_agent.to.version_id
      transfers_control     = false
      responses = [
        {
          name        = "done"
          description = "Finished."
          message_type = jsonencode({
            type = "object"
            properties = {
              answer = { type = "string", description = "The answer." }
            }
            required = ["answer"]
          })
        },
      ]
    },
`, name)
}

// meshGraphTransferLink is a link from partiteai_agent.base to
// partiteai_agent.to that hands over control, with no description and no
// responses.
const meshGraphTransferLink = `
    {
      name                  = "hand_over"
      from_agent_version_id = partiteai_agent.base.version_id
      to_agent_version_id   = partiteai_agent.to.version_id
      transfers_control     = true
      responses             = []
    },
`

// meshFirstVersionLabel labels the mesh's first version, so a later step can
// tell whether the mesh saved a new one.
const meshFirstVersionLabel = `
resource "partiteai_mesh_version_label" "first" {
  mesh_id = partiteai_mesh.base.id
  label   = "first"
}
`

// meshSavedANewVersion checks whether the mesh's latest version is still the
// one the label meshFirstVersionLabel made holds.
func meshSavedANewVersion(saved bool) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		mesh, ok := s.RootModule().Resources[meshBase]
		if !ok {
			return fmt.Errorf("%s is not in state", meshBase)
		}
		label, ok := s.RootModule().Resources["partiteai_mesh_version_label.first"]
		if !ok {
			return fmt.Errorf("partiteai_mesh_version_label.first is not in state")
		}
		latest := mesh.Primary.Attributes["latest_version_id"]
		first := label.Primary.Attributes["mesh_version_id"]
		if saved && latest == first {
			return fmt.Errorf("the mesh's latest version is still its first version, %s", first)
		}
		if !saved && latest != first {
			return fmt.Errorf("the mesh saved a new version %s; want it to stay at %s", latest, first)
		}
		return nil
	}
}

func TestAccMesh_graph(t *testing.T) {
	withCallLink := meshGraphConfig(meshGraphInput("It worked."), meshGraphCallLink("call_next")) + meshFirstVersionLabel
	withTransferLink := meshGraphConfig(meshGraphInput("It worked."), meshGraphTransferLink) + meshFirstVersionLabel
	accTest(t,
		resource.TestStep{
			Config: withCallLink,
			Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttr(meshBase, "inputs.#", "1"),
				resource.TestCheckTypeSetElemNestedAttrs(meshBase, "inputs.*", map[string]string{
					"name":        "acc_input",
					"responses.#": "1",
				}),
				resource.TestCheckTypeSetElemAttrPair(meshBase, "inputs.*.agent_version_id", "partiteai_agent.base", "version_id"),
				resource.TestCheckResourceAttr(meshBase, "links.#", "1"),
				resource.TestCheckTypeSetElemNestedAttrs(meshBase, "links.*", map[string]string{
					"name":              "call_next",
					"description":       "From one agent to the next.",
					"transfers_control": "false",
					"responses.#":       "1",
				}),
				resource.TestCheckTypeSetElemAttrPair(meshBase, "links.*.to_agent_version_id", "partiteai_agent.to", "version_id"),
				resource.TestCheckResourceAttrPair(meshBase, "latest_version_id", "partiteai_mesh_version_label.first", "mesh_version_id"),
			),
		},
		resource.TestStep{
			Config: withTransferLink,
			Check: resource.ComposeAggregateTestCheckFunc(
				meshSavedANewVersion(true),
				resource.TestCheckTypeSetElemNestedAttrs(meshBase, "links.*", map[string]string{
					"name":              "hand_over",
					"transfers_control": "true",
					"responses.#":       "0",
				}),
			),
		},
		resource.TestStep{
			Config:            withTransferLink,
			ResourceName:      meshBase,
			ImportState:       true,
			ImportStateVerify: true,
		},
		resource.TestStep{
			Config: meshGraphConfig(meshGraphInput("It worked."), "") + meshFirstVersionLabel,
			Check:  resource.TestCheckResourceAttr(meshBase, "links.#", "0"),
		},
	)
}

// Saving an agent makes a new agent version, and the mesh follows it with a
// new mesh version.
func TestAccMesh_agentChangeSavesAMeshVersion(t *testing.T) {
	instructions := func(text string) string {
		return meshGraphConfigWithBaseAgent(fmt.Sprintf(`
resource "partiteai_agent" "base" {
  name               = "base-agent"
  model_complexity   = "MEDIUM"
  task_instructions  = %q
  input_message_type = jsonencode({ type = "object", properties = {} })
}
`, text), meshGraphInput("It worked."), "") + meshFirstVersionLabel
	}
	accTest(t,
		resource.TestStep{
			Config: instructions("Answer the question."),
		},
		resource.TestStep{
			Config: instructions("Answer the question briefly."),
			Check: resource.ComposeAggregateTestCheckFunc(
				meshSavedANewVersion(true),
				resource.TestCheckTypeSetElemAttrPair(meshBase, "inputs.*.agent_version_id", "partiteai_agent.base", "version_id"),
			),
		},
	)
}

// An agent's name is not versioned. Its version ID is unknown while the rename
// is planned, but once it is known to be the same, the mesh saves nothing.
func TestAccMesh_agentRenameKeepsTheMeshVersion(t *testing.T) {
	named := func(name string) string {
		return meshGraphConfigWithBaseAgent(fmt.Sprintf(`
resource "partiteai_agent" "base" {
  name               = %q
  model_complexity   = "MEDIUM"
  task_instructions  = "Answer the question."
  input_message_type = jsonencode({ type = "object", properties = {} })
}
`, name), meshGraphInput("It worked."), "") + meshFirstVersionLabel
	}
	accTest(t,
		resource.TestStep{
			Config: named("base-agent"),
		},
		resource.TestStep{
			Config: named("renamed-agent"),
			Check:  meshSavedANewVersion(false),
		},
	)
}

func TestAccMesh_modelSetChangeSavesAVersion(t *testing.T) {
	modelSet := func(id string) string {
		return baseChain + baseAgent + meshFirstVersionLabel + `
resource "partiteai_model_set" "other" {
  name = "other-set"
  default_model_profile = {
    id = partiteai_model_profile.base.id
  }
  rules = []
}

resource "partiteai_mesh" "base" {
  name         = "base-mesh"
  model_set_id = ` + id + `
  # The first version keeps using the first model set.
  depends_on   = [partiteai_model_set.base]
  inputs       = [` + meshGraphInput("It worked.") + `]
  links        = []
}
`
	}
	accTest(t,
		resource.TestStep{
			Config: modelSet("partiteai_model_set.base.id"),
		},
		resource.TestStep{
			Config: modelSet("partiteai_model_set.other.id"),
			Check: resource.ComposeAggregateTestCheckFunc(
				meshSavedANewVersion(true),
				resource.TestCheckResourceAttrPair(meshBase, "model_set_id", "partiteai_model_set.other", "id"),
				resource.TestCheckResourceAttr(meshBase, "inputs.#", "1"),
			),
		},
	)
}

// The server checks the graph as a whole. A link from an agent that no input
// reaches is refused.
func TestAccMesh_unreachableLinkIsRefused(t *testing.T) {
	accTest(t, resource.TestStep{
		Config:      meshGraphConfig("", meshGraphCallLink("call_next")),
		ExpectError: regexp.MustCompile(`(?s)no\s+input\s+of\s+the\s+mesh\s+reaches`),
	})
}

var webhookConfig = meshGraphConfig(meshGraphInput("It worked."), "") + `
resource "partiteai_webhook_destination" "test" {
  name       = "acc-webhook"
  mesh_id    = partiteai_mesh.base.id
  input_name = "acc_input"
}

data "partiteai_webhook_destination" "test" {
  id = partiteai_webhook_destination.test.id
}
`

func TestAccWebhookDestination_basic(t *testing.T) {
	accTest(t,
		resource.TestStep{
			Config: webhookConfig,
			Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttr("partiteai_webhook_destination.test", "name", "acc-webhook"),
				resource.TestCheckResourceAttrSet("partiteai_webhook_destination.test", "external_id"),
				resource.TestCheckResourceAttrSet("partiteai_webhook_destination.test", "invoke_url"),
				// The data source has to expose the same computed URL.
				resource.TestCheckResourceAttrPair(
					"data.partiteai_webhook_destination.test", "invoke_url",
					"partiteai_webhook_destination.test", "invoke_url"),
			),
		},
		resource.TestStep{
			Config:            webhookConfig,
			ResourceName:      "partiteai_webhook_destination.test",
			ImportState:       true,
			ImportStateVerify: true,
		},
	)
}

func TestAccApiKey_basic(t *testing.T) {
	config := func(name string) string {
		return fmt.Sprintf(`
resource "partiteai_api_key" "test" {
  name   = %q
  scopes = ["configuration:read", "configuration:write"]
}

data "partiteai_api_key" "test" {
  id = partiteai_api_key.test.id
}
`, name)
	}
	accTest(t,
		resource.TestStep{
			Config: config("acc-key"),
			Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttr("partiteai_api_key.test", "scopes.#", "2"),
				resource.TestCheckResourceAttrSet("partiteai_api_key.test", "kid"),
				resource.TestCheckResourceAttrSet("partiteai_api_key.test", "secret"),
				apiKeyTokenMatchesKidAndSecret("partiteai_api_key.test"),
				resource.TestCheckResourceAttrPair(
					"data.partiteai_api_key.test", "kid",
					"partiteai_api_key.test", "kid"),
			),
		},
		// The secret and token come back only on create, so an update keeps
		// what state has.
		resource.TestStep{
			Config: config("acc-key-renamed"),
			Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttr("partiteai_api_key.test", "name", "acc-key-renamed"),
				apiKeyTokenMatchesKidAndSecret("partiteai_api_key.test"),
			),
		},
	)
}

// apiKeyTokenMatchesKidAndSecret checks that the token in state is the one
// made from the key ID and secret.
func apiKeyTokenMatchesKidAndSecret(name string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[name]
		if !ok {
			return fmt.Errorf("%s is not in state", name)
		}
		attrs := rs.Primary.Attributes
		want := "prt_ak_" + attrs["kid"] + "_" + attrs["secret"]
		if attrs["kid"] == "" || attrs["secret"] == "" || attrs["token"] != want {
			return fmt.Errorf("%s: token does not match prt_ak_<kid>_<secret>", name)
		}
		return nil
	}
}
