package scheduledtask_test

import (
	"testing"
	"unicode/utf8"

	"github.com/coollabsio/coolify-terraform/internal/acctest"
	tfacctest "github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	tfresource "github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

// The random test sends strange and random names, commands and containers of a disabled task
// (acctest.RandomTexts): a text that the validators accept must come back as it was configured, with
// an empty plan after the apply; a text that they refuse must fail at plan time.

func TestAccApplicationScheduledTask_random(t *testing.T) {
	tfresource.Test(t, testScheduledTaskRandom(t, applicationTaskType))
}

func TestApplicationScheduledTask_random(t *testing.T) {
	emulatorTest(t, applicationTaskType, testScheduledTaskRandom)
}

// varchar255 keeps the texts that fit the varchar(255) columns command and container of
// scheduled_tasks: Coolify answers 500 to a longer one, which the validators do not refuse yet.
func varchar255(texts []string) []string {
	var out []string
	for _, text := range texts {
		if utf8.RuneCountInString(text) <= 255 {
			out = append(out, text)
		}
	}
	return out
}

func testScheduledTaskRandom(t *testing.T, k taskType) tfresource.TestCase {
	r := acctest.Rand(t)
	res := k.newRes()
	fields := []acctest.RandomField{
		{Name: "name", Validators: acctest.StringValidators(t, res, "name"), Initial: tfacctest.RandomWithPrefix("tfacc"),
			Texts: acctest.RandomTexts(t, r, acctest.AnyText, 255)},
		{Name: "command", Validators: acctest.StringValidators(t, res, "command"), Initial: "echo hello",
			Texts: varchar255(acctest.RandomTexts(t, r, acctest.AnyText, 255))},
		{Name: "container", Validators: acctest.StringValidators(t, res, "container"),
			Texts: varchar255(acctest.RandomTexts(t, r, acctest.AnyText, 255))},
	}
	prefix := tfacctest.RandomWithPrefix("tfacc")
	config := func(v map[string]string) string {
		return k.config(prefix, acctest.Attribute("name", v["name"])+acctest.Attribute("command", v["command"])+
			acctest.Attribute("container", v["container"])+"  frequency = \"daily\"\n  enabled = false\n")
	}
	check := func(map[string]string) tfresource.TestCheckFunc {
		return func(s *terraform.State) error { return testCheckScheduledTaskMatchesAPI(t, k)(s) }
	}
	return tfresource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProviderFactories,
		CheckDestroy:             k.checkDestroyed(t),
		Steps:                    acctest.RandomSteps(t, r, k.addr(), fields, config, check),
	}
}
