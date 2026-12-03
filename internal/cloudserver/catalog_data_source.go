package cloudserver

import (
	"context"
	"net/url"
	"strings"

	"github.com/coollabsio/terraform-provider-coolify/internal/client"
	"github.com/coollabsio/terraform-provider-coolify/internal/common"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// One implementation serves every catalog of the clouds (GET /hetzner/locations, ...). Coolify
// asks the cloud's API with the cloud token and answers the cloud's objects as they are; the data
// sources keep the fields that a create needs to choose.

type fieldType int

const (
	str     fieldType = iota
	integer           // a JSON number without fraction
	number            // a JSON number
	names             // a list of strings, or of objects with a "name" (the names)
	objects           // a list of objects with the fields in sub
)

type catalogField struct {
	name        string
	key         string // JSON key, "a.b" for a nested object; "" is name
	typ         fieldType
	description string
	sub         []catalogField
}

type catalog struct {
	name        string // "hetzner_locations": coolify_hetzner_locations
	cloud       string // "hetzner": the cloud token must be of this cloud
	path        string // "/hetzner/locations"
	list        string // attribute of the list, e.g. "locations"
	description string
	location    bool // has the filter "location" (Hetzner server types)
	fields      []catalogField
}

func cf(name string, typ fieldType, description string) catalogField {
	return catalogField{name: name, typ: typ, description: description}
}

var sshKeyFields = []catalogField{
	cf("id", integer, "ID of the key: use it in the `..._ssh_key_ids` of a server."),
	cf("name", str, "Name of the key."),
	cf("fingerprint", str, "MD5 fingerprint of the key."),
	cf("public_key", str, "The public key."),
}

var catalogs = []catalog{
	{
		name: "hetzner_locations", cloud: "hetzner", path: "/hetzner/locations", list: "locations",
		description: "The Hetzner locations (data centers) that a `coolify_hetzner_server` can use.",
		fields: []catalogField{
			cf("id", integer, "ID of the location."),
			cf("name", str, "Name of the location, e.g. `nbg1`: the `location` of a server."),
			cf("description", str, "Description, e.g. `Nuremberg DC Park 1`."),
			cf("country", str, "Country code, e.g. `DE`."),
			cf("city", str, "City."),
			cf("network_zone", str, "Network zone, e.g. `eu-central`: a private network works only within one zone."),
		},
	},
	{
		name: "hetzner_server_types", cloud: "hetzner", path: "/hetzner/server-types", list: "server_types", location: true,
		description: "The Hetzner server types (sizes) that can be ordered now: Coolify leaves out deprecated types, and keeps only the locations where a type is in stock.",
		fields: []catalogField{
			cf("id", integer, "ID of the server type."),
			cf("name", str, "Name, e.g. `cx23`: the `server_type` of a server."),
			cf("description", str, "Description."),
			cf("cores", integer, "Number of CPU cores."),
			cf("memory", number, "Memory in GB."),
			cf("disk", integer, "Disk size in GB."),
			cf("architecture", str, "CPU architecture: `x86` or `arm`. The image must have the same."),
			cf("cpu_type", str, "`shared` or `dedicated`."),
			cf("locations", names, "Names of the locations where the type can be ordered."),
			{name: "prices", typ: objects, description: "Prices per location (in EUR).", sub: []catalogField{
				cf("location", str, "Name of the location."),
				{name: "price_hourly_net", key: "price_hourly.net", typ: str, description: "Price per hour without VAT."},
				{name: "price_hourly_gross", key: "price_hourly.gross", typ: str, description: "Price per hour with VAT."},
				{name: "price_monthly_net", key: "price_monthly.net", typ: str, description: "Price per month without VAT."},
				{name: "price_monthly_gross", key: "price_monthly.gross", typ: str, description: "Price per month with VAT."},
			}},
		},
	},
	{
		name: "hetzner_images", cloud: "hetzner", path: "/hetzner/images", list: "images",
		description: "The Hetzner system images (operating systems) without the deprecated ones. One name (e.g. `ubuntu-24.04`) has an image per architecture.",
		fields: []catalogField{
			cf("id", integer, "ID of the image: the `image` of a server."),
			cf("name", str, "Name, e.g. `ubuntu-24.04`."),
			cf("description", str, "Description."),
			cf("os_flavor", str, "Operating system, e.g. `ubuntu`."),
			cf("os_version", str, "Version of the operating system."),
			cf("architecture", str, "CPU architecture: `x86` or `arm`."),
		},
	},
	{
		name: "hetzner_ssh_keys", cloud: "hetzner", path: "/hetzner/ssh-keys", list: "ssh_keys",
		description: "The SSH keys of the Hetzner project.", fields: sshKeyFields,
	},
	{
		name: "hetzner_firewalls", cloud: "hetzner", path: "/hetzner/firewalls", list: "firewalls",
		description: "The firewalls of the Hetzner project.",
		fields:      []catalogField{cf("id", integer, "ID of the firewall: use it in `hetzner_firewall_ids`."), cf("name", str, "Name of the firewall.")},
	},
	{
		name: "hetzner_networks", cloud: "hetzner", path: "/hetzner/networks", list: "networks",
		description: "The private networks of the Hetzner project.",
		fields: []catalogField{
			cf("id", integer, "ID of the network: use it in `hetzner_network_ids`."),
			cf("name", str, "Name of the network."),
			cf("ip_range", str, "Address range, e.g. `10.0.0.0/16`."),
		},
	},
	{
		name: "digitalocean_regions", cloud: "digitalocean", path: "/digitalocean/regions", list: "regions",
		description: "The DigitalOcean regions that are available now.",
		fields: []catalogField{
			cf("slug", str, "Slug, e.g. `fra1`: the `region` of a droplet."),
			cf("name", str, "Name, e.g. `Frankfurt 1`."),
			cf("sizes", names, "Slugs of the sizes that the region offers."),
			cf("features", names, "Features of the region, e.g. `ipv6`."),
		},
	},
	{
		name: "digitalocean_sizes", cloud: "digitalocean", path: "/digitalocean/sizes", list: "sizes",
		description: "The DigitalOcean droplet sizes that are available now.",
		fields: []catalogField{
			cf("slug", str, "Slug, e.g. `s-1vcpu-1gb`: the `size` of a droplet."),
			cf("description", str, "Description, e.g. `Basic`."),
			cf("memory", integer, "Memory in MB."),
			cf("vcpus", integer, "Number of virtual CPUs."),
			cf("disk", integer, "Disk size in GB."),
			cf("transfer", number, "Included transfer in TB."),
			cf("price_monthly", number, "Price per month in USD."),
			cf("price_hourly", number, "Price per hour in USD."),
			cf("regions", names, "Slugs of the regions that offer the size."),
		},
	},
	{
		name: "digitalocean_images", cloud: "digitalocean", path: "/digitalocean/images", list: "images",
		description: "The public DigitalOcean distribution images.",
		fields: []catalogField{
			cf("id", integer, "ID of the image."),
			cf("slug", str, "Slug, e.g. `ubuntu-24-04-x64`: the `image` of a droplet."),
			cf("name", str, "Name, e.g. `24.04 (LTS) x64`."),
			cf("distribution", str, "Distribution, e.g. `Ubuntu`."),
			cf("description", str, "Description."),
			cf("regions", names, "Slugs of the regions that have the image."),
		},
	},
	{
		name: "digitalocean_ssh_keys", cloud: "digitalocean", path: "/digitalocean/ssh-keys", list: "ssh_keys",
		description: "The SSH keys of the DigitalOcean account.", fields: sshKeyFields,
	},
	{
		name: "vultr_regions", cloud: "vultr", path: "/vultr/regions", list: "regions",
		description: "The Vultr regions.",
		fields: []catalogField{
			cf("id", str, "ID, e.g. `fra`: the `region` of an instance."),
			cf("city", str, "City."),
			cf("country", str, "Country code."),
			cf("continent", str, "Continent."),
			cf("options", names, "Options of the region, e.g. `ddos_protection`."),
		},
	},
	{
		name: "vultr_plans", cloud: "vultr", path: "/vultr/plans", list: "plans",
		description: "The Vultr plans (sizes).",
		fields: []catalogField{
			cf("id", str, "ID, e.g. `vc2-1c-1gb`: the `plan` of an instance."),
			cf("type", str, "Type of the plan, e.g. `vc2`."),
			cf("vcpu_count", integer, "Number of virtual CPUs."),
			cf("ram", integer, "Memory in MB."),
			cf("disk", integer, "Disk size in GB."),
			cf("bandwidth", integer, "Included transfer in GB."),
			cf("monthly_cost", number, "Price per month in USD."),
			cf("locations", names, "IDs of the regions that offer the plan."),
		},
	},
	{
		name: "vultr_operating_systems", cloud: "vultr", path: "/vultr/os", list: "operating_systems",
		description: "The operating systems that a Vultr instance can have.",
		fields: []catalogField{
			cf("id", integer, "ID: the `os_id` of an instance."),
			cf("name", str, "Name, e.g. `Ubuntu 24.04 LTS x64`."),
			cf("arch", str, "Architecture, e.g. `x64`."),
			cf("family", str, "Family, e.g. `ubuntu`."),
		},
	},
	{
		name: "vultr_ssh_keys", cloud: "vultr", path: "/vultr/ssh-keys", list: "ssh_keys",
		description: "The SSH keys of the Vultr account.",
		fields: []catalogField{
			cf("id", str, "ID of the key: use it in `vultr_ssh_key_ids`."),
			cf("name", str, "Name of the key."),
			{name: "public_key", key: "ssh_key", typ: str, description: "The public key."},
		},
	},
	{
		name: "hostinger_data_centers", cloud: "hostinger", path: "/hostinger/data-centers", list: "data_centers",
		description: "The Hostinger VPS data centers.",
		fields: []catalogField{
			cf("id", integer, "ID: the `data_center_id` of a VPS."),
			cf("name", str, "Name of the data center."),
			cf("location", str, "Country code, e.g. `nl`."),
			cf("city", str, "City."),
			cf("continent", str, "Continent."),
		},
	},
	{
		name: "hostinger_catalog", cloud: "hostinger", path: "/hostinger/catalog", list: "items",
		description: "The Hostinger KVM VPS plans with their prices.",
		fields: []catalogField{
			cf("id", str, "ID of the plan, e.g. `hostingercom-vps-kvm2`."),
			cf("name", str, "Name, e.g. `KVM 2`."),
			{name: "prices", typ: objects, description: "Prices of the plan, one per billing period.", sub: []catalogField{
				cf("id", str, "ID of the price, e.g. `hostingercom-vps-kvm2-usd-1m`: the `item_id` of a VPS."),
				cf("name", str, "Name of the price."),
				cf("currency", str, "Currency, e.g. `USD`."),
				cf("price", integer, "Price of a period, in cents."),
				cf("first_period_price", integer, "Price of the first period, in cents."),
				cf("period", integer, "Length of the billing period."),
				cf("period_unit", str, "Unit of the period, e.g. `month`."),
			}},
		},
	},
	{
		name: "hostinger_templates", cloud: "hostinger", path: "/hostinger/templates", list: "templates",
		description: "The Hostinger operating system templates.",
		fields: []catalogField{
			cf("id", integer, "ID: the `template_id` of a VPS."),
			cf("name", str, "Name, e.g. `Ubuntu 24.04 LTS`."),
			cf("description", str, "Description."),
		},
	},
	{
		name: "hostinger_ssh_keys", cloud: "hostinger", path: "/hostinger/ssh-keys", list: "ssh_keys",
		description: "The SSH keys of the Hostinger account.",
		fields: []catalogField{
			cf("id", integer, "ID of the key: use it in `public_key_ids`."),
			cf("name", str, "Name of the key."),
			{name: "public_key", key: "key", typ: str, description: "The public key."},
		},
	},
	{
		name: "hostinger_post_install_scripts", cloud: "hostinger", path: "/hostinger/post-install-scripts", list: "post_install_scripts",
		description: "The post-install scripts of the Hostinger account (without their content).",
		fields: []catalogField{
			cf("id", integer, "ID: the `post_install_script_id` of a VPS."),
			cf("name", str, "Name of the script."),
		},
	},
}

// newCatalogDataSource returns the data source of the catalog with the name.
func newCatalogDataSource(name string) func() datasource.DataSource {
	for _, c := range catalogs {
		if c.name == name {
			return func() datasource.DataSource { return &catalogDataSource{catalog: c} }
		}
	}
	panic("no catalog " + name)
}

// NewHetznerLocationsDataSource and the others return the catalog data sources.
var (
	NewHetznerLocationsDataSource            = newCatalogDataSource("hetzner_locations")
	NewHetznerServerTypesDataSource          = newCatalogDataSource("hetzner_server_types")
	NewHetznerImagesDataSource               = newCatalogDataSource("hetzner_images")
	NewHetznerSSHKeysDataSource              = newCatalogDataSource("hetzner_ssh_keys")
	NewHetznerFirewallsDataSource            = newCatalogDataSource("hetzner_firewalls")
	NewHetznerNetworksDataSource             = newCatalogDataSource("hetzner_networks")
	NewDigitalOceanRegionsDataSource         = newCatalogDataSource("digitalocean_regions")
	NewDigitalOceanSizesDataSource           = newCatalogDataSource("digitalocean_sizes")
	NewDigitalOceanImagesDataSource          = newCatalogDataSource("digitalocean_images")
	NewDigitalOceanSSHKeysDataSource         = newCatalogDataSource("digitalocean_ssh_keys")
	NewVultrRegionsDataSource                = newCatalogDataSource("vultr_regions")
	NewVultrPlansDataSource                  = newCatalogDataSource("vultr_plans")
	NewVultrOperatingSystemsDataSource       = newCatalogDataSource("vultr_operating_systems")
	NewVultrSSHKeysDataSource                = newCatalogDataSource("vultr_ssh_keys")
	NewHostingerDataCentersDataSource        = newCatalogDataSource("hostinger_data_centers")
	NewHostingerCatalogDataSource            = newCatalogDataSource("hostinger_catalog")
	NewHostingerTemplatesDataSource          = newCatalogDataSource("hostinger_templates")
	NewHostingerSSHKeysDataSource            = newCatalogDataSource("hostinger_ssh_keys")
	NewHostingerPostInstallScriptsDataSource = newCatalogDataSource("hostinger_post_install_scripts")
)

var (
	_ datasource.DataSource              = &catalogDataSource{}
	_ datasource.DataSourceWithConfigure = &catalogDataSource{}
)

type catalogDataSource struct {
	catalog catalog
	client  *client.Client
}

func (d *catalogDataSource) Metadata(ctx context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_" + d.catalog.name
}

func (d *catalogDataSource) Schema(ctx context.Context, req datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	c := d.catalog
	title := map[string]string{"hetzner": "Hetzner", "digitalocean": "DigitalOcean", "vultr": "Vultr", "hostinger": "Hostinger"}[c.cloud]
	attrs := map[string]schema.Attribute{
		"cloud_token_uuid": schema.StringAttribute{
			MarkdownDescription: "UUID of a `coolify_cloud_token` of " + title + " (cloud `" + c.cloud + "`): Coolify asks " + title + "'s API with it.",
			Required:            true,
			Validators:          []validator.String{stringvalidator.LengthAtLeast(1)},
		},
		c.list: schema.ListNestedAttribute{
			MarkdownDescription: "The list, in " + title + "'s order.",
			Computed:            true,
			NestedObject:        schema.NestedAttributeObject{Attributes: catalogAttributes(c.fields)},
		},
	}
	if c.location {
		attrs["location"] = schema.StringAttribute{
			MarkdownDescription: "Only the types that can be ordered in this location, e.g. `nbg1`.",
			Optional:            true,
			Validators:          []validator.String{stringvalidator.LengthAtLeast(1), common.Trimmed()},
		}
	}
	resp.Schema = schema.Schema{
		MarkdownDescription: c.description + " Coolify reads it from " + title + "'s API with a cloud token.",
		Attributes:          attrs,
	}
}

func catalogAttributes(fields []catalogField) map[string]schema.Attribute {
	out := map[string]schema.Attribute{}
	for _, field := range fields {
		switch field.typ {
		case str:
			out[field.name] = schema.StringAttribute{MarkdownDescription: field.description, Computed: true}
		case integer:
			out[field.name] = schema.Int64Attribute{MarkdownDescription: field.description, Computed: true}
		case number:
			out[field.name] = schema.Float64Attribute{MarkdownDescription: field.description, Computed: true}
		case names:
			out[field.name] = schema.ListAttribute{MarkdownDescription: field.description, Computed: true, ElementType: types.StringType}
		case objects:
			out[field.name] = schema.ListNestedAttribute{
				MarkdownDescription: field.description, Computed: true,
				NestedObject: schema.NestedAttributeObject{Attributes: catalogAttributes(field.sub)},
			}
		}
	}
	return out
}

func (d *catalogDataSource) Configure(ctx context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = common.ConfigureDataSource(req, resp)
}

func (d *catalogDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	c := d.catalog
	var token, location types.String
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("cloud_token_uuid"), &token)...)
	query := url.Values{}
	if c.location {
		resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("location"), &location)...)
		if !location.IsNull() {
			query.Set("location", location.ValueString())
		}
	}
	if resp.Diagnostics.HasError() {
		return
	}
	items, err := d.client.ListCloudCatalog(ctx, c.path, token.ValueString(), query)
	if err != nil {
		resp.Diagnostics.AddError("Error reading "+strings.ReplaceAll(c.name, "_", " "), err.Error())
		return
	}
	list := catalogList(ctx, c.fields, items, &resp.Diagnostics)
	state := map[string]attr.Value{"cloud_token_uuid": token, c.list: list}
	if c.location {
		state["location"] = location
	}
	for name, v := range state {
		resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root(name), v)...)
	}
}

// catalogObjectType is the type of an item of the list.
func catalogObjectType(fields []catalogField) types.ObjectType {
	t := types.ObjectType{AttrTypes: map[string]attr.Type{}}
	for name, a := range catalogAttributes(fields) {
		t.AttrTypes[name] = a.GetType()
	}
	return t
}

// catalogList maps the cloud's objects to the list attribute. A missing value is null.
func catalogList(ctx context.Context, fields []catalogField, items []map[string]any, diags *diag.Diagnostics) types.List {
	objType := catalogObjectType(fields)
	values := make([]attr.Value, 0, len(items))
	for _, item := range items {
		attrs := map[string]attr.Value{}
		for _, field := range fields {
			attrs[field.name] = catalogValue(ctx, field, lookup(item, field), diags)
		}
		obj, d := types.ObjectValue(objType.AttrTypes, attrs)
		diags.Append(d...)
		values = append(values, obj)
	}
	list, d := types.ListValue(objType, values)
	diags.Append(d...)
	return list
}

// lookup returns the value of the field's key ("a.b" goes into the object a).
func lookup(item map[string]any, field catalogField) any {
	key := field.key
	if key == "" {
		key = field.name
	}
	var v any = item
	for _, part := range strings.Split(key, ".") {
		m, ok := v.(map[string]any)
		if !ok {
			return nil
		}
		v = m[part]
	}
	return v
}

func catalogValue(ctx context.Context, field catalogField, v any, diags *diag.Diagnostics) attr.Value {
	switch field.typ {
	case str:
		if s, ok := v.(string); ok {
			return types.StringValue(s)
		}
		return types.StringNull()
	case integer:
		if n, ok := v.(float64); ok {
			return types.Int64Value(int64(n))
		}
		return types.Int64Null()
	case number:
		if n, ok := v.(float64); ok {
			return types.Float64Value(n)
		}
		return types.Float64Null()
	case names:
		list, ok := v.([]any)
		if !ok {
			return types.ListNull(types.StringType)
		}
		names := make([]attr.Value, 0, len(list))
		for _, e := range list {
			if m, ok := e.(map[string]any); ok {
				e = m["name"]
			}
			if s, ok := e.(string); ok {
				names = append(names, types.StringValue(s))
			}
		}
		out, d := types.ListValue(types.StringType, names)
		diags.Append(d...)
		return out
	default: // objects
		list, ok := v.([]any)
		if !ok {
			return types.ListNull(catalogObjectType(field.sub))
		}
		items := make([]map[string]any, 0, len(list))
		for _, e := range list {
			if m, ok := e.(map[string]any); ok {
				items = append(items, m)
			}
		}
		return catalogList(ctx, field.sub, items, diags)
	}
}
