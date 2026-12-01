package provider

import (
	"context"
	"fmt"
	"math/big"
	"sort"
	"strings"
	"sync"

	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

// NewServer returns the provider server for Terraform: the framework's server plus one check of
// every create and update (appliedServer).
func NewServer(version string) func() (tfprotov6.ProviderServer, error) {
	framework := providerserver.NewProtocol6WithError(New(version)())
	return func() (tfprotov6.ProviderServer, error) {
		s, err := framework()
		if err != nil {
			return nil, err
		}
		full, ok := s.(frameworkServer)
		if !ok {
			return nil, fmt.Errorf("the framework's server %T lacks the RPCs of actions, list resources or state stores", s)
		}
		return &appliedServer{frameworkServer: full}, nil
	}
}

// frameworkServer is every RPC that the framework's server has. Terraform finds actions, list
// resources and state stores through these optional interfaces, so the wrapper must keep them.
type frameworkServer interface {
	tfprotov6.ProviderServer
	tfprotov6.ActionServer
	tfprotov6.ListResourceServer
	tfprotov6.StateStoreServer
}

// appliedServer compares the new state of a create or update with the plan. A resource sets its
// state from what Coolify answers after the write; when someone else (the Coolify UI, the API, a
// second Terraform run) changes the object between the write and that read-back, the answer
// differs from the plan, and Terraform would stop with "Provider produced inconsistent result
// after apply", which tells the user it is a bug in the provider. This turns it into an error that
// says what happened; the state keeps what Coolify has. Terraform skips its own check when the
// provider reports an error.
type appliedServer struct {
	frameworkServer

	once    sync.Once
	schemas map[string]*tfprotov6.Schema
}

func (s *appliedServer) ApplyResourceChange(ctx context.Context, req *tfprotov6.ApplyResourceChangeRequest) (*tfprotov6.ApplyResourceChangeResponse, error) {
	resp, err := s.frameworkServer.ApplyResourceChange(ctx, req)
	if err != nil || resp == nil || hasError(resp.Diagnostics) || req.PlannedState == nil || resp.NewState == nil {
		return resp, err
	}
	schema := s.schema(ctx, req.TypeName)
	if schema == nil || schema.Block == nil {
		return resp, nil
	}
	typ := schema.ValueType()
	planned, okPlanned := decode(req.PlannedState, typ)
	got, okGot := decode(resp.NewState, typ)
	if !okPlanned || !okGot || planned.IsNull() || got.IsNull() {
		return resp, nil // a destroy, or nothing to compare
	}
	prior, okPrior := decode(req.PriorState, typ)
	creating := !okPrior || prior.IsNull()
	if detail := changedDetail(schema, planned, got); detail != "" {
		resp.Diagnostics = append(resp.Diagnostics, appliedDiagnostic(req.TypeName, detail, creating))
	}
	return resp, nil
}

func (s *appliedServer) schema(ctx context.Context, typeName string) *tfprotov6.Schema {
	s.once.Do(func() {
		resp, err := s.GetProviderSchema(ctx, &tfprotov6.GetProviderSchemaRequest{})
		if err == nil && resp != nil {
			s.schemas = resp.ResourceSchemas
		}
	})
	return s.schemas[typeName]
}

// decode returns the value, or false when it is missing or does not fit the type (Terraform then
// reports the state itself).
func decode(v *tfprotov6.DynamicValue, typ tftypes.Type) (tftypes.Value, bool) {
	if v == nil {
		return tftypes.Value{}, false
	}
	value, err := v.Unmarshal(typ)
	return value, err == nil
}

func hasError(diags []*tfprotov6.Diagnostic) bool {
	for _, d := range diags {
		if d != nil && d.Severity == tfprotov6.DiagnosticSeverityError {
			return true
		}
	}
	return false
}

func appliedDiagnostic(typeName, detail string, creating bool) *tfprotov6.Diagnostic {
	text := "After the apply, Coolify has other values than Terraform planned:\n" + detail +
		"\nThe state now holds what Coolify has. Usually someone else (the Coolify UI, the API or another " +
		"Terraform run) changed this " + typeName + " in Coolify during the apply: run terraform apply again " +
		"to set the configuration. If nobody did, Coolify changed the value itself, and that is a bug in this " +
		"provider: please report it with the values above."
	if creating {
		text += " Terraform marks the new object as tainted, so that apply replaces it; " +
			"run terraform untaint on it to keep it and only update it."
	}
	return &tfprotov6.Diagnostic{
		Severity: tfprotov6.DiagnosticSeverityError,
		Summary:  typeName + ": Coolify has other values than planned",
		Detail:   text,
	}
}

// changedDetail lists the attributes whose planned (known) value differs from the new state, one per
// line, with both values when they are simple and not sensitive.
func changedDetail(schema *tfprotov6.Schema, planned, got tftypes.Value) string {
	var p, g map[string]tftypes.Value
	if planned.As(&p) != nil || got.As(&g) != nil {
		return ""
	}
	sensitive := map[string]bool{}
	for _, a := range schema.Block.Attributes {
		sensitive[a.Name] = a.Sensitive
	}
	names := make([]string, 0, len(p))
	for name := range p {
		names = append(names, name)
	}
	sort.Strings(names)
	var lines []string
	for _, name := range names {
		if !differs(p[name], g[name]) {
			continue
		}
		line := "  - " + name
		if !sensitive[name] {
			want, okWant := simple(p[name])
			have, okHave := simple(g[name])
			if okWant && okHave {
				line += fmt.Sprintf(": Coolify has %s, Terraform planned %s", have, want)
			}
		}
		lines = append(lines, line)
	}
	return strings.Join(lines, "\n")
}

// differs reports whether a known planned value differs from the new value, as Terraform's
// consistency check does: unknown parts of the plan may take any value. Sets with unknown parts are
// not compared.
func differs(planned, got tftypes.Value) bool {
	if !planned.IsKnown() {
		return false
	}
	if planned.IsFullyKnown() {
		return !planned.Equal(got)
	}
	if !got.IsKnown() || got.IsNull() || planned.IsNull() {
		return planned.IsNull() != got.IsNull()
	}
	switch {
	case planned.Type().Is(tftypes.Object{}), planned.Type().Is(tftypes.Map{}):
		var p, g map[string]tftypes.Value
		if planned.As(&p) != nil || got.As(&g) != nil || len(p) != len(g) {
			return true
		}
		for k := range p {
			if differs(p[k], g[k]) {
				return true
			}
		}
	case planned.Type().Is(tftypes.List{}), planned.Type().Is(tftypes.Tuple{}):
		var p, g []tftypes.Value
		if planned.As(&p) != nil || got.As(&g) != nil || len(p) != len(g) {
			return true
		}
		for i := range p {
			if differs(p[i], g[i]) {
				return true
			}
		}
	}
	return false
}

// simple formats a string, number, bool or null for the message.
func simple(v tftypes.Value) (string, bool) {
	if v.IsNull() {
		return "null", true
	}
	if !v.IsKnown() {
		return "", false
	}
	switch {
	case v.Type().Is(tftypes.String):
		var s string
		if v.As(&s) == nil {
			return fmt.Sprintf("%q", s), true
		}
	case v.Type().Is(tftypes.Bool):
		var b bool
		if v.As(&b) == nil {
			return fmt.Sprint(b), true
		}
	case v.Type().Is(tftypes.Number):
		var n big.Float
		if v.As(&n) == nil {
			return n.Text('g', -1), true
		}
	}
	return "", false
}
