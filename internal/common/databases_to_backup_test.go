package common

import "testing"

// TestUnsafeDatabasesToBackup follows validateDatabasesBackupInput() of Coolify v4.7.10.
func TestUnsafeDatabasesToBackup(t *testing.T) {
	for value, want := range map[string]string{
		"postgres": "", "db1,db2": "", "app_db, other-db": "", "all": "", "*": "", "a|b": "", "db1:col1,col2|db2:col3": "",
		"db$1": "", "a,\tb": "", // PHP's trim() removes the tab before the check
		"db;drop": ";", "a,b&c": "&", "x$(id)": "$(", "x${y}": "${", "a`b`": "`", "a>b": ">", "a<b": "<",
		"db:col;x": ";", "d;b:col": ";", "a\tb": "\t",
	} {
		if _, got := UnsafeDatabasesToBackup(value); got != want {
			t.Errorf("UnsafeDatabasesToBackup(%q) = %q, want %q", value, got, want)
		}
	}
	if !validString(DatabasesToBackup(), "db1,db2") || validString(DatabasesToBackup(), "db;x") {
		t.Error("DatabasesToBackup() must accept db1,db2 and refuse db;x")
	}
}
