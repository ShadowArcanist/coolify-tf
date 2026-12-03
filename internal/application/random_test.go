package application_test

import (
	"fmt"
	"testing"

	"github.com/coollabsio/terraform-provider-coolify/internal/acctest"
	"github.com/coollabsio/terraform-provider-coolify/internal/application"
	tfacctest "github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	tfresource "github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

// The random test sends strange and random text (acctest.RandomTexts) as the name, the description
// and free-text fields of one Docker image application: a text that the validators accept must come
// back from Coolify as it was configured, with an empty plan after the apply; a text that they refuse
// must fail at plan time.

func TestAccApplication_random(t *testing.T) { tfresource.Test(t, testApplicationRandom(t)) }

func TestApplication_random(t *testing.T) {
	acctest.NewDestinationTestEmulator(t)
	tfresource.UnitTest(t, testApplicationRandom(t))
}

func testApplicationRandom(t *testing.T) tfresource.TestCase {
	r := acctest.Rand(t)
	res := application.NewApplicationResource()
	// Up to 255 characters: name, description and the varchar(255) columns.
	field := func(name string, kind acctest.TextKind) acctest.RandomField {
		return acctest.RandomField{Name: name, Validators: acctest.StringValidators(t, res, name), Texts: acctest.RandomTexts(t, r, kind, 255)}
	}
	fields := []acctest.RandomField{
		{Name: "name", Validators: acctest.StringValidators(t, res, "name"), Initial: tfacctest.RandomWithPrefix("tfacc"),
			Texts: acctest.Prefixed(acctest.RandomTexts(t, r, acctest.NameText, 255-len("tfacc-")))},
		field("description", acctest.DescriptionText),
		field("preview_url_template", acctest.AnyText),
		field("http_basic_auth_username", acctest.AnyText),
		field("gpu_driver", acctest.AnyText),
	}
	project := tfacctest.RandomWithPrefix("tfacc")
	config := func(v map[string]string) string {
		body := acctest.NginxBlock("")
		for _, f := range fields {
			body += acctest.Attribute(f.Name, v[f.Name])
		}
		return acctest.ApplicationConfig(project, body)
	}
	check := func(v map[string]string) tfresource.TestCheckFunc {
		return func(s *terraform.State) error {
			app, err := acctest.Client(t).GetApplication(t.Context(), s.RootModule().Resources[applicationAddr].Primary.Attributes["uuid"])
			if err != nil {
				return err
			}
			settings, _ := app.Extra["settings"].(map[string]any)
			text := func(v any) *string {
				if v == nil {
					return nil
				}
				s := fmt.Sprint(v)
				return &s
			}
			return acctest.CheckValues(v, map[string]*string{"name": &app.Name, "description": app.Description,
				"preview_url_template": text(app.Extra["preview_url_template"]), "http_basic_auth_username": text(app.Extra["http_basic_auth_username"]),
				"gpu_driver": text(settings["gpu_driver"])})
		}
	}
	return applicationCase(t, acctest.RandomSteps(t, r, applicationAddr, fields, config, check)...)
}
