package gitapp

import (
	"context"
	"regexp"
	"strings"

	"github.com/coollabsio/terraform-provider-coolify/internal/client"
	"github.com/coollabsio/terraform-provider-coolify/internal/common"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var _ datasource.DataSourceWithConfigure = &githubAppBranchesDataSource{}

// NewGithubAppBranchesDataSource returns the coolify_github_app_branches data source: the branches
// of a repository, read with a GitHub app (GET /github-apps/{id}/repositories/{owner}/{repo}/branches).
func NewGithubAppBranchesDataSource() datasource.DataSource {
	return &githubAppBranchesDataSource{}
}

type githubAppBranchesDataSource struct{ client *client.Client }

type githubAppBranchesModel struct {
	GithubAppID types.Int64         `tfsdk:"github_app_id"`
	Repository  types.String        `tfsdk:"repository"`
	Branches    []githubBranchModel `tfsdk:"branches"`
}

type githubBranchModel struct {
	Name      types.String `tfsdk:"name"`
	CommitSHA types.String `tfsdk:"commit_sha"`
	Protected types.Bool   `tfsdk:"protected"`
}

// githubRepositoryPattern is owner/repo. load_branches refuses an owner or repo that is not
// [A-Za-z0-9_.-]+ or that is "." or ".." (GithubController.php at v4.7.10): a part must have a
// character that is not a dot, or be three or more dots.
var githubRepositoryPattern = regexp.MustCompile(`^(?:[A-Za-z0-9_.-]*[A-Za-z0-9_-][A-Za-z0-9_.-]*|\.{3,})/(?:[A-Za-z0-9_.-]*[A-Za-z0-9_-][A-Za-z0-9_.-]*|\.{3,})$`)

// githubPathDotPattern refuses a part that starts with a dot: the nginx in the Coolify container
// answers 403 to every path with such a segment (e.g. /repositories/acme/.github/branches), so the
// request never reaches Coolify.
var githubPathDotPattern = regexp.MustCompile(`^[^./][^/]*/[^.]`)

func (d *githubAppBranchesDataSource) Metadata(ctx context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_github_app_branches"
}

func (d *githubAppBranchesDataSource) Schema(ctx context.Context, req datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "The branches of a repository, read with a GitHub app, e.g. to check a branch before an application deploys it. " +
			"Coolify reads only GitHub's first page: **at most 30 branches**. " + githubLookupNote,
		Attributes: map[string]schema.Attribute{
			"github_app_id": githubAppIDAttribute(),
			"repository": schema.StringAttribute{
				MarkdownDescription: "Owner and name of the repository, e.g. `coollabsio/coolify` (`full_name` in `coolify_github_app_repositories`). " +
					"Letters, digits, `_`, `.` and `-` only; a part must not start with a dot (Coolify's web server refuses such paths, e.g. `acme/.github`).",
				Required: true,
				Validators: []validator.String{
					stringvalidator.RegexMatches(githubRepositoryPattern,
						"must be <owner>/<name> of letters, digits, _, . and -, and neither part may be . or .."),
					stringvalidator.RegexMatches(githubPathDotPattern,
						"must not have a part that starts with a dot: the web server in the Coolify container refuses such paths (HTTP 403)"),
				},
			},
			"branches": schema.ListNestedAttribute{
				MarkdownDescription: "The branches, in GitHub's order.",
				Computed:            true,
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"name":       schema.StringAttribute{MarkdownDescription: "Name of the branch.", Computed: true},
						"commit_sha": schema.StringAttribute{MarkdownDescription: "SHA of the last commit of the branch.", Computed: true},
						"protected":  schema.BoolAttribute{MarkdownDescription: "Whether the branch is protected.", Computed: true},
					},
				},
			},
		},
	}
}

func (d *githubAppBranchesDataSource) Configure(ctx context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = common.ConfigureDataSource(req, resp)
}

func (d *githubAppBranchesDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var config githubAppBranchesModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	owner, repo, _ := strings.Cut(config.Repository.ValueString(), "/")
	branches, err := d.client.ListGithubAppBranches(ctx, config.GithubAppID.ValueInt64(), owner, repo)
	if err != nil {
		resp.Diagnostics.AddError("Error listing the branches of the repository", err.Error())
		return
	}
	config.Branches = make([]githubBranchModel, len(branches))
	for i, b := range branches {
		config.Branches[i] = githubBranchModel{
			Name: types.StringValue(b.Name), CommitSHA: types.StringValue(b.Commit.SHA), Protected: types.BoolValue(b.Protected),
		}
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, config)...)
}
