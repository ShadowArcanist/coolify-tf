package client

import (
	"net/http"
	"testing"
)

// TestGetS3Storage_typeBeforeV47: Coolify before v4.7 has only s3 storages and answers without
// type; GetS3Storage reads that as s3.
func TestGetS3Storage_typeBeforeV47(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"uuid":"s1","name":"backups","endpoint":"https://s3.example.com","bucket":"b","region":"us-east-1"}`))
	}, "")
	s, err := c.GetS3Storage(t.Context(), "s1")
	if err != nil {
		t.Fatal(err)
	}
	if s.Type != "s3" || s.SkipTLSVerification || s.PrivateKeyUUID != nil {
		t.Errorf("GetS3Storage() = type %q, skip_tls_verification %v, private_key_uuid %v; want s3, false, nil",
			s.Type, s.SkipTLSVerification, s.PrivateKeyUUID)
	}
}
