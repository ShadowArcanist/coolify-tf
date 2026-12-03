package common

import (
	"github.com/coollabsio/terraform-provider-coolify/internal/client"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// ResourceModel is an application, database or service in the lists of coolify_resources and
// coolify_server_resources.
type ResourceModel struct {
	UUID   types.String `tfsdk:"uuid"`
	Name   types.String `tfsdk:"name"`
	Type   types.String `tfsdk:"type"`
	Status types.String `tfsdk:"status"`
}

// ResourcesAttribute is the list of ResourceModel.
func ResourcesAttribute(description string) schema.ListNestedAttribute {
	return schema.ListNestedAttribute{
		MarkdownDescription: description,
		Computed:            true,
		NestedObject: schema.NestedAttributeObject{
			Attributes: map[string]schema.Attribute{
				"uuid": schema.StringAttribute{MarkdownDescription: "UUID of the resource.", Computed: true},
				"name": schema.StringAttribute{MarkdownDescription: "Name of the resource.", Computed: true},
				"type": schema.StringAttribute{
					MarkdownDescription: "`application`, `service`, or `standalone-<type>` for a database (e.g. `standalone-postgresql`).",
					Computed:            true,
				},
				"status": schema.StringAttribute{
					MarkdownDescription: "Status, e.g. `running:healthy` or `exited:unhealthy` (`<state>:<health>`); a service has the state of all its containers, e.g. `exited`.",
					Computed:            true,
				},
			},
		},
	}
}

// ResourceModels converts the API's resources.
func ResourceModels(resources []client.Resource) []ResourceModel {
	out := make([]ResourceModel, len(resources))
	for i, r := range resources {
		out[i] = ResourceModel{
			UUID: types.StringValue(r.UUID), Name: types.StringValue(r.Name),
			Type: types.StringValue(r.Type), Status: types.StringValue(r.Status),
		}
	}
	return out
}
