package setting

import (
	"github.com/coollabsio/terraform-provider-coolify/internal/client"
	"github.com/coollabsio/terraform-provider-coolify/internal/common"
	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
)

// text is a hidden string of up to 255 characters (Laravel's max counts characters).
func text(name, description string) common.SettingsField {
	return common.SettingsField{Name: name, Kind: common.SettingsString, Description: description + ", up to 255 characters.",
		Hidden: true, String: []validator.String{common.Characters(1, 255)}}
}

// v47 marks a field that Coolify v4.7 added: older versions ignore it without an error
// (InstanceEmailSettingsController at v4.6.0 saves only the fields it validates).
func v47(f common.SettingsField) common.SettingsField {
	f.Minimum = "4.7.0"
	return f
}

// address is a hidden email address.
func address(name, description string) common.SettingsField {
	return common.SettingsField{Name: name, Kind: common.SettingsString, Description: description + ".",
		Hidden: true, String: []validator.String{common.EmailAddress()}}
}

// secret is a hidden string of up to 255 characters with a write-only pair.
func secret(name, description string) common.SettingsField {
	return common.SettingsField{Name: name, Kind: common.SettingsSecret, Description: description + ", up to 255 characters.",
		Hidden: true, String: []validator.String{common.Characters(1, 255)}}
}

// NewEmailResource returns the coolify_setting_email resource: the email settings of the instance
// (GET and PATCH /settings/email, InstanceEmailSettingsController).
var NewEmailResource = common.NewSettingsResource(common.SettingsSpec{
	TypeName: "setting_email",
	ID:       "instance",
	MoveFrom: "coolify_instance_email_settings",
	Title:    "instance email settings",
	Description: "The email settings of the Coolify instance: Coolify sends its own emails (password resets, invitations) " +
		"with them, and teams with `use_instance_email_settings` their notifications. Only a token of the root team (id 0) " +
		"of an instance admin can read them (403 otherwise), and changing them needs the `write:sensitive` (or `root`) " +
		"permission. Changing them does not send a test email.",
	Fields: []common.SettingsField{
		{Name: "smtp_enabled", Kind: common.SettingsBool, Description: "Whether Coolify sends emails with the SMTP server of this resource."},
		address("smtp_from_address", "Sender address of the emails sent by SMTP"),
		text("smtp_from_name", "Sender name of the emails sent by SMTP"),
		v47(address("notification_from_address", "Sender address of the notification emails")),
		v47(text("notification_from_name", "Sender name of the notification emails")),
		text("smtp_host", "Host name or IP address of the SMTP server"),
		{Name: "smtp_port", Kind: common.SettingsInt64, Description: "Port of the SMTP server, 1 to 65535.",
			Int64: []validator.Int64{int64validator.Between(1, 65535)}},
		{Name: "smtp_encryption", Kind: common.SettingsString, Description: "Encryption of the SMTP connection: `starttls`, `tls` or `none`.",
			String: []validator.String{stringvalidator.OneOf("starttls", "tls", "none")}},
		text("smtp_username", "User name for the SMTP server"),
		secret("smtp_password", "Password for the SMTP server"),
		{Name: "smtp_timeout", Kind: common.SettingsInt64, Description: "Timeout of the SMTP connection in seconds, 0 or more.",
			Int64: []validator.Int64{int64validator.AtLeast(0)}},
		{Name: "smtp_ehlo_domain", Kind: common.SettingsString, Description: "Host name that Coolify sends with SMTP `EHLO`, " +
			"up to 253 characters. Coolify uses the system's when it is not set.", String: []validator.String{common.Hostname()}},
		{Name: "resend_enabled", Kind: common.SettingsBool, Description: "Whether Coolify sends emails with Resend."},
		secret("resend_api_key", "API key of Resend"),
		v47(address("resend_from_address", "Sender address of the emails sent by Resend")),
		v47(text("resend_from_name", "Sender name of the emails sent by Resend")),
	},
	Get:    (*client.Client).GetInstanceEmailSettings,
	Update: (*client.Client).UpdateInstanceEmailSettings,
})
