package provider

import (
	"context"
	"fmt"
	"strings"

	"github.com/coollabsio/coolify-terraform/internal/client"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var (
	_ resource.Resource                = &privateKeyResource{}
	_ resource.ResourceWithConfigure   = &privateKeyResource{}
	_ resource.ResourceWithImportState = &privateKeyResource{}
	_ resource.ResourceWithModifyPlan  = &privateKeyResource{}
)

// NewPrivateKeyResource returns the coolify_private_key resource.
func NewPrivateKeyResource() resource.Resource {
	return &privateKeyResource{}
}

type privateKeyResource struct {
	client *client.Client
}

type privateKeyResourceModel struct {
	UUID        types.String `tfsdk:"uuid"`
	Name        types.String `tfsdk:"name"`
	Description types.String `tfsdk:"description"`
	PrivateKey  types.String `tfsdk:"private_key"`
	PublicKey   types.String `tfsdk:"public_key"`
	Fingerprint types.String `tfsdk:"fingerprint"`
}

func (r *privateKeyResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_private_key"
}

func (r *privateKeyResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "An SSH private key stored in Coolify. Coolify uses it to connect to servers and to clone " +
			"private git repositories with a deploy key. " +
			"Coolify refuses to delete a key while a server, an application, a git app or an S3 storage uses it.",
		Attributes: map[string]schema.Attribute{
			"uuid": schema.StringAttribute{
				MarkdownDescription: "UUID of the private key, set by Coolify.",
				Computed:            true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"name": schema.StringAttribute{
				MarkdownDescription: "Name of the private key. Coolify requires 3 to 255 characters: letters, numbers, spaces and `- _ . / @ & ( ) # , : +`.",
				Required:            true,
				Validators:          []validator.String{trimmed()},
			},
			"description": schema.StringAttribute{
				MarkdownDescription: "Description of the private key, up to 255 characters: letters, numbers, spaces and `- _ . , ! ? ( ) ' \" + = * / @ &`. " +
					"Without it, Coolify sets \"Created by Coolify via API\". Removing it from the configuration keeps the current description.",
				Optional: true,
				Computed: true,
				Validators: []validator.String{
					stringvalidator.LengthAtLeast(1),
					trimmed(),
				},
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"private_key": schema.StringAttribute{
				MarkdownDescription: "The private key in OpenSSH or PEM format (it starts with `-----BEGIN`), unencrypted: Ed25519, ECDSA or RSA with at least 2048 bits. " +
					"Coolify refuses a key that the team already has. Changing it updates the key in place. " +
					"The provider never reads the key back from Coolify (Coolify returns it only to tokens with `read:sensitive`, reformatted). " +
					"When `fingerprint` shows that the key was changed outside Terraform, and after an import, the next apply sends the key again.",
				Required:  true,
				Sensitive: true,
			},
			"public_key": schema.StringAttribute{
				MarkdownDescription: "The OpenSSH public key of the private key, e.g. for `authorized_keys` on a server.",
				Computed:            true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"fingerprint": schema.StringAttribute{
				MarkdownDescription: "SHA-256 fingerprint of the public key, as Coolify shows it.",
				Computed:            true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
		},
	}
}

func (r *privateKeyResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return // The provider is not configured yet (e.g. during validation).
	}
	c, ok := req.ProviderData.(*client.Client)
	if !ok {
		resp.Diagnostics.AddError("Unexpected provider data", fmt.Sprintf("Expected *client.Client, got %T. Please report this issue.", req.ProviderData))
		return
	}
	r.client = c
}

// ModifyPlan marks public_key and fingerprint as unknown when the key changes. Without a key
// change they keep their state values (UseStateForUnknown), so renaming shows no noise.
func (r *privateKeyResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if req.State.Raw.IsNull() || req.Plan.Raw.IsNull() {
		return // Create or destroy.
	}
	var plan, state privateKeyResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() || plan.PrivateKey.Equal(state.PrivateKey) {
		return
	}
	plan.PublicKey = types.StringUnknown()
	plan.Fingerprint = types.StringUnknown()
	resp.Diagnostics.Append(resp.Plan.Set(ctx, plan)...)
}

func (r *privateKeyResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan privateKeyResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	var description *string // Unknown (not in the configuration): Coolify sets its default.
	if !plan.Description.IsUnknown() {
		description = plan.Description.ValueStringPointer()
	}
	uuid, err := r.client.CreatePrivateKey(ctx, client.CreatePrivateKeyRequest{
		Name:        plan.Name.ValueString(),
		Description: description,
		PrivateKey:  plan.PrivateKey.ValueString(),
	})
	if err != nil {
		resp.Diagnostics.AddError("Error creating private key", err.Error())
		return
	}
	if uuid == "" {
		resp.Diagnostics.AddError("Error creating private key", "Coolify answered without the uuid of the new private key.")
		return
	}

	// The key exists now. Save it before the read-back: if that fails, Terraform keeps the key
	// (tainted, replaced on the next apply) instead of losing track of it. A state holds no
	// unknown values, so the values that only the read-back knows are null until then.
	plan.UUID = types.StringValue(uuid)
	for _, v := range []*types.String{&plan.Description, &plan.PublicKey, &plan.Fingerprint} {
		if v.IsUnknown() {
			*v = types.StringNull()
		}
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	key, err := r.client.GetPrivateKey(ctx, uuid)
	if err != nil {
		resp.Diagnostics.AddError("Error reading private key after create", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, privateKeyToModel(key, plan.PrivateKey))...)
}

func (r *privateKeyResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state privateKeyResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	key, err := r.client.GetPrivateKey(ctx, state.UUID.ValueString())
	if client.IsNotFound(err) {
		resp.State.RemoveResource(ctx) // Deleted outside Terraform; plan will create it again.
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Error reading private key", err.Error())
		return
	}
	newState := privateKeyToModel(key, state.PrivateKey)
	// Another fingerprint means the key was changed outside Terraform. Forget the configured
	// key, so the next plan sends it again.
	if !state.Fingerprint.IsNull() && !newState.Fingerprint.IsNull() && !state.Fingerprint.Equal(newState.Fingerprint) {
		newState.PrivateKey = types.StringNull()
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, newState)...)
}

func (r *privateKeyResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state privateKeyResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	update := client.UpdatePrivateKeyRequest{
		Name:        plan.Name.ValueString(),
		Description: plan.Description.ValueStringPointer(),
	}
	// Send the key only when it changed (after an import the state has none).
	if !plan.PrivateKey.Equal(state.PrivateKey) {
		update.PrivateKey = plan.PrivateKey.ValueStringPointer()
	}
	uuid := state.UUID.ValueString()
	if err := r.client.UpdatePrivateKey(ctx, uuid, update); err != nil {
		resp.Diagnostics.AddError("Error updating private key", err.Error())
		return
	}

	key, err := r.client.GetPrivateKey(ctx, uuid)
	if err != nil {
		resp.Diagnostics.AddError("Error reading private key after update", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, privateKeyToModel(key, plan.PrivateKey))...)
}

func (r *privateKeyResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state privateKeyResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	err := r.client.DeletePrivateKey(ctx, state.UUID.ValueString())
	if err != nil && !client.IsNotFound(err) {
		resp.Diagnostics.AddError("Error deleting private key", err.Error())
	}
}

func (r *privateKeyResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("uuid"), req, resp)
}

// privateKeyToModel maps the API answer to the Terraform model. The key is not in the answer
// (or only reformatted), so it comes from the configuration or the state. An empty
// description is null, as for projects. Coolify writes the public key with an empty comment,
// which leaves a trailing space.
func privateKeyToModel(k *client.PrivateKey, privateKey types.String) privateKeyResourceModel {
	description := types.StringNull()
	if k.Description != nil && *k.Description != "" {
		description = types.StringValue(*k.Description)
	}
	return privateKeyResourceModel{
		UUID:        types.StringValue(k.UUID),
		Name:        types.StringValue(k.Name),
		Description: description,
		PrivateKey:  privateKey,
		PublicKey:   types.StringValue(strings.TrimSpace(k.PublicKey)),
		Fingerprint: types.StringPointerValue(k.Fingerprint),
	}
}
