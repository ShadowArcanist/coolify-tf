package team

import (
	"github.com/coollabsio/terraform-provider-coolify/internal/client"
	"github.com/coollabsio/terraform-provider-coolify/internal/common"
)

// NewTeamResource returns the coolify_team resource: the settings of the token's team
// (GET and PATCH /team). Coolify has no API to rename a team.
var NewTeamResource = common.NewSettingsResource(common.SettingsSpec{
	TypeName: "team",
	ID:       "team",
	MoveFrom: "coolify_team_settings",
	Title:    "team",
	Description: "The settings of the team of the API token. The API cannot change the name or the description of a team " +
		"(change them in the Coolify UI); the API token needs a team admin or owner to change the settings.",
	Fields: []common.SettingsField{
		{Name: "team_id", APIName: "id", Kind: common.SettingsInt64, ReadOnly: true, Description: "ID of the team."},
		{Name: "name", Kind: common.SettingsString, ReadOnly: true, Description: "Name of the team."},
		{Name: "description", Kind: common.SettingsString, ReadOnly: true, Description: "Description of the team, null when it has none."},
		{Name: "personal_team", Kind: common.SettingsBool, ReadOnly: true, Description: "Whether it is the personal team of a user."},
		{Name: "is_build_server_fallback_enabled", Kind: common.SettingsBool, Description: "Whether deployments can fall back to " +
			"the deployment server when no usable dedicated build server is available. Coolify's default: `true`."},
		{Name: "scan_images_on_new_servers", Kind: common.SettingsBool, Description: "Whether the forms that add a server in the " +
			"Coolify UI start with image scanning on. Servers that the API adds (`coolify_server`) keep scanning off; " +
			"`coolify_server_image_scanning` turns it on. Coolify's default: `false`.", Minimum: "4.7.0"},
	},
	Get:    (*client.Client).GetTeam,
	Update: (*client.Client).UpdateTeam,
})
