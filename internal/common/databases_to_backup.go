package common

import (
	"context"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
)

// shellMetacharacters are the strings that validateShellSafePath() refuses, in its order
// (bootstrap/helpers/shared.php#L163-L191 of Coolify v4.7.10).
var shellMetacharacters = []string{"`", "$(", "${", "|", "&", ";", "\n", "\r", "\t", ">", "<"}

// phpTrimSet is what PHP's trim() removes.
const phpTrimSet = " \t\n\r\x00\x0b"

// UnsafeDatabasesToBackup copies validateDatabasesBackupInput() of Coolify v4.7.10
// (bootstrap/helpers/shared.php#L503-L540): "|" separates MongoDB databases, "db:col1,col2" lists
// collections, "," separates the other databases, and each name must pass validateShellSafePath().
// It returns the kind of the first refused name ("database name" or "collection name") and the
// refused string, or "" when Coolify takes the value.
func UnsafeDatabasesToBackup(input string) (kind, forbidden string) {
	unsafe := func(name string) string {
		for _, s := range shellMetacharacters {
			if strings.Contains(name, s) {
				return s
			}
		}
		return ""
	}
	for _, entry := range strings.Split(input, "|") {
		entry = strings.Trim(entry, phpTrimSet)
		if entry == "" || entry == "all" || entry == "*" {
			continue
		}
		if database, collections, ok := strings.Cut(entry, ":"); ok {
			if s := unsafe(database); s != "" {
				return "database name", s
			}
			for _, collection := range strings.Split(collections, ",") {
				if s := unsafe(strings.Trim(collection, phpTrimSet)); s != "" {
					return "collection name", s
				}
			}
			continue
		}
		for _, database := range strings.Split(entry, ",") {
			database = strings.Trim(database, phpTrimSet)
			if database == "all" || database == "*" {
				continue
			}
			if s := unsafe(database); s != "" {
				return "database name", s
			}
		}
	}
	return "", ""
}

// DatabasesToBackup refuses a value that UnsafeDatabasesToBackup refuses.
func DatabasesToBackup() validator.String { return databasesToBackupValidator{} }

type databasesToBackupValidator struct{}

func (databasesToBackupValidator) Description(context.Context) string {
	return "database and collection names must not contain ` $( ${ & ; < > or line breaks and tabs (| separates MongoDB databases)"
}

func (v databasesToBackupValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (v databasesToBackupValidator) ValidateString(ctx context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	if kind, forbidden := UnsafeDatabasesToBackup(req.ConfigValue.ValueString()); forbidden != "" {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid databases to back up",
			fmt.Sprintf("Coolify refuses a %s with %q: %s.", kind, forbidden, v.Description(ctx)))
	}
}
