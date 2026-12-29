## Unreleased

FEATURES:

* resource/partiteai_mesh_version_label: `mesh_version_id` can now be set, and
  the resource labels that version. Changing `mesh_version_id` moves the label
  to the new version. To label the mesh's latest version, use
  `partiteai_mesh.<name>.latest_version_id`. The label then moves to each new
  version the mesh saves. With `mesh_id` alone, the resource labels the mesh's
  latest version when it is created, as before. `mesh_id` is now optional, and
  one of the two is required.

ENHANCEMENTS:

* resource/partiteai_rubric, data-source/partiteai_rubric: each metric now has
  `tags`. A metric with tags scores only the agents that have at least one of
  them.
* resource/partiteai_mesh_version_label: when another version of the mesh has
  the label, creating the resource moves the label to its version. Before, it
  failed.
* resource/partiteai_mesh_version_label: destroying the resource removes the
  label only if its version still has it.

## 0.1.0 (Unreleased)

BREAKING CHANGES:

* resource/partiteai_task_definition is now `partiteai_client_task_definition`,
  and data-source/partiteai_task_definition is now
  `partiteai_client_task_definition`. A client task is one kind of task a
  request can wait on; tool call approvals are another. To keep a resource
  under the new name without replacing it, rename its block and add a moved
  block (Terraform 1.8 or later):

  ```hcl
  moved {
    from = partiteai_task_definition.ask_question
    to   = partiteai_client_task_definition.ask_question
  }
  ```

  A data source needs only the rename.
* resource/partiteai_agent: `tasks` is now `client_tasks`. The same goes for
  data-source/partiteai_agent. Existing state needs nothing: the next refresh
  reads `client_tasks` from the server.
* resource/partiteai_mcp_connection: `stdio_transport` is removed. Mesh no
  longer runs MCP servers as child processes, so there is nothing behind it.
  Replace a stdio connection with `tunnel_transport`, and run the server
  yourself with `partite-mcp-relay`, which launches it over stdio the same way
  and reaches mesh over an outbound tunnel.
* data-source/partiteai_mcp_connection: `stdio_transport` is removed, for the
  same reason.
* resource/partiteai_user_metric is now `partiteai_judge_metric`, and
  data-source/partiteai_user_metric is now `partiteai_judge_metric`. Every
  judged metric is one kind now, so the old split between metrics of your own
  and ones that came with the product is gone. A judge metric requires
  `category` and `scope`.
* data-source/partiteai_system_metric is removed. The judged metrics it read are
  now judge metrics every organization starts with, editable like any other:
  find one by name with the `partiteai_judge_metric` data source. The computed
  ones are read with the new `partiteai_computed_metric` data source.
* resource/partiteai_rubric: in `metrics`, `user_metric_id` is now
  `judge_metric_id` and `system_metric_key` is now `computed_metric_key`. A
  setting that does not apply to the kind of metric is refused at plan time:
  `trial_count`, `complexity` and `input_values` are for judge metrics, and the
  score bounds for computed ones. `input_values` can't be an empty object; leave
  it out instead.
* data-source/partiteai_rubric: the same renames in `metrics`.
* data-source/partiteai_model_provider: the server no longer returns provider
  secrets, so `api_key` and `api_token` are removed. Each is replaced by a
  boolean saying whether it is set: `api_key_set` and `api_token_set`.
* resource/partiteai_model_provider: secrets are write-only and never stored in
  state. `api_key` is now `api_key_wo` and `api_token` is `api_token_wo`.
  Terraform can't see a write-only value change, so to send a new secret
  change the new `credentials_version` attribute (default 1) along with it. An
  update that changes neither it nor the provider's other settings leaves the
  stored secret alone. This also makes the resource work against servers that
  no longer return provider secrets.
* resource/partiteai_mesh_version_label: `id` is now `mesh_version_id`. The
  resource does not create an object of its own. It labels a mesh version, and
  the attribute holds the ID of that version. In route `segments`, change
  `partiteai_mesh_version_label.<name>.id` to
  `partiteai_mesh_version_label.<name>.mesh_version_id`. The state of a label
  created with v1.0.19 has no `mesh_version_id`, so the next plan creates the
  label again. To keep the label on its version, remove the resource from state
  and import it by its mesh version ID.
* data-source/partiteai_mesh_version_label: `id` is now `mesh_version_id`, for
  the same reason.
* resource/partiteai_model_provider: `google_genai.vertex` is removed. Mesh
  supports Google models only through the Gemini API, so use
  `google_genai.gemini` with an API key.
* data-source/partiteai_model_provider: `google_genai.vertex` is removed, for
  the same reason.
* resource/partiteai_mesh_input and resource/partiteai_mesh_link are removed,
  and so are data-source/partiteai_mesh_input and
  data-source/partiteai_mesh_link. A mesh version no longer changes after it
  is saved, and a mesh's graph is saved as a whole. The inputs and links are
  now the required `inputs` and `links` attributes of `partiteai_mesh`. A
  change to them, or to `model_set_id`, saves a new version of the mesh.
  * Inputs and links name agent versions only, with `agent_version_id`,
    `from_agent_version_id` and `to_agent_version_id`. Use
    `partiteai_agent.<name>.version_id`, so that saving the agent saves a new
    mesh version that uses it. `agent_id`, `from_agent_id` and `to_agent_id`
    are gone.
  * A link's `transfers_control` and `responses` are required, and its
    `description` is optional. An input's `responses` is required. Use `[]`
    for none.
  * A mesh with no inputs or links needs `inputs = []` and `links = []`.
  * To move existing configuration: move each input and link block into its
    mesh's `inputs` and `links`, and remove anything that refers to the old
    resources, such as `depends_on` and `input_name =
    partiteai_mesh_input.<name>.name`. Then remove the old resources from
    state with `terraform state rm`. That doesn't delete them. The next plan
    should show no change to the mesh. If it does, applying saves a new mesh
    version.
* resource/partiteai_mesh: `draft_version_id` is now `latest_version_id`, the
  ID of the mesh's newest version. Older versions keep the model set and agent
  versions they use, so a model set or an agent can't be deleted while any
  version of a mesh uses it. When a mesh stops using one that Terraform will
  delete, add it to the mesh's `depends_on`.
* data-source/partiteai_mesh: `draft_version_id` is now `latest_version_id`,
  and `inputs` and `links` read the latest version's graph.
* resource/partiteai_mesh_version_label: creating the resource labels the
  mesh's latest version. Every saved version is frozen now, so creating it no
  longer freezes a draft or starts a new one. It fails when the latest version
  already has another label. Labels made before stay on their versions.

FEATURES:

* **New Resource:** `partiteai_boundary`. A boundary's `rules` each refuse an
  action, such as creating a conversation or calling a tool, when their CEL
  `when` holds, or make a tool call wait for approval. Its `modifications` set
  tags, tracing or tool call arguments on what those actions do. A rule or
  modification that doesn't compile is refused when the boundary is saved, and
  `warnings` says what is likely wrong with one that does.
* **New Data Source:** `partiteai_boundary`, found by `id`.
* **New Resource:** `partiteai_access_point`. An access point lets callers who
  sign in with a token from a trusted issuer into meshes. Each of its `issuers`
  takes a `jwks_url` or a `jwks`. An issuer's `audience` defaults to the access
  point's `url`; `check_audience = false` stops checking it.
* **New Data Source:** `partiteai_access_point`, found by `id`.
* **New Resource:** `partiteai_access_point_client`. A client signs in to its
  access point with its `client_id` and a secret, and gets a token carrying its
  `claims`.
* **New Data Source:** `partiteai_access_point_client`, found by `id`.
* **New Resource:** `partiteai_access_point_client_secret`. A client has no
  secret until one is made with this resource, and can have several, so a
  secret is replaced without changing the client ID. `secret` is readable only
  when it is made.
* resource/partiteai_mesh and resource/partiteai_access_point: `boundary_ids`
  attaches boundaries. The same goes for data-source/partiteai_mesh and
  data-source/partiteai_access_point.
* **New Resource:** `partiteai_skill`. A skill is a folder of text files, given
  as `files` by path, `SKILL.md` among them. Its own `name` is unique; the name
  `SKILL.md` declares is what agents see.
* **New Data Source:** `partiteai_skill`, found by `id` or `name`.
* resource/partiteai_agent: `skills` gives an agent skills to load. No two of an
  agent's skills can declare the same name.
* data-source/partiteai_agent: `skills`.
* resource/partiteai_task_definition: `ui_forms` gives a task UIs a client can
  show to complete it, keyed by form type. The only type is `A2UI`, whose
  definition is JSON. A change replaces all of the task's forms.
* data-source/partiteai_task_definition: `ui_forms`.
* **New Data Source:** `partiteai_a2ui_basic_form` builds an A2UI form for a
  task definition's `ui_forms` from the basic catalog's components, with a
  block for each component type. A property that can be bound or computed has
  `_path` and `_call` forms beside it, such as `text_path`.
* **New Data Source:** `partiteai_a2ui_form` builds an A2UI form from
  components given as a type and a JSON object of properties, from the basic
  catalog or a `catalog` of your own.
  Both check the form against its catalog at plan time.
* resource/partiteai_model_provider: `fireworks` (`api_key_wo`, optional
  `account_id`) and `cerebras` (`api_key_wo`) provider types.
* data-source/partiteai_model_provider: `fireworks` (`api_key_set`,
  `account_id`) and `cerebras` (`api_key_set`). Before this, a provider of
  either type read back with every block empty.
* resource/partiteai_model_provider: `bedrock` provider type (`region`, and
  exactly one of `api_key_wo` and `static_keys` with `access_key_id` and
  `secret_access_key_wo`).
* data-source/partiteai_model_provider: `bedrock` (`region`, `api_key_set`,
  and `static_keys` with `access_key_id` and `secret_access_key_set`).
* resource/partiteai_model_profile, resource/partiteai_embedding_profile:
  `probe`, a write-only flag. The server sends one request to the provider
  before each create or update and refuses a profile the provider rejects.
  Defaults to false.
* resource/partiteai_model_provider: `probe`, a write-only flag. The server
  lists the provider's models with the credentials before a create, or an
  update that sends new credentials, and refuses credentials the provider
  rejects. It does not cover the provider's profiles. Defaults to false. Needs
  a server with `probe` on `createModelProvider` and `updateModelProvider`.
* resource/partiteai_task_definition: `overwrite_existing`, a write-only flag.
  When it is true and a task definition with the `name` already exists, create
  overwrites that one instead of failing, so a configuration can be applied to
  an organization that already has it, such as the task definitions every
  organization starts with. Needs a server with `overwriteExisting` on
  `createTaskDefinition`.
* **New Data Source:** `partiteai_judge_metric`, found by `id` or exact `name`.
* **New Data Source:** `partiteai_computed_metric`, found by `key`.
* **New Resource:** `partiteai_mesh_version_label`. Creating one labels the
  mesh's latest version. A change to `label` renames the label of that
  version. Destroying the resource removes the label; the version stays.
* **New Data Source:** `partiteai_mesh_version_label`, found by `mesh_id` and
  `label`.
* **New Resource:** `partiteai_route`. A route splits the traffic of a mesh
  across its versions by weight, and the weights must add up to 100. A segment
  without `mesh_version_id` sends its share to the mesh's latest version.
* **New Data Source:** `partiteai_route`, found by `id`.
* resource/partiteai_mesh: `memory_store_id` attaches a memory store to the
  mesh. Every version of the mesh uses the same store. Removing it detaches
  the store and keeps its records.
* data-source/partiteai_mesh: `memory_store_id`.
* provider: `api_token`, or the `PARTITE_AI_API_TOKEN` environment variable.
  The provider sends it as `Authorization: Bearer <token>`.
* resource/partiteai_api_key: `token`, the `prt_ak_` token for the key. State
  from before this has it filled in from `kid` and `secret` on the next
  refresh.
* resource/partiteai_webhook_destination: `handler`, the code that turns each
  request into the input's message and can refuse it. It takes a `type`, the
  code at `source_path`, a `config` map, and `secrets_wo`, a write-only map
  the handler reads with `secrets.get`. A changed code file is uploaded on
  the next apply, as is a secret name added or removed. To send changed
  values, increment `secrets_version`. Needs a server that changes handler
  secrets by name.
* data-source/partiteai_webhook_destination: `handler`, with its `type`,
  `source_hash`, `config` and `secret_names`.

DEPRECATIONS:

* provider: `api_key` and `api_secret`, and the `PARTITE_AI_API_KEY` and
  `PARTITE_AI_API_SECRET` environment variables. Set `api_token` or
  `PARTITE_AI_API_TOKEN` instead. The old pair still works: the provider makes
  the token `prt_ak_<api_key>_<api_secret>` from it when no token is set. The
  configuration wins over the environment, and within each a token wins over
  the key and secret. Setting
  `api_token` together with `api_key` or `api_secret` in the configuration is
  an error.
* resource/partiteai_api_key, data-source/partiteai_api_key: `secret`. Use
  `token`.
