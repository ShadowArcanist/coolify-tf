package application

// Unexported functions that the tests (package application_test) use.
var (
	NormalizedGitRepository = normalizedGitRepository
	DerefString             = derefString
	SecretNames             = func() []string {
		var out []string
		for _, s := range appSecrets {
			out = append(out, s.name)
		}
		return out
	}
	FieldNames = func() []string {
		var out []string
		for _, f := range appFields {
			out = append(out, f.name)
		}
		return out
	}
)
