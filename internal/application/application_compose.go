package application

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/coollabsio/terraform-provider-coolify/internal/client"
	"github.com/coollabsio/terraform-provider-coolify/internal/common"
	"github.com/hashicorp/terraform-plugin-framework-validators/listvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/mapvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/mapplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// Docker Compose applications (build pack dockercompose). Coolify routes the services of the
// compose file by docker_compose_domains, a JSON object {"<service>": {"domain": "a,b", "redirect":
// "www"}} that GET returns as a string. Create stores it as sent; after the create a queued job
// (LoadComposeFile) reads the compose file from the repository into docker_compose_raw and drops the
// domains of services that the file does not have. An update of docker_compose_domains needs that
// file: until the job has run, Coolify answers 422 (ApplicationsController::update_by_uuid). A port
// goes to domain_port_overrides, as for domains.

var composeDomainAttrTypes = map[string]attr.Type{"domains": types.ListType{ElemType: types.StringType}, "redirect": types.StringType}

var composeDomainType = types.ObjectType{AttrTypes: composeDomainAttrTypes}

// composeLoadTimeout is how long an update waits for Coolify to load the compose file, and
// composeLoadInterval the time between two tries.
const (
	composeLoadTimeout  = time.Minute
	composeLoadInterval = 2 * time.Second
)

func composeDomainsAttribute() schema.MapNestedAttribute {
	return schema.MapNestedAttribute{
		MarkdownDescription: "Domains of the services of a Docker Compose application (`build_pack = \"dockercompose\"`), by the service name " +
			"in the compose file. Coolify reads the compose file from the repository in the background after the create; until then an update " +
			"of this attribute waits (up to a minute). Coolify drops the domains of a service that the compose file does not have, and adds a " +
			"generated domain for a service whose compose file uses `SERVICE_FQDN_*` or `SERVICE_URL_*`: list such services too, or the plan " +
			"shows the difference. Removing the attribute keeps the domains; `domains = []` removes the domains of a service.",
		Optional: true,
		Computed: true,
		NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
			"domains": schema.ListAttribute{
				MarkdownDescription: "URLs of the service, e.g. `https://app.example.com`, in lower case. A port (`https://app.example.com:3000`) " +
					"routes the URL to that container port.",
				ElementType: types.StringType,
				Required:    true,
				Validators:  []validator.List{domainsValidator{}, listvalidator.UniqueValues()},
			},
			"redirect": schema.StringAttribute{
				MarkdownDescription: "Redirect between `www.` and the domain without it: `both` (no redirect), `www` or `non-www`. Default: none.",
				Optional:            true,
				Validators:          []validator.String{stringvalidator.OneOf("both", "www", "non-www")},
			},
		}},
		Validators:    []validator.Map{mapvalidator.SizeAtLeast(1), mapvalidator.KeysAre(stringvalidator.LengthAtLeast(1))},
		PlanModifiers: []planmodifier.Map{mapplanmodifier.UseStateForUnknown(), composeDomainsOnlyForCompose{}},
	}
}

// composeDomain is one service of docker_compose_domains.
type composeDomain struct {
	Domains  []string
	Redirect types.String
}

// composeDomainsFrom reads a known map; nil for a null or unknown one.
func composeDomainsFrom(m types.Map) map[string]composeDomain {
	if m.IsNull() || m.IsUnknown() {
		return nil
	}
	out := map[string]composeDomain{}
	for name, v := range m.Elements() {
		obj, ok := v.(types.Object)
		if !ok || obj.IsNull() || obj.IsUnknown() {
			continue
		}
		a := common.Values(obj.Attributes())
		var d composeDomain
		if l, ok := a["domains"].(types.List); ok {
			for _, e := range l.Elements() {
				if s, ok := e.(types.String); ok && !s.IsUnknown() && !s.IsNull() {
					d.Domains = append(d.Domains, s.ValueString())
				}
			}
		}
		d.Redirect = a.Str("redirect")
		out[name] = d
	}
	return out
}

// composeDomainsRequest is docker_compose_domains as the API takes it. On update the redirect is
// always sent: without it Coolify keeps the old one.
func composeDomainsRequest(m types.Map, creating bool) []map[string]any {
	domains := composeDomainsFrom(m)
	out := []map[string]any{}
	for _, name := range sortedNames(domains) {
		d := domains[name]
		item := map[string]any{"name": name, "domain": strings.Join(d.Domains, ",")}
		if !d.Redirect.IsNull() || !creating {
			item["redirect"] = d.Redirect.ValueStringPointer()
		}
		out = append(out, item)
	}
	return out
}

// composeDomainsCleared is docker_compose_domains with no domain for each service of m: Coolify
// then forgets the ports of the compose domains.
func composeDomainsCleared(m types.Map) []map[string]any {
	out := []map[string]any{}
	for _, name := range sortedNames(composeDomainsFrom(m)) {
		out = append(out, map[string]any{"name": name, "domain": ""})
	}
	return out
}

func sortedNames(m map[string]composeDomain) []string {
	names := make([]string, 0, len(m))
	for name := range m {
		names = append(names, name)
	}
	slices.Sort(names)
	return names
}

// composeDomainsState maps the docker_compose_domains of the answer (a JSON string) to the state.
// A domain keeps the form of prior when Coolify returned it without the port.
func composeDomainsState(ctx context.Context, raw any, prior types.Map, diags *diag.Diagnostics) types.Map {
	s, _ := raw.(string)
	var stored map[string]any
	if s == "" || json.Unmarshal([]byte(s), &stored) != nil || len(stored) == 0 { // "[]" is no domains too
		return types.MapNull(composeDomainType)
	}
	configured := composeDomainsFrom(prior)
	out := map[string]attr.Value{}
	for name, v := range stored {
		var domain, redirect any = v, nil
		if entry, ok := v.(map[string]any); ok {
			domain, redirect = entry["domain"], entry["redirect"]
		}
		joined, _ := domain.(string)
		prev, _ := types.ListValueFrom(ctx, types.StringType, configured[name].Domains)
		list := domainsState(ctx, &joined, prev, diags)
		if list.IsNull() {
			list = types.ListValueMust(types.StringType, []attr.Value{})
		}
		r, _ := redirect.(string)
		obj, d := types.ObjectValue(composeDomainAttrTypes, map[string]attr.Value{"domains": list, "redirect": common.EmptyIsNull(r)})
		diags.Append(d...)
		out[name] = obj
	}
	m, d := types.MapValue(composeDomainType, out)
	diags.Append(d...)
	return m
}

// composePortRemoved reports whether a compose domain of the state had a port and has none in the
// plan: Coolify would keep the port, so the domains must be cleared first.
func composePortRemoved(plan, state types.Map) bool {
	var planned []string
	for _, d := range composeDomainsFrom(plan) {
		planned = append(planned, d.Domains...)
	}
	for _, d := range composeDomainsFrom(state) {
		for _, domain := range d.Domains {
			if portless, port := splitPort(domain); port != "" && slices.Contains(planned, portless) {
				return true
			}
		}
	}
	return false
}

// missingComposeServices adds an error for each planned service that Coolify did not keep: the
// compose file has no service of that name.
func missingComposeServices(plan, got types.Map, diags *diag.Diagnostics) {
	have := composeDomainsFrom(got)
	for _, name := range sortedNames(composeDomainsFrom(plan)) {
		if _, ok := have[name]; !ok {
			diags.AddError("Service not in the compose file",
				fmt.Sprintf("Coolify dropped the domains of the service %q of docker_compose_domains: the compose file has no service of that name.", name))
		}
	}
}

// composeNotLoaded reports whether err is Coolify's answer that the compose file is not loaded yet.
func composeNotLoaded(err error) bool {
	var apiErr *client.APIError
	if !errors.As(err, &apiErr) || apiErr.StatusCode != http.StatusUnprocessableEntity {
		return false
	}
	return slices.ContainsFunc(apiErr.Errors["docker_compose_domains"], func(m string) bool { return strings.Contains(m, "without docker_compose_raw") })
}

// updateApplication sends the update; while Coolify has not loaded the compose file (an update of
// docker_compose_domains right after the create), it sends it again for up to composeLoadTimeout.
func (r *applicationResource) updateApplication(ctx context.Context, uuid string, req client.UpdateApplicationRequest) error {
	deadline := time.Now().Add(composeLoadTimeout)
	for {
		err := r.client.UpdateApplication(ctx, uuid, req)
		if !composeNotLoaded(err) {
			return err
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("%w\nCoolify reads the compose file from the repository in the background after the create; it did not finish "+
				"in %s. Check that the repository has the file at base_directory + docker_compose_location", err, composeLoadTimeout)
		}
		select {
		case <-ctx.Done():
			return err
		case <-time.After(composeLoadInterval):
		}
	}
}

// buildPackOf returns the build pack of the source block in v (a config or a plan): dockerimage or
// dockerfile for those blocks; false when it is not known yet.
func buildPackOf(v common.Values) (string, bool) {
	for name, pack := range map[string]string{"docker_image": "dockerimage", "dockerfile": "dockerfile"} {
		if o, ok := v[name].(types.Object); ok && !o.IsNull() {
			return pack, true
		}
	}
	for _, name := range []string{"git_public", "deploy_key", "github_app", "gitea_app"} {
		o, ok := v[name].(types.Object)
		if !ok || o.IsNull() {
			continue
		}
		if o.IsUnknown() {
			return "", false
		}
		pack := common.Values(o.Attributes()).Str("build_pack")
		return pack.ValueString(), !pack.IsUnknown() && !pack.IsNull()
	}
	return "", false
}

// composeDomainsOnlyForCompose plans no docker_compose_domains for another build pack when it is
// not configured: Coolify clears them when the build pack changes from dockercompose.
type composeDomainsOnlyForCompose struct{}

func (composeDomainsOnlyForCompose) Description(context.Context) string {
	return "Only a Docker Compose application has compose domains."
}

func (m composeDomainsOnlyForCompose) MarkdownDescription(ctx context.Context) string {
	return m.Description(ctx)
}

func (composeDomainsOnlyForCompose) PlanModifyMap(ctx context.Context, req planmodifier.MapRequest, resp *planmodifier.MapResponse) {
	if !req.ConfigValue.IsNull() {
		return
	}
	plan := common.ValuesFrom(ctx, req.Plan.Get, &resp.Diagnostics)
	if pack, known := buildPackOf(plan); known && pack != "dockercompose" {
		resp.PlanValue = types.MapNull(composeDomainType)
	}
}

// validateComposeConfig refuses what Coolify refuses for Docker Compose applications: domains
// (it routes only docker_compose_domains), docker_compose_domains of another build pack, and one URL
// for two services without force_domain_override.
func validateComposeConfig(c common.Values, diags *diag.Diagnostics) {
	pack, known := buildPackOf(c)
	composeDomains, _ := c["docker_compose_domains"].(types.Map)
	if domains, _ := c["domains"].(types.List); known && pack == "dockercompose" && !domains.IsNull() {
		diags.AddAttributeError(path.Root("domains"), "Domains of a Docker Compose application",
			"Coolify refuses domains for the build pack dockercompose: set docker_compose_domains for the services instead.")
	}
	if known && pack != "dockercompose" && !composeDomains.IsNull() {
		diags.AddAttributeError(path.Root("docker_compose_domains"), "Compose domains need the build pack dockercompose",
			"Only an application with build_pack = \"dockercompose\" has docker_compose_domains: use domains.")
	}
	// ApplicationsController.php#L1710-L1720 (create) and #L3842-L3849 (update) at v4.7.10.
	if raw := c.Bool("is_raw_compose_deployment_enabled"); known && pack != "dockercompose" && raw.ValueBool() {
		diags.AddAttributeError(path.Root("is_raw_compose_deployment_enabled"), "Raw compose deployment needs the build pack dockercompose",
			"Coolify enables a raw compose deployment only for an application with build_pack = \"dockercompose\".")
	}
	if c.Bool("force_domain_override").ValueBool() {
		return
	}
	domains := composeDomainsFrom(composeDomains)
	seen := map[string]string{}
	for _, name := range sortedNames(domains) {
		for _, d := range domains[name].Domains {
			if other, ok := seen[d]; ok {
				diags.AddAttributeError(path.Root("docker_compose_domains").AtMapKey(name), "Duplicate compose domain",
					fmt.Sprintf("%s is a domain of the services %q and %q: Coolify refuses that unless force_domain_override = true.", d, other, name))
			}
			seen[d] = name
		}
	}
}
