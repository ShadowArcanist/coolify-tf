package database

// Kind is what the tests (package database_test) read of a database type.
type Kind struct {
	Name, Conf      string
	Public          bool
	Fields, Secrets []Field
}

// Field is a type field or a secret of a Kind.
type Field struct{ Name string }

// KindOf returns the test view of the database type, e.g. "postgresql".
func KindOf(name string) Kind {
	k := databaseKinds[name]
	out := Kind{Name: k.name, Conf: k.conf, Public: k.public}
	for _, f := range k.fields {
		out.Fields = append(out.Fields, Field{f.name})
	}
	for _, s := range k.secrets {
		out.Secrets = append(out.Secrets, Field{s.name})
	}
	return out
}
