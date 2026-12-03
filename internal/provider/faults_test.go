package provider_test

import (
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"regexp"
	"testing"

	"github.com/coollabsio/terraform-provider-coolify/internal/acctest"
	tfresource "github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

// TestProvider_faults: a provider whose endpoint redirects, breaks the connection, answers a page
// of a proxy or has a certificate that the system does not trust gives an error diagnostic, not
// a panic or a success. allow_insecure allows only http: it never turns off the TLS check.
func TestProvider_faults(t *testing.T) {
	handler := func(answer func(w http.ResponseWriter, r *http.Request)) *httptest.Server {
		srv := httptest.NewServer(http.HandlerFunc(answer))
		t.Cleanup(srv.Close)
		return srv
	}
	untrusted := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"uuid":"p1","name":"p1"}`))
	}))
	untrusted.Config.ErrorLog = log.New(io.Discard, "", 0) // the refused handshakes
	untrusted.StartTLS()
	t.Cleanup(untrusted.Close)

	for _, c := range []struct {
		name string
		url  string
		want string // a regular expression; Terraform breaks long lines
	}{
		{"redirect", handler(func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, "https://coolify.example.com"+r.URL.Path, http.StatusMovedPermanently)
		}).URL, `HTTP 301 redirect to\s+"https://coolify\.example\.com/api/v1/projects/p1"`},
		{"closed connection", handler(func(w http.ResponseWriter, r *http.Request) {
			conn, _, err := http.NewResponseController(w).Hijack()
			if err == nil {
				_ = conn.Close()
			}
		}).URL, `GET /projects/p1:[\s\S]*EOF`},
		{"page of a proxy", handler(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/html")
			_, _ = w.Write([]byte("<html><body>Sign in</body></html>"))
		}).URL, `the answer is not JSON`},
		{"untrusted certificate", untrusted.URL, `certificate`},
	} {
		t.Run(c.name, func(t *testing.T) {
			tfresource.UnitTest(t, tfresource.TestCase{
				ProtoV6ProviderFactories: acctest.ProviderFactories,
				Steps: []tfresource.TestStep{{
					Config: fmt.Sprintf(`provider "coolify" {
  endpoint       = "%s/api/v1"
  token          = "9|FaultTestToken"
  allow_insecure = true
}

data "coolify_project" "x" {
  uuid = "p1"
}`, c.url),
					ExpectError: regexp.MustCompile(`Error reading project(.|\n)*` + c.want),
				}},
			})
		})
	}
}
