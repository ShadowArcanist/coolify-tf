package application_test

import (
	"regexp"
	"testing"

	"github.com/coollabsio/terraform-provider-coolify/internal/acctest"
	tfacctest "github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	tfresource "github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

// TestApplication_olderCoolify: on Coolify v4.5 the attributes that need v4.6 or v4.7 fail at plan
// time with the version they need; the forms that v4.5 has plan.
func TestApplication_olderCoolify(t *testing.T) {
	acctest.NewDestinationTestEmulator(t).SetVersion("4.5.3")
	project := tfacctest.RandomWithPrefix("tfacc")
	image := acctest.NginxBlock("")
	needs := func(attr, version string) *regexp.Regexp {
		return acctest.ErrorText("coolify_application." + attr + " needs Coolify v" + version + " or newer; the instance runs v4.5.3")
	}
	tfresource.UnitTest(t, applicationCase(t,
		tfresource.TestStep{
			Config:      acctest.ApplicationConfig(project, "  is_image_scan_enabled = false\n"+image),
			ExpectError: needs("is_image_scan_enabled", "4.7.0"),
		},
		tfresource.TestStep{
			Config:      acctest.ApplicationConfig(project, `  ports_mappings = "127.0.0.1:8080:80"`+"\n"+image),
			ExpectError: needs("ports_mappings", "4.6.0"),
		},
		tfresource.TestStep{
			Config:      acctest.ApplicationConfig(project, "  delete_backups = true\n"+image),
			ExpectError: needs("delete_backups", "4.7.0"),
		},
		tfresource.TestStep{
			Config:   acctest.ApplicationConfig(project, `  ports_mappings = "8080:80"`+"\n  delete_backups = false\n"+image),
			PlanOnly: true, ExpectNonEmptyPlan: true,
		},
	))
}

// TestApplication_olderCoolifyGitea: the Gitea source needs Coolify v4.7.
func TestApplication_olderCoolifyGitea(t *testing.T) {
	acctest.NewDestinationTestEmulator(t).SetVersion("4.6.0")
	tfresource.UnitTest(t, applicationCase(t, tfresource.TestStep{
		Config: acctest.ApplicationConfig(tfacctest.RandomWithPrefix("tfacc"),
			gitAppBlock("gitea_app", `{ uuid = "x" }`, "owner/repo", "nixpacks")),
		ExpectError: acctest.ErrorText("coolify_application.gitea_app needs Coolify v4.7.0 or newer; the instance runs v4.6.0"),
	}))
}
