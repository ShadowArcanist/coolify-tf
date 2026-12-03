package application_test

import (
	"strings"
	"testing"

	"github.com/coollabsio/terraform-provider-coolify/internal/application"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var domainSeeds = []string{
	"https://app.example.com", "http://app.example.com:3000", "https://a.example.com:8080/path?q=1#frag", "https://www.example.com/a{b}^",
	"https://a.example.com:8080/%zz", "https://a.example.com:8080/a#b#c", "https://a.example.com:8080/\"q\"", "https://10.0.0.1:65535/",
	"https://localhost", "https://App.example.com", "https://a.example.com/$x", "https://a.example.com/(x)", "https://a.example.com/café",
	"https://a.example.com:0", "https://a.example.com:65536", "https://a.example.com/a b", "https://-a.example.com", "ftp://a.example.com",
	"https://" + strings.Repeat("a", 63) + ".com", "https://" + strings.Repeat("a", 64) + ".com", "https://a.example.com,https://b.example.com",
}

// coolifyRefusesOrChanges copies what validateApplicationDomains refuses in any form (a character
// of APPLICATION_DOMAIN_FORBIDDEN_PATTERN, one that FILTER_VALIDATE_URL drops: spaces, controls,
// non-ASCII; a host without a dot; a scheme other than http and https) and what
// normalizeApplicationDomainUrl changes: the scheme and the host go to lower case, the path stays.
func coolifyRefusesOrChanges(domain string) bool {
	rest, ok := strings.CutPrefix(domain, "https://")
	if !ok {
		rest, ok = strings.CutPrefix(domain, "http://")
	}
	host, _, _ := strings.Cut(rest, "/")
	host, _, _ = strings.Cut(host, ":")
	return !ok || !strings.Contains(host, ".") || strings.ToLower(host) != host || strings.ContainsAny(domain, "`$;&|<>()\\") ||
		strings.ContainsFunc(domain, func(r rune) bool { return r <= ' ' || r >= 0x7f })
}

// FuzzDomain: a domain that the provider accepts is one that Coolify takes and stores as it is,
// except for the port, which Coolify moves out of the domain. Its form without the port is accepted
// too and has no port, and the state maps Coolify's answer back to the configured domain.
func FuzzDomain(f *testing.F) {
	for _, d := range domainSeeds {
		f.Add(d)
	}
	f.Fuzz(func(t *testing.T, domain string) {
		if !application.ValidDomains(domain) {
			return
		}
		if coolifyRefusesOrChanges(domain) {
			t.Fatalf("the provider accepts %q, which Coolify refuses or changes", domain)
		}
		portless, port := application.SplitPort(domain)
		if port == "" && portless != domain {
			t.Fatalf("SplitPort(%q) = %q without a port", domain, portless)
		}
		if port != "" && strings.Replace(domain, ":"+port, "", 1) != portless {
			t.Fatalf("SplitPort(%q) = %q, %q", domain, portless, port)
		}
		if again, p := application.SplitPort(portless); again != portless || p != "" || !application.ValidDomains(portless) {
			t.Fatalf("the domain %q without its port, %q, is not valid or has a port", domain, portless)
		}
		var diags diag.Diagnostics
		prior, _ := types.ListValueFrom(t.Context(), types.StringType, []string{domain})
		state := application.DomainsState(t.Context(), &portless, prior, &diags)
		var got []string
		diags.Append(state.ElementsAs(t.Context(), &got, false)...)
		if diags.HasError() || len(got) != 1 || got[0] != domain {
			t.Fatalf("Coolify's %q maps to the state %v, want %q (%v)", portless, got, domain, diags)
		}
	})
}
