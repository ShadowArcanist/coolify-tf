package application

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// Domains. Coolify stores a domain in lower case and moves a port into domain_port_overrides
// (DomainPortOverrides::normalize in the saving hook of Application), which GET never returns. So
// the state keeps the configured domain when Coolify returns the same domain without the port.
// Coolify keeps the port of a domain that is sent again without one, and gives the www. or
// non-www. counterpart of a domain the same port: to remove a port, the provider first clears the
// domains.

// applicationDomainPattern is a domain in the form Coolify stores it, with an optional port:
// validateApplicationDomains wants a fully qualified host name (with a dot), FILTER_VALIDATE_URL
// takes only some ASCII characters (labels of up to 63, a host of up to 253), and
// APPLICATION_DOMAIN_FORBIDDEN_PATTERN refuses ` $ ; & | < > ( ) \ in the path.
// https://github.com/coollabsio/coolify/blob/v4.7.10/app/Support/ValidationPatterns.php#L124 and #L646-L696
var applicationDomainPattern = regexp.MustCompile(`^(https?://)(` + domainLabel + `(?:\.` + domainLabel + `)+)(:[0-9]{1,5})?(/[A-Za-z0-9\-_.+!*'{}^~\[\]#%"/?:@=]*)?$`)

const domainLabel = `[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?`

// splitPort returns the domain without its port, and the port ("" without one), as
// DomainPortOverrides::withoutPort does: the path, query and fragment stay as they are.
func splitPort(domain string) (string, string) {
	m := applicationDomainPattern.FindStringSubmatch(domain)
	if m == nil || m[3] == "" {
		return domain, ""
	}
	return m[1] + m[2] + m[4], m[3][1:]
}

// domainsValidator checks each domain and that no two are the same without their port.
type domainsValidator struct{}

func (domainsValidator) Description(context.Context) string {
	return "lower-case http or https URLs, with an optional port, each once without the port"
}

func (v domainsValidator) MarkdownDescription(ctx context.Context) string { return v.Description(ctx) }

func (domainsValidator) ValidateList(ctx context.Context, req validator.ListRequest, resp *validator.ListResponse) {
	seen := map[string]bool{}
	for i, element := range req.ConfigValue.Elements() {
		s, ok := element.(types.String)
		if !ok || s.IsNull() || s.IsUnknown() {
			continue
		}
		domain := s.ValueString()
		portless, port := splitPort(domain)
		n, err := strconv.Atoi(port)
		if m := applicationDomainPattern.FindStringSubmatch(domain); m == nil || len(m[2]) > 253 || (port != "" && (err != nil || n < 1 || n > 65535)) {
			resp.Diagnostics.AddAttributeError(req.Path.AtListIndex(i), "Invalid domain",
				fmt.Sprintf("%q must be a lower-case http or https URL with an optional port (1 to 65535), a host name with a dot, and a path "+
					"without spaces, non-ASCII characters or ` $ ; & | < > ( ) \\, because Coolify stores it in that form or refuses it.", domain))
			continue
		}
		if seen[portless] {
			resp.Diagnostics.AddAttributeError(req.Path.AtListIndex(i), "Duplicate domain",
				fmt.Sprintf("%s is in the list twice (Coolify keeps one domain per URL, whatever the port).", portless))
		}
		seen[portless] = true
	}
}

// domainsState maps Coolify's domains to the state: a domain keeps the form of prior when Coolify
// returned it without the port.
func domainsState(ctx context.Context, fqdn *string, prior types.List, diags *diag.Diagnostics) types.List {
	if fqdn == nil || *fqdn == "" {
		return types.ListNull(types.StringType)
	}
	configured := map[string]string{}
	for _, d := range listStrings(ctx, prior, diags) {
		portless, _ := splitPort(d)
		configured[portless] = d
	}
	domains := strings.Split(*fqdn, ",")
	for i, d := range domains {
		if c, ok := configured[d]; ok {
			domains[i] = c
		}
	}
	l, d := types.ListValueFrom(ctx, types.StringType, domains)
	diags.Append(d...)
	return l
}

// portRemoved reports whether a domain of the state had a port and has none in the plan: Coolify
// would keep the port, so the domains must be cleared first.
func portRemoved(ctx context.Context, plan, state types.List, diags *diag.Diagnostics) bool {
	planned := listStrings(ctx, plan, diags)
	for _, d := range listStrings(ctx, state, diags) {
		if portless, port := splitPort(d); port != "" && slices.Contains(planned, portless) {
			return true
		}
	}
	return false
}

// listStrings returns the strings of a known list; nil for a null or unknown one.
func listStrings(ctx context.Context, l types.List, diags *diag.Diagnostics) []string {
	if l.IsNull() || l.IsUnknown() {
		return nil
	}
	var out []string
	diags.Append(l.ElementsAs(ctx, &out, false)...)
	return out
}

// noDomainsWithoutAutogenerate plans no domains when autogenerate_domain is false and domains is
// not configured: the application then has no domain, and an update clears the domains.
type noDomainsWithoutAutogenerate struct{}

func (noDomainsWithoutAutogenerate) Description(context.Context) string {
	return "With autogenerate_domain = false and no domains, the application has no domain."
}

func (m noDomainsWithoutAutogenerate) MarkdownDescription(ctx context.Context) string {
	return m.Description(ctx)
}

func (noDomainsWithoutAutogenerate) PlanModifyList(ctx context.Context, req planmodifier.ListRequest, resp *planmodifier.ListResponse) {
	if !req.ConfigValue.IsNull() {
		return
	}
	var autogenerate types.Bool
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("autogenerate_domain"), &autogenerate)...)
	if !autogenerate.IsNull() && !autogenerate.IsUnknown() && !autogenerate.ValueBool() {
		resp.PlanValue = types.ListNull(types.StringType)
	}
}

// noindexRequest returns noindex_domains to send: on create when set, on update when changed
// ([] clears them).
func noindexRequest(ctx context.Context, plan, state attr.Value, creating bool, diags *diag.Diagnostics) (any, bool) {
	p, _ := plan.(types.Set)
	if p.IsUnknown() || (creating && p.IsNull()) || (!creating && p.Equal(state)) {
		return nil, false
	}
	out := []string{}
	if !p.IsNull() {
		diags.Append(p.ElementsAs(ctx, &out, false)...)
	}
	return out, true
}

// noindexState maps the noindex_domains of the answer to the state; [] is null.
func noindexState(ctx context.Context, v any, diags *diag.Diagnostics) types.Set {
	items, _ := v.([]any)
	if len(items) == 0 {
		return types.SetNull(types.StringType)
	}
	var out []string
	for _, item := range items {
		out = append(out, fmt.Sprint(item))
	}
	s, d := types.SetValueFrom(ctx, types.StringType, out)
	diags.Append(d...)
	return s
}
