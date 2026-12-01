package env

// Kind is what the tests (package env_test) read of a variable kind.
type Kind struct {
	Name, List  string
	Parents     []Parent
	Shared, App bool
}

// Parent is an attribute that selects the list of a Kind.
type Parent struct{ Name string }

// KindOf returns the test view of the variable kind, e.g. "application_env".
func KindOf(name string) Kind {
	k := envKinds[name]
	out := Kind{Name: k.name, List: k.list, Shared: k.shared, App: k.app}
	for _, p := range k.parents {
		out.Parents = append(out.Parents, Parent{p.name})
	}
	return out
}

// NewResource returns the constructor of the variable resource of the kind.
var NewResource = newEnvResource
