package common

import (
	"encoding/base64"
	"encoding/binary"
	"strings"
	"testing"
)

// sshBlob is the base64 of an SSH public key blob: the key type and data.
func sshBlob(keyType string, data int) string {
	b := binary.BigEndian.AppendUint32(nil, uint32(len(keyType)))
	b = append(b, keyType...)
	return base64.StdEncoding.EncodeToString(append(b, make([]byte, data)...))
}

// TestNormalizeSSHHostKeys copies the cases of ServerSetting::normalizeSshHostKeys().
func TestNormalizeSSHHostKeys(t *testing.T) {
	ed, rsa := sshBlob("ssh-ed25519", 36), sshBlob("ssh-rsa", 3) // rsa ends with one "="
	if !strings.HasSuffix(rsa, "=") || strings.HasSuffix(rsa, "==") {
		t.Fatalf("rsa blob %q must end with one =", rsa)
	}
	for _, c := range []struct{ input, want string }{
		{"ssh-ed25519 " + ed + " root@host\n", "ssh-ed25519 " + ed},
		// known_hosts: the hosts (also hashed ones) go, comments and markers are skipped.
		{"host1,10.0.0.1 ssh-ed25519 " + ed + "\n# a comment\n@cert-authority * ssh-rsa " + rsa + "\n|1|c2FsdA==|aGFzaA== ssh-rsa " + rsa,
			"ssh-ed25519 " + ed + "\nssh-rsa " + rsa},
		{"ssh-ed25519 " + ed + "\r\nssh-ed25519 " + ed + " again", "ssh-ed25519 " + ed},
		{"ssh-ed25519 " + ed + "\vssh-rsa " + rsa + "\fssh-rsa " + rsa, "ssh-ed25519 " + ed + "\nssh-rsa " + rsa},
		{"\u00a0ssh-ed25519 " + ed + "\u200b", "ssh-ed25519 " + ed}, // Laravel's TrimStrings
		{"\x00ssh-ed25519\t" + ed, "ssh-ed25519 " + ed},             // PHP's trim() of each line
		{"ssh-rsa " + strings.TrimRight(rsa, "="), "ssh-rsa " + strings.TrimRight(rsa, "=")},
		{"ssh-rsa " + ed, ""}, // the blob has another key type
		{"ssh-ed25519 " + base64.StdEncoding.EncodeToString(append([]byte{0, 0, 0, 12}, "ssh-ed25519"...)), ""}, // a length past the end
		{"ssh-ed25519 not-base64!", ""},          // characters outside the alphabet
		{"ecdsa-sha2-nistp256", ""},              // no data
		{"ssh-foo " + sshBlob("ssh-foo", 4), ""}, // unknown key type
		{"", ""},
		{" \n\t ", ""},
	} {
		if got := NormalizeSSHHostKeys(c.input); got != c.want {
			t.Errorf("NormalizeSSHHostKeys(%q) = %q, want %q", c.input, got, c.want)
		}
	}
}

// TestPHPBase64DecodeStrict: base64_decode($s, true) of PHP (ext/standard/base64.c).
func TestPHPBase64DecodeStrict(t *testing.T) {
	for s, want := range map[string]bool{
		"QQ==": true, "QQ": true, "QUI=": true, "QUI": true, "QR==": true, // unused bits are ignored
		"QQ=": false, "QQ===": false, "Q": false, "QQ==QQ==": false, "Q@==": false, "QUJD=": false,
	} {
		if _, ok := phpBase64DecodeStrict(s); ok != want {
			t.Errorf("phpBase64DecodeStrict(%q) ok = %t, want %t", s, ok, want)
		}
	}
}

func TestSSHHostKeys_validator(t *testing.T) {
	ed := "ssh-ed25519 " + sshBlob("ssh-ed25519", 36)
	long := ed + " " + strings.Repeat("x", SSHHostKeyMaxCharacters-len(ed)-1)
	for value, want := range map[string]bool{
		ed: true, long: true, long + "\n": true, long + "x": false, "": false, "  ": false, "ssh-ed25519 AAAA": false,
	} {
		if got := validString(SSHHostKeys(), value); got != want {
			t.Errorf("SSHHostKeys() valid(%.40q) = %t, want %t", value, got, want)
		}
	}
}
