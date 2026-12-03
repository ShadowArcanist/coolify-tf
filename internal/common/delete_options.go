package common

import (
	"github.com/coollabsio/terraform-provider-coolify/internal/client"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// The delete options of databases and services are attributes that only change what a destroy
// removes: the query options of DELETE /databases/{uuid} and /services/{uuid}. The volumes and the
// backups hold data, so a destroy keeps them by default (Coolify's own default deletes the volumes).

type deleteOption struct {
	name, description string
	value             bool
}

func deleteOptionList(kind string, networks bool) []deleteOption {
	options := []deleteOption{
		{"delete_volumes", "Whether a destroy (also a replace) deletes the Docker volumes of the " + kind + ", with the data in them. Default: `false`: " +
			"the volumes stay on the server, so a destroy by mistake loses no data, and Coolify forgets them (remove them on the server, " +
			"or set this to `true` and apply before the destroy). A server whose docker cleanup deletes unused volumes deletes them too.", false},
		{"delete_backups", "Whether a destroy deletes the backup files of the " + kind + ", on the server and on S3. Default: `false`. " +
			"`true` needs Coolify v4.7; before, a destroy always deletes the volume backups and never the database dumps.", false},
		{"delete_configurations", "Whether a destroy deletes the configuration files of the " + kind + " on the server. Default: `true`.", true},
		{"docker_cleanup", "Whether a destroy runs a docker cleanup on the server when its disk usage is at or above its cleanup threshold. Default: `true`.", true},
	}
	if networks {
		options = append(options, deleteOption{"delete_connected_networks", "Whether a destroy deletes the Docker networks of the " + kind + ". Default: `true`.", true})
	}
	return options
}

// DeleteOptionAttributes are the delete options of kind ("database", "service"); networks adds
// delete_connected_networks (Coolify uses it only for applications and services).
func DeleteOptionAttributes(kind string, networks bool) map[string]schema.Attribute {
	attrs := map[string]schema.Attribute{}
	for _, o := range deleteOptionList(kind, networks) {
		attrs[o.name] = schema.BoolAttribute{
			MarkdownDescription: o.description + " Changing it changes only the state; the value in the state at the destroy counts.",
			Optional:            true,
			Computed:            true,
			Default:             booldefault.StaticBool(o.value),
		}
	}
	return attrs
}

// DeleteOptionsState returns the state values of the delete options in v (the plan or the state):
// a null or unknown value, e.g. in a state of an older provider version or after an import, is
// the default.
func DeleteOptionsState(v Values, networks bool) map[string]attr.Value {
	out := map[string]attr.Value{}
	for _, o := range deleteOptionList("", networks) {
		value := v.Bool(o.name)
		if value.IsNull() || value.IsUnknown() {
			value = types.BoolValue(o.value)
		}
		out[o.name] = value
	}
	return out
}

// DeleteOptionsFrom returns the delete options of the state for the DELETE request; options that
// the resource does not have are false.
func DeleteOptionsFrom(v Values) client.DeleteOptions {
	_, networks := v["delete_connected_networks"]
	s := DeleteOptionsState(v, networks)
	value := func(name string) bool {
		b, _ := s[name].(types.Bool)
		return b.ValueBool()
	}
	return client.DeleteOptions{
		DeleteVolumes: value("delete_volumes"), DeleteBackups: value("delete_backups"), DeleteConfigurations: value("delete_configurations"),
		DockerCleanup: value("docker_cleanup"), DeleteConnectedNetworks: value("delete_connected_networks"),
	}
}

// DeleteBackupsVersion is the version check of delete_backups. Before v4.7 Coolify ignores the
// option: a destroy always deletes the volume backups and never the database dumps. Only true
// promises more than an older Coolify does.
var DeleteBackupsVersion = VersionedAttribute{Name: "delete_backups", Minimum: "4.7.0", Needs: func(v attr.Value) bool {
	b, ok := v.(types.Bool)
	return ok && b.ValueBool()
}}
