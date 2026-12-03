package team_test

import (
	"fmt"
	"strconv"
	"strings"
	"testing"

	"github.com/coollabsio/terraform-provider-coolify/internal/acctest"
	"github.com/coollabsio/terraform-provider-coolify/internal/emulator"
	tfresource "github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

// Data source tests of coolify_team and coolify_team_members: TestAcc<Name>DataSource_basic against a
// real Coolify, Test<Name>DataSource_basic against the Coolify emulator. Both read the token's
// team, so no lookup can fail: there is no _notFound case. The checks never print an email
// address (personal data) into the test log.

func TestAccTeamDataSource_basic(t *testing.T) { tfresource.Test(t, testTeamDataSourceBasic(t)) }

func TestAccTeamMembersDataSource_basic(t *testing.T) {
	tfresource.Test(t, testTeamMembersDataSourceBasic(t))
}

func TestTeamDataSource_basic(t *testing.T) {
	emulator.New(t)
	tfresource.UnitTest(t, testTeamDataSourceBasic(t))
}

func TestTeamMembersDataSource_basic(t *testing.T) {
	emulator.New(t)
	tfresource.UnitTest(t, testTeamMembersDataSourceBasic(t))
}

// testTeamDataSourceBasic: the data source has the values of GET /team.
func testTeamDataSourceBasic(t *testing.T) tfresource.TestCase {
	return acctest.DataSourceCase(t, tfresource.TestStep{
		Config: `data "coolify_team" "test" {}`,
		Check: func(s *terraform.State) error {
			team, err := acctest.Client(t).GetTokenTeam(t.Context())
			if err != nil {
				return err
			}
			description, scanImages := "", "" // scan_images_on_new_servers is null before Coolify v4.7
			if team.Description != nil {
				description = *team.Description
			}
			if team.ScanImagesOnNewServers != nil {
				scanImages = strconv.FormatBool(*team.ScanImagesOnNewServers)
			}
			return compareState(s, "data.coolify_team.test", map[string]string{
				"id":                               strconv.FormatInt(team.ID, 10),
				"name":                             team.Name,
				"description":                      description,
				"personal_team":                    strconv.FormatBool(team.PersonalTeam),
				"is_build_server_fallback_enabled": strconv.FormatBool(team.IsBuildServerFallbackEnabled),
				"scan_images_on_new_servers":       scanImages,
			})
		},
	})
}

// testTeamMembersDataSourceBasic: the data source lists the users of GET /team/members (a team has
// at least one: its owner). The root team (id 0) has the root user (id 0), whom Coolify creates
// with the instance (RootUserSeeder). Each user is listed once, with the email in lower case.
func testTeamMembersDataSourceBasic(t *testing.T) tfresource.TestCase {
	return acctest.DataSourceCase(t, tfresource.TestStep{
		Config: `data "coolify_team_members" "test" {}`,
		Check: func(s *terraform.State) error {
			c := acctest.Client(t)
			members, err := c.ListTokenTeamMembers(t.Context())
			if err != nil {
				return err
			}
			if len(members) == 0 {
				return fmt.Errorf("the API lists no team members")
			}
			team, err := c.GetTokenTeam(t.Context())
			if err != nil {
				return err
			}
			ids := map[int64]bool{}
			for _, m := range members {
				if ids[m.ID] {
					return fmt.Errorf("user %d is listed twice", m.ID)
				}
				ids[m.ID] = true
				if m.Email != strings.ToLower(m.Email) {
					return fmt.Errorf("the email of user %d is not in lower case", m.ID)
				}
			}
			if team.ID == 0 && !ids[0] {
				return fmt.Errorf("the root team does not list the root user (id 0)")
			}
			want := map[string]string{"members.#": strconv.Itoa(len(members))}
			for i, m := range members {
				want[fmt.Sprintf("members.%d.id", i)] = strconv.FormatInt(m.ID, 10)
				want[fmt.Sprintf("members.%d.name", i)] = m.Name
				want[fmt.Sprintf("members.%d.email", i)] = m.Email
			}
			return compareState(s, "data.coolify_team_members.test", want)
		},
	})
}

// compareState returns an error for the first attribute of addr whose state value is not the API
// value. It names the attribute, not the values: they can be email addresses.
func compareState(s *terraform.State, addr string, want map[string]string) error {
	rs, ok := s.RootModule().Resources[addr]
	if !ok {
		return fmt.Errorf("%s not in state", addr)
	}
	for name, value := range want {
		if rs.Primary.Attributes[name] != value {
			return fmt.Errorf("%s: state %s differs from the API", addr, name)
		}
	}
	return nil
}
