package service

import (
	"context"
	"fmt"
	"regexp"
	"sort"
	"strings"

	"github.com/coollabsio/terraform-provider-coolify/internal/client"
	"github.com/coollabsio/terraform-provider-coolify/internal/common"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// The containers of a service (coolify_service_application, coolify_service_database) are
// settings: Coolify makes them from the Compose file, so the resources only change them. Create
// and Update send the configured values that differ from the state (PATCH), Delete only removes
// the resource from the state, and an attribute that is not configured keeps Coolify's value.

// imagePattern refuses what the image getter of BaseModel changes (sanitize_string: strip_tags,
// htmlspecialchars, control characters removed).
var imagePattern = regexp.MustCompile(`^[^<>&"'\x00-\x1f\x7f]+$`)

// containerAttributes are the attributes that both container kinds have.
func containerAttributes(title string) map[string]schema.Attribute {
	return map[string]schema.Attribute{
		"service_uuid": schema.StringAttribute{
			MarkdownDescription: "UUID of the service. Changing it manages the container of the other service.",
			Required:            true,
			Validators:          []validator.String{stringvalidator.LengthAtLeast(1)},
			PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
		},
		"name": schema.StringAttribute{
			MarkdownDescription: "Name of the " + title + " container in the Compose file of the service (the key under `services:`). " +
				"Changing it manages the other container.",
			Required:      true,
			Validators:    []validator.String{stringvalidator.LengthAtLeast(1), common.Trimmed()},
			PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
		},
		"uuid": schema.StringAttribute{
			MarkdownDescription: "UUID of the container in Coolify.",
			Computed:            true,
			PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
		},
		"human_name": common.ComputedString("Display name of the container in Coolify, up to 255 characters.",
			common.Characters(1, 255), common.Trimmed()),
		"description":         common.ComputedString("Description of the container.", stringvalidator.LengthAtLeast(1), common.Trimmed()),
		"exclude_from_status": computedBool("Whether the status of the service ignores this container (e.g. a container that runs once and exits)."),
		"is_log_drain_enabled": computedBool("Whether Coolify sends the logs of the container to the log drain of the server. " +
			"Coolify refuses `true` (422) unless the server has a log drain."),
	}
}

// computedBool is an Optional + Computed bool that keeps its state value when it is not configured.
func computedBool(description string) schema.BoolAttribute {
	return schema.BoolAttribute{
		MarkdownDescription: description, Optional: true, Computed: true,
		PlanModifiers: []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()},
	}
}

// imageAttribute is the image of the container; Coolify writes it into the Compose file of the service.
func imageAttribute() schema.StringAttribute {
	return common.ComputedString("Docker image of the container, e.g. `nginx:1.27-alpine`. Coolify writes it into the Compose file of the "+
		"service (the next start pulls it). When `coolify_service` sets `docker_compose`, set the image there instead: a new Compose file "+
		"sets the image from the file again.",
		stringvalidator.LengthAtLeast(1), common.Trimmed(),
		stringvalidator.RegexMatches(imagePattern, `must not contain < > & " ' or control characters, because Coolify changes them`))
}

const containerDescription = "Coolify makes the containers of a service from its Compose file (`coolify_service`), so this resource does not " +
	"create or delete one: creating it changes the configured settings of the container, destroying it only removes it from the " +
	"Terraform state (Coolify keeps the settings). Attributes that are not in the configuration keep the value that Coolify has. " +
	"Coolify does not restart the service: the changes take effect at its next start."

// sendString returns the plan value when it is known, not null and not the state value.
func sendString(plan, state types.String) *string {
	if plan.IsUnknown() || plan.IsNull() || plan.Equal(state) {
		return nil
	}
	return plan.ValueStringPointer()
}

func sendBool(plan, state types.Bool) *bool {
	if plan.IsUnknown() || plan.IsNull() || plan.Equal(state) {
		return nil
	}
	return plan.ValueBoolPointer()
}

func sendInt64(plan, state types.Int64) *int64 {
	if plan.IsUnknown() || plan.IsNull() || plan.Equal(state) {
		return nil
	}
	return plan.ValueInt64Pointer()
}

// stringValue maps a string of the API to the state: "" (Coolify stores null) is null.
func stringValue(s *string) types.String {
	if s == nil {
		return types.StringNull()
	}
	return common.EmptyIsNull(*s)
}

// findContainer returns the container whose name (or, after an import, uuid) is key, or nil and
// the names of all containers for the error message.
func findContainer[T any](items []T, nameOf, uuidOf func(T) string, key string) (found *T, names []string) {
	for i, item := range items {
		if nameOf(item) == key || uuidOf(item) == key {
			return &items[i], nil
		}
		names = append(names, nameOf(item))
	}
	sort.Strings(names)
	return nil, names
}

// notFoundError explains that the service has no such container.
func notFoundError(title, serviceUUID, name string, names []string) string {
	list := "none"
	if len(names) > 0 {
		list = strings.Join(names, ", ")
	}
	return fmt.Sprintf("Service %s has no %s container named %q. Its %s containers: %s.", serviceUUID, title, name, title, list)
}

// importContainer takes <service_uuid>/<name or uuid of the container>; Read finds the container.
func importContainer(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	serviceUUID, key, ok := strings.Cut(req.ID, "/")
	if !ok || serviceUUID == "" || key == "" || strings.Contains(key, "/") {
		resp.Diagnostics.AddError("Invalid import ID", fmt.Sprintf("Expected <service_uuid>/<container name or uuid>, got %q.", req.ID))
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("service_uuid"), serviceUUID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("name"), key)...)
}

func configureContainer(req resource.ConfigureRequest, resp *resource.ConfigureResponse) *client.Client {
	if req.ProviderData == nil {
		return nil // The provider is not configured yet (e.g. during validation).
	}
	c, ok := req.ProviderData.(*client.Client)
	if !ok {
		resp.Diagnostics.AddError("Unexpected provider data", fmt.Sprintf("Expected *client.Client, got %T. Please report this issue.", req.ProviderData))
	}
	return c
}
