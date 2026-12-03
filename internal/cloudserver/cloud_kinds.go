package cloudserver

import (
	"context"
	"strconv"

	"github.com/coollabsio/terraform-provider-coolify/internal/client"
	"github.com/coollabsio/terraform-provider-coolify/internal/common"
	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/setplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// The four clouds. Field names and defaults copy createServer of HetznerController.php,
// DigitalOceanController.php, VultrController.php and HostingerController.php (v4.7.10).

const deployNote = " Needs the `deploy` permission of the API token: it runs as root on the new machine."

var hetznerKind = cloudKind{
	name: "hetzner", title: "Hetzner", machine: "Hetzner Cloud server", machineID: "hetzner_server_id",
	deleteFromProvider: true, cloudInit: true,
	attributes: map[string]schema.Attribute{
		"location":       requiredString("Name of the Hetzner location, e.g. `nbg1` (`coolify_hetzner_locations`)."),
		"server_type":    requiredString("Name of the Hetzner server type, e.g. `cx23` (`coolify_hetzner_server_types`); it must be orderable in `location`."),
		"image":          requiredInt64("ID of the Hetzner image (`coolify_hetzner_images`); its architecture must match the server type."),
		"enable_ipv4":    flag("Give the machine a public IPv4 address. Default: `true`. Coolify connects to IPv4 when there is one.", true),
		"enable_ipv6":    flag("Give the machine a public IPv6 address. Default: `true`. At least one of the two must be on.", true),
		"enable_backups": flag("Turn on Hetzner's backups (20% more per month). Default: `false`. When this fails, Coolify keeps the machine without backups.", false),
		"hetzner_ssh_key_ids": idSet(types.Int64Type, "IDs of more Hetzner SSH keys for `root` (`coolify_hetzner_ssh_keys`). Coolify adds the key "+
			"of `private_key_uuid` itself, and uploads it to Hetzner when Hetzner does not have it."+deployNote),
		"hetzner_firewall_ids": idSet(types.Int64Type, "IDs of Hetzner firewalls for the machine (`coolify_hetzner_firewalls`)."),
		"hetzner_network_ids":  idSet(types.Int64Type, "IDs of Hetzner private networks for the machine (`coolify_hetzner_networks`)."),
	},
	request: func(ctx context.Context, p common.Values, base client.CloudServerBase, cloudInit *string, diags *diag.Diagnostics) any {
		return client.CreateHetznerServerRequest{
			CloudServerBase: base,
			Location:        p.Str("location").ValueString(), ServerType: p.Str("server_type").ValueString(), Image: p.Int64("image").ValueInt64(),
			EnableIPv4: p.Bool("enable_ipv4").ValueBool(), EnableIPv6: p.Bool("enable_ipv6").ValueBool(), EnableBackups: p.Bool("enable_backups").ValueBool(),
			HetznerSSHKeyIDs:   int64s(ctx, p["hetzner_ssh_key_ids"], diags),
			HetznerFirewallIDs: int64s(ctx, p["hetzner_firewall_ids"], diags),
			HetznerNetworkIDs:  int64s(ctx, p["hetzner_network_ids"], diags),
			CloudInitScript:    cloudInit,
		}
	},
	validate: func(c common.Values, diags *diag.Diagnostics) {
		if c.Bool("enable_ipv4").Equal(types.BoolValue(false)) && c.Bool("enable_ipv6").Equal(types.BoolValue(false)) {
			diags.AddAttributeError(path.Root("enable_ipv6"), "No public address", "Enable at least one of enable_ipv4 and enable_ipv6: Coolify connects to the machine over its public address.")
		}
	},
}

var digitalOceanKind = cloudKind{
	name: "digitalocean", title: "DigitalOcean", machine: "DigitalOcean droplet", machineID: "digitalocean_droplet_id",
	deleteFromProvider: true, cloudInit: true,
	attributes: map[string]schema.Attribute{
		"region": requiredString("Slug of the DigitalOcean region, e.g. `fra1` (`coolify_digitalocean_regions`)."),
		"size":   requiredString("Slug of the droplet size, e.g. `s-1vcpu-1gb` (`coolify_digitalocean_sizes`); the region must offer it."),
		"image": requiredString("The image: its slug (e.g. `ubuntu-24-04-x64`) or its numeric ID (`coolify_digitalocean_images`). " +
			"A value of digits only is sent as an ID."),
		"enable_ipv6": flag("Give the droplet a public IPv6 address too. Default: `true`.", true),
		"monitoring":  flag("Install DigitalOcean's monitoring agent. Default: `true`.", true),
		"digitalocean_ssh_key_ids": idSet(types.Int64Type, "IDs of more DigitalOcean SSH keys for `root` (`coolify_digitalocean_ssh_keys`). Coolify adds the key "+
			"of `private_key_uuid` itself, and uploads it to DigitalOcean when DigitalOcean does not have it."+deployNote),
	},
	request: func(ctx context.Context, p common.Values, base client.CloudServerBase, cloudInit *string, diags *diag.Diagnostics) any {
		slug := p.Str("image").ValueString()
		var image any = slug
		if id, err := strconv.ParseInt(slug, 10, 64); err == nil {
			image = id
		}
		return client.CreateDigitalOceanServerRequest{
			CloudServerBase: base,
			Region:          p.Str("region").ValueString(), Size: p.Str("size").ValueString(), Image: image,
			EnableIPv6: p.Bool("enable_ipv6").ValueBool(), Monitoring: p.Bool("monitoring").ValueBool(),
			DigitalOceanSSHKeyIDs: int64s(ctx, p["digitalocean_ssh_key_ids"], diags),
			CloudInitScript:       cloudInit,
		}
	},
	notes: "Coolify waits up to 30 seconds for the droplet's address; `ip` is null until it has one.",
}

var vultrKind = cloudKind{
	name: "vultr", title: "Vultr", machine: "Vultr instance", machineID: "vultr_instance_id", stringID: true,
	deleteFromProvider: true, cloudInit: true,
	attributes: map[string]schema.Attribute{
		"region":      requiredString("ID of the Vultr region, e.g. `fra` (`coolify_vultr_regions`)."),
		"plan":        requiredString("ID of the Vultr plan, e.g. `vc2-1c-1gb` (`coolify_vultr_plans`); the region must offer it."),
		"os_id":       requiredInt64("ID of the operating system (`coolify_vultr_operating_systems`)."),
		"enable_ipv6": flag("Give the instance a public IPv6 address. Default: `true`.", true),
		"disable_public_ipv4": flag("Give the instance no public IPv4 address. Default: `false`. Needs `enable_ipv6`: "+
			"Coolify then connects over IPv6.", false),
		"vultr_ssh_key_ids": idSet(types.StringType, "IDs of more Vultr SSH keys for `root` (`coolify_vultr_ssh_keys`). Coolify adds the key "+
			"of `private_key_uuid` itself, and uploads it to Vultr when Vultr does not have it."+deployNote),
	},
	request: func(ctx context.Context, p common.Values, base client.CloudServerBase, cloudInit *string, diags *diag.Diagnostics) any {
		return client.CreateVultrServerRequest{
			CloudServerBase: base,
			Region:          p.Str("region").ValueString(), Plan: p.Str("plan").ValueString(), OSID: p.Int64("os_id").ValueInt64(),
			EnableIPv6: p.Bool("enable_ipv6").ValueBool(), DisablePublicIPv4: p.Bool("disable_public_ipv4").ValueBool(),
			VultrSSHKeyIDs:  stringList(ctx, p["vultr_ssh_key_ids"], diags),
			CloudInitScript: cloudInit,
		}
	},
	validate: func(c common.Values, diags *diag.Diagnostics) {
		if c.Bool("disable_public_ipv4").Equal(types.BoolValue(true)) && c.Bool("enable_ipv6").Equal(types.BoolValue(false)) {
			diags.AddAttributeError(path.Root("enable_ipv6"), "No public address", "Enable IPv6 when disabling public IPv4: Coolify connects to the instance over its public address.")
		}
	},
	notes: "Coolify waits for the instance's address; `ip` is null until it has one.",
}

var hostingerKind = cloudKind{
	name: "hostinger", title: "Hostinger", machine: "Hostinger VPS", machineID: "hostinger_virtual_machine_id",
	attributes: map[string]schema.Attribute{
		"item_id": requiredString("ID of a price of the Hostinger catalog (`coolify_hostinger_catalog`, `items[*].prices[*].id`), e.g. " +
			"`hostingercom-vps-kvm2-usd-1m`: the plan and the billing period. Hostinger charges it at once."),
		"data_center_id": requiredInt64("ID of the Hostinger data center (`coolify_hostinger_data_centers`)."),
		"template_id":    requiredInt64("ID of the operating system template (`coolify_hostinger_templates`)."),
		"enable_backups": flag("Turn on Hostinger's backups. Default: `false`.", false),
		"public_key_ids": idSet(types.Int64Type, "IDs of more Hostinger SSH keys for `root` (`coolify_hostinger_ssh_keys`). "+
			"Coolify adds the key of `private_key_uuid` itself."+deployNote),
		"post_install_script_id": schema.Int64Attribute{
			MarkdownDescription: "ID of a Hostinger post-install script (`coolify_hostinger_post_install_scripts`) that the VPS runs after its setup." +
				deployNote + " " + createOnlyDescription,
			Optional:      true,
			PlanModifiers: []planmodifier.Int64{createOnlyInt64()},
		},
	},
	request: func(ctx context.Context, p common.Values, base client.CloudServerBase, _ *string, diags *diag.Diagnostics) any {
		return client.CreateHostingerServerRequest{
			CloudServerBase: base,
			ItemID:          p.Str("item_id").ValueString(), DataCenterID: p.Int64("data_center_id").ValueInt64(), TemplateID: p.Int64("template_id").ValueInt64(),
			EnableBackups:       p.Bool("enable_backups").ValueBool(),
			PublicKeyIDs:        int64s(ctx, p["public_key_ids"], diags),
			PostInstallScriptID: p.Int64("post_install_script_id").ValueInt64Pointer(),
		}
	},
	notes: "Hostinger uses the name as host name only when it has a dot; else Hostinger picks one. If Hostinger waits for a payment, " +
		"the create fails with Coolify's message and no server is added: finish the order in hPanel.",
}

func requiredString(description string) schema.StringAttribute {
	return schema.StringAttribute{
		MarkdownDescription: description + " " + createOnlyDescription,
		Required:            true,
		Validators:          []validator.String{stringvalidator.LengthAtLeast(1), common.Trimmed()},
		PlanModifiers:       []planmodifier.String{createOnlyString()},
	}
}

func requiredInt64(description string) schema.Int64Attribute {
	return schema.Int64Attribute{
		MarkdownDescription: description + " " + createOnlyDescription,
		Required:            true,
		PlanModifiers:       []planmodifier.Int64{createOnlyInt64()},
	}
}

func flag(description string, value bool) schema.BoolAttribute {
	return schema.BoolAttribute{
		MarkdownDescription: description + " " + createOnlyDescription,
		Optional:            true,
		Computed:            true,
		Default:             booldefault.StaticBool(value),
		PlanModifiers: []planmodifier.Bool{boolplanmodifier.RequiresReplaceIf(
			func(ctx context.Context, req planmodifier.BoolRequest, resp *boolplanmodifier.RequiresReplaceIfFuncResponse) {
				resp.RequiresReplace = !imported(ctx, req.State)
			}, createOnlyDescription, createOnlyDescription)},
	}
}

// idSet is a set of ids at the cloud. [] is refused: it is the same as none for Coolify.
func idSet(element attr.Type, description string) schema.SetAttribute {
	return schema.SetAttribute{
		MarkdownDescription: description + " " + createOnlyDescription,
		Optional:            true,
		ElementType:         element,
		Validators:          []validator.Set{setvalidator.SizeAtLeast(1)},
		PlanModifiers: []planmodifier.Set{setplanmodifier.RequiresReplaceIf(
			func(ctx context.Context, req planmodifier.SetRequest, resp *setplanmodifier.RequiresReplaceIfFuncResponse) {
				resp.RequiresReplace = !imported(ctx, req.State)
			}, createOnlyDescription, createOnlyDescription)},
	}
}

// int64s returns the numbers of a set, nil for a null set.
func int64s(ctx context.Context, v attr.Value, diags *diag.Diagnostics) []int64 {
	set, ok := v.(types.Set)
	if !ok || set.IsNull() || set.IsUnknown() {
		return nil
	}
	var out []int64
	diags.Append(set.ElementsAs(ctx, &out, false)...)
	return out
}

// stringList returns the strings of a set, nil for a null set.
func stringList(ctx context.Context, v attr.Value, diags *diag.Diagnostics) []string {
	set, ok := v.(types.Set)
	if !ok || set.IsNull() || set.IsUnknown() {
		return nil
	}
	var out []string
	diags.Append(set.ElementsAs(ctx, &out, false)...)
	return out
}
