package common

import (
	"context"
	"encoding/base64"
	"encoding/binary"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
)

// SSH host keys: ServerSetting::normalizeSshHostKeys() reads the ssh_host_key of POST /servers
// (since Coolify v4.7). Coolify stores the result and returns it in the "settings" of GET.
// https://github.com/coollabsio/coolify/blob/v4.7.10/app/Models/ServerSetting.php#L609-L668

// SSHHostKeyMessage is Coolify's error for a value without a valid key line.
// https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/ServersController.php#L578-L583
const SSHHostKeyMessage = `The SSH host key must contain public key lines ("type base64") or known_hosts lines.`

// SSHHostKeyMaxCharacters is the max:16384 of the create rule (ServersController.php#L570).
const SSHHostKeyMaxCharacters = 16384

var sshHostKeyType = regexp.MustCompile(`^(ssh-(ed25519|rsa|dss)|ecdsa-sha2-nistp(256|384|521)|sk-(ssh-ed25519|ecdsa-sha2-nistp256)@openssh\.com)$`)

// NormalizeSSHHostKeys returns the keys of input as Coolify stores them: one "type base64" line
// per key, without comments, host names, options or repeated keys; "" when input has no valid
// key. It copies the TrimStrings middleware and normalizeSshHostKeys(): the lines are split at
// PCRE's \R and the fields at \s (without /u: bytes), a line that starts with # or @ is skipped,
// a first field that is not a key type (the hosts of a known_hosts line) is dropped, and the
// base64 data must decode (PHP's strict base64_decode) to a blob of the same key type.
func NormalizeSSHHostKeys(input string) string {
	var keys []string
	for _, line := range phpLines(trimsTo(input)) {
		fields := strings.FieldsFunc(strings.Trim(line, " \t\n\r\x00\x0B"), func(r rune) bool {
			return r == ' ' || r == '\t' || r == '\n' || r == '\v' || r == '\f' || r == '\r'
		})
		if len(fields) == 0 || strings.HasPrefix(fields[0], "#") || strings.HasPrefix(fields[0], "@") {
			continue
		}
		if !sshHostKeyType.MatchString(fields[0]) {
			fields = fields[1:]
		}
		var keyType, blob string
		if len(fields) > 0 {
			keyType = fields[0]
		}
		if len(fields) > 1 {
			blob = fields[1]
		}
		if blobType, ok := sshKeyBlobType(blob); ok && sshHostKeyType.MatchString(keyType) && blobType == keyType {
			if key := keyType + " " + blob; !slices.Contains(keys, key) {
				keys = append(keys, key)
			}
		}
	}
	return strings.Join(keys, "\n")
}

// phpLines splits s like preg_split('/\R/', $s) without /u: at \r\n, \n, \v, \f, \r and the
// byte 0x85.
func phpLines(s string) []string {
	var lines []string
	start := 0
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '\r':
			lines = append(lines, s[start:i])
			if i+1 < len(s) && s[i+1] == '\n' {
				i++
			}
			start = i + 1
		case '\n', '\v', '\f', 0x85:
			lines = append(lines, s[start:i])
			start = i + 1
		}
	}
	return append(lines, s[start:])
}

// sshKeyBlobType copies sshKeyBlobType(): the key type in the first field of the decoded blob.
func sshKeyBlobType(blob string) (string, bool) {
	decoded, ok := phpBase64DecodeStrict(blob)
	if !ok || len(decoded) < 4 {
		return "", false
	}
	length := uint64(binary.BigEndian.Uint32(decoded))
	if uint64(len(decoded)) < 4+length {
		return "", false
	}
	return string(decoded[4 : 4+length]), true
}

// phpBase64DecodeStrict copies base64_decode($s, true) for a value without white space: it
// refuses characters outside the alphabet, data after "=", a last group of one character and
// wrong padding, but takes a value without padding and ignores the unused bits.
func phpBase64DecodeStrict(s string) ([]byte, bool) {
	data := strings.TrimRight(s, "=")
	padding := len(s) - len(data)
	if strings.Contains(data, "=") || len(data)%4 == 1 || (padding > 0 && (padding > 2 || len(s)%4 != 0)) {
		return nil, false
	}
	decoded, err := base64.RawStdEncoding.DecodeString(data)
	return decoded, err == nil
}

// SSHHostKeys refuses a value that Coolify refuses: longer than 16384 characters after the trim,
// or without a valid key line. A value with only white space is refused too (Coolify takes it
// as no key, which Terraform models as null).
func SSHHostKeys() validator.String { return sshHostKeysValidator{} }

type sshHostKeysValidator struct{}

func (sshHostKeysValidator) Description(context.Context) string {
	return "must contain SSH public key lines or known_hosts lines, up to 16384 characters"
}

func (v sshHostKeysValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (sshHostKeysValidator) ValidateString(ctx context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	value := req.ConfigValue.ValueString()
	switch {
	case utf8.RuneCountInString(trimsTo(value)) > SSHHostKeyMaxCharacters:
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid SSH host key",
			fmt.Sprintf("Coolify refuses the value: it has more than %d characters.", SSHHostKeyMaxCharacters))
	case NormalizeSSHHostKeys(value) == "":
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid SSH host key", "Coolify refuses the value: "+SSHHostKeyMessage)
	}
}
