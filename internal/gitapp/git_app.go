package gitapp

import (
	"context"
	"fmt"
	"maps"
	"regexp"
	"strconv"

	"github.com/coollabsio/terraform-provider-coolify/internal/client"
	"github.com/coollabsio/terraform-provider-coolify/internal/common"
	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// What the GitHub and GitLab app resources share.

// urlPattern is an http(s) URL with a host. Coolify also resolves the host and refuses
// addresses that it does not allow (SafeExternalUrl); the provider cannot check that.
var urlPattern = regexp.MustCompile(`^https?://[^\s/?#]+(/\S*)?$`)

// urlRules checks a URL like Coolify's url rule, without whitespace around it.
func urlRules(extra ...validator.String) []validator.String {
	return append([]validator.String{common.Trimmed(), stringvalidator.RegexMatches(urlPattern, "must be an http or https URL")}, extra...)
}

// text is a string of 1 to 255 characters without whitespace around it (Laravel's max:255;
// "" would become null).
func text() []validator.String {
	return []validator.String{common.Characters(1, 255), common.Trimmed()}
}

func idAttribute(kind string) schema.Int64Attribute {
	return schema.Int64Attribute{
		MarkdownDescription: "Numeric ID of the " + kind + ", set by Coolify. The API addresses the app by it; it is the import ID.",
		Computed:            true,
		PlanModifiers:       []planmodifier.Int64{int64planmodifier.UseStateForUnknown()},
	}
}

func uuidAttribute(kind string) schema.StringAttribute {
	return schema.StringAttribute{
		MarkdownDescription: "UUID of the " + kind + ", set by Coolify.",
		Computed:            true,
		PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
	}
}

func customUserAttribute() schema.StringAttribute {
	return schema.StringAttribute{
		MarkdownDescription: "SSH user for git over SSH. Default: `git`.",
		Optional:            true, Computed: true, Validators: text(),
		PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
	}
}

func customPortAttribute() schema.Int64Attribute {
	return schema.Int64Attribute{
		MarkdownDescription: "SSH port for git over SSH, 1 to 65535. Default: `22`.",
		Optional:            true, Computed: true,
		Validators:    []validator.Int64{int64validator.Between(1, 65535)},
		PlanModifiers: []planmodifier.Int64{int64planmodifier.UseStateForUnknown()},
	}
}

func systemWideAttribute(kind string) schema.BoolAttribute {
	return schema.BoolAttribute{
		MarkdownDescription: "Make the " + kind + " available to every team of the instance. Needs an admin or owner of the root team " +
			"(else 403). Self-hosted Coolify only: Coolify Cloud ignores it. Default: `false`.",
		Optional: true, Computed: true,
		PlanModifiers: []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()},
	}
}

// apiURLAttribute is api_url: without a configured value Coolify sets it from html_url, also when
// html_url changes.
func apiURLAttribute(description string, validators ...validator.String) schema.StringAttribute {
	return schema.StringAttribute{
		MarkdownDescription: description,
		Optional:            true, Computed: true, Validators: urlRules(validators...),
		PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown(), apiURLFollowsHTMLURL{}},
	}
}

// apiURLFollowsHTMLURL marks api_url unknown when it is not configured and html_url changes:
// Coolify then sets it from the new html_url.
type apiURLFollowsHTMLURL struct{}

func (apiURLFollowsHTMLURL) Description(context.Context) string {
	return "Without a configured value, api_url follows a change of html_url."
}

func (m apiURLFollowsHTMLURL) MarkdownDescription(ctx context.Context) string {
	return m.Description(ctx)
}

func (apiURLFollowsHTMLURL) PlanModifyString(ctx context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	if !req.ConfigValue.IsNull() || req.State.Raw.IsNull() || req.Plan.Raw.IsNull() {
		return
	}
	var planned, current types.String
	resp.Diagnostics.Append(req.Plan.GetAttribute(ctx, path.Root("html_url"), &planned)...)
	resp.Diagnostics.Append(req.State.GetAttribute(ctx, path.Root("html_url"), &current)...)
	if !planned.Equal(current) {
		resp.PlanValue = types.StringUnknown()
	}
}

// secretAttributes are a secret, its write-only twin <name>_wo and <name>_wo_version.
func secretAttributes(name, description string) map[string]schema.Attribute {
	return map[string]schema.Attribute{
		name: schema.StringAttribute{
			MarkdownDescription: description + " Terraform stores it in the state; use `" + name + "_wo` to keep it out. " +
				"Coolify returns it only to tokens with `read:sensitive`, so the provider never reads it back and a change made " +
				"outside Terraform does not show in the plan. Removing it from the configuration keeps the current value in Coolify.",
			Optional:  true,
			Sensitive: true,
			Validators: []validator.String{
				stringvalidator.LengthAtLeast(1),
				stringvalidator.ConflictsWith(path.MatchRoot(name + "_wo")),
			},
		},
		name + "_wo": schema.StringAttribute{
			MarkdownDescription: "Like `" + name + "`, but write-only: Terraform never stores it. Needs `" + name + "_wo_version`; " +
				"change the version to send a new value.",
			Optional:   true,
			Sensitive:  true,
			WriteOnly:  true,
			Validators: []validator.String{stringvalidator.LengthAtLeast(1), stringvalidator.AlsoRequires(path.MatchRoot(name + "_wo_version"))},
		},
		name + "_wo_version": schema.Int64Attribute{
			MarkdownDescription: "Any number that you change together with `" + name + "_wo`: a new version sends the value.",
			Optional:            true,
			Validators:          []validator.Int64{int64validator.AlsoRequires(path.MatchRoot(name + "_wo"))},
		},
	}
}

// merge returns the attributes of all maps.
func merge(attrs ...map[string]schema.Attribute) map[string]schema.Attribute {
	out := map[string]schema.Attribute{}
	for _, m := range attrs {
		maps.Copy(out, m)
	}
	return out
}

// configureClient returns the API client that the provider's Configure made; nil before.
func configureClient(req resource.ConfigureRequest, resp *resource.ConfigureResponse) *client.Client {
	if req.ProviderData == nil {
		return nil // The provider is not configured yet (e.g. during validation).
	}
	c, ok := req.ProviderData.(*client.Client)
	if !ok {
		resp.Diagnostics.AddError("Unexpected provider data", fmt.Sprintf("Expected *client.Client, got %T. Please report this issue.", req.ProviderData))
	}
	return c
}

// importByID reads the numeric id of the app (the path of update and delete) into the state.
func importByID(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse, kind string) {
	id, err := strconv.ParseInt(req.ID, 10, 64)
	if err != nil {
		resp.Diagnostics.AddError("Invalid import ID", fmt.Sprintf("Expected the numeric id of the %s, got %q.", kind, req.ID))
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), id)...)
}

// publicSource is the error for Coolify's public sources (id 0, is_public): Terraform must not
// manage or delete them. dataSource is the data source that reads them.
func publicSource(kind, dataSource string, id int64) (string, string) {
	return "Public source", fmt.Sprintf("The %s with id %d is Coolify's public source. Terraform cannot manage it; "+
		"use the %s data source to read it.", kind, id, dataSource)
}

// nullUnknown sets every unknown value to null: a state holds no unknown values.
func nullUnknown(values ...any) {
	for _, v := range values {
		switch p := v.(type) {
		case *types.String:
			if p.IsUnknown() {
				*p = types.StringNull()
			}
		case *types.Int64:
			if p.IsUnknown() {
				*p = types.Int64Null()
			}
		case *types.Bool:
			if p.IsUnknown() {
				*p = types.BoolNull()
			}
		}
	}
}

// emptyIsNull maps a missing or empty string of the API to null.
func emptyIsNull(v *string) types.String {
	if v == nil {
		return types.StringNull()
	}
	return common.EmptyIsNull(*v)
}
