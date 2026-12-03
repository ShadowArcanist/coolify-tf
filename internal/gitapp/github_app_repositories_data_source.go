package gitapp

import (
	"context"

	"github.com/coollabsio/terraform-provider-coolify/internal/client"
	"github.com/coollabsio/terraform-provider-coolify/internal/common"
	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var _ datasource.DataSourceWithConfigure = &githubAppRepositoriesDataSource{}

// NewGithubAppRepositoriesDataSource returns the coolify_github_app_repositories data source: the
// repositories that the installation of a GitHub app can access (GET /github-apps/{id}/repositories).
func NewGithubAppRepositoriesDataSource() datasource.DataSource {
	return &githubAppRepositoriesDataSource{}
}

type githubAppRepositoriesDataSource struct{ client *client.Client }

type githubAppRepositoriesModel struct {
	GithubAppID  types.Int64             `tfsdk:"github_app_id"`
	Repositories []githubRepositoryModel `tfsdk:"repositories"`
}

type githubRepositoryModel struct {
	ID            types.Int64  `tfsdk:"id"`
	Name          types.String `tfsdk:"name"`
	FullName      types.String `tfsdk:"full_name"`
	Owner         types.String `tfsdk:"owner"`
	Private       types.Bool   `tfsdk:"private"`
	Archived      types.Bool   `tfsdk:"archived"`
	DefaultBranch types.String `tfsdk:"default_branch"`
	HTMLURL       types.String `tfsdk:"html_url"`
}

// githubAppIDAttribute is the GitHub app to ask GitHub with. The public GitHub source (id 0) has
// no installation, so Coolify cannot ask GitHub with it.
func githubAppIDAttribute() schema.Int64Attribute {
	return schema.Int64Attribute{
		MarkdownDescription: "Numeric ID of a GitHub app of the API token's team (`coolify_github_app.id`). " +
			"System-wide apps of other teams and the public GitHub source (id `0`, no installation) do not work.",
		Required:   true,
		Validators: []validator.Int64{int64validator.AtLeast(1)},
	}
}

// githubLookupNote says what every read of these data sources does.
const githubLookupNote = "Coolify asks GitHub with an installation token of the app at every read (every plan), so the app " +
	"must be installed and its app ID, installation ID and private key must be correct; Coolify answers `500` when GitHub refuses."

func (d *githubAppRepositoriesDataSource) Metadata(ctx context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_github_app_repositories"
}

func (d *githubAppRepositoriesDataSource) Schema(ctx context.Context, req datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "The repositories that the installation of a GitHub app can access, e.g. to check a repository before an " +
			"application deploys it. " + githubLookupNote,
		Attributes: map[string]schema.Attribute{
			"github_app_id": githubAppIDAttribute(),
			"repositories": schema.ListNestedAttribute{
				MarkdownDescription: "The repositories, sorted by name (all of them: Coolify reads every page, up to 10,000).",
				Computed:            true,
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"id":             schema.Int64Attribute{MarkdownDescription: "GitHub's ID of the repository.", Computed: true},
						"name":           schema.StringAttribute{MarkdownDescription: "Name of the repository, e.g. `coolify`.", Computed: true},
						"full_name":      schema.StringAttribute{MarkdownDescription: "Owner and name, e.g. `coollabsio/coolify`.", Computed: true},
						"owner":          schema.StringAttribute{MarkdownDescription: "Login of the owner (user or organization).", Computed: true},
						"private":        schema.BoolAttribute{MarkdownDescription: "Whether the repository is private.", Computed: true},
						"archived":       schema.BoolAttribute{MarkdownDescription: "Whether the repository is archived.", Computed: true},
						"default_branch": schema.StringAttribute{MarkdownDescription: "Default branch, e.g. `main`.", Computed: true},
						"html_url":       schema.StringAttribute{MarkdownDescription: "Web URL of the repository.", Computed: true},
					},
				},
			},
		},
	}
}

func (d *githubAppRepositoriesDataSource) Configure(ctx context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = common.ConfigureDataSource(req, resp)
}

func (d *githubAppRepositoriesDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var config githubAppRepositoriesModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	repositories, err := d.client.ListGithubAppRepositories(ctx, config.GithubAppID.ValueInt64())
	if err != nil {
		resp.Diagnostics.AddError("Error listing the repositories of the GitHub app", err.Error())
		return
	}
	config.Repositories = make([]githubRepositoryModel, len(repositories))
	for i, r := range repositories {
		config.Repositories[i] = githubRepositoryModel{
			ID:            types.Int64Value(r.ID),
			Name:          types.StringValue(r.Name),
			FullName:      types.StringValue(r.FullName),
			Owner:         types.StringValue(r.Owner.Login),
			Private:       types.BoolValue(r.Private),
			Archived:      types.BoolValue(r.Archived),
			DefaultBranch: types.StringValue(r.DefaultBranch),
			HTMLURL:       types.StringValue(r.HTMLURL),
		}
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, config)...)
}
