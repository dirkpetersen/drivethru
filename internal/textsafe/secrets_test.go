package textsafe

import (
	"strings"
	"testing"
)

func TestRedactSecrets(t *testing.T) {
	for _, c := range []struct{ in, gone string }{
		{"-----BEGIN OPENSSH PRIVATE KEY-----\nabc123\n-----END OPENSSH PRIVATE KEY-----", "abc123"},
		{"-----BEGIN RSA PRIVATE KEY-----\ncutoffbody", "cutoffbody"},
		{"machine h login u password hunter2", "hunter2"},
		{"api_key = 'sk-12345'", "sk-12345"},
		{"Authorization: Bearer abcdefghijkl", "abcdefghijkl"},
		{"run --password hunter2 now", "hunter2"},
		{"run --token=tok123 now", "tok123"},
		{"passphrase: correct-horse", "correct-horse"},
	} {
		got := RedactSecrets(c.in)
		if strings.Contains(got, c.gone) || !strings.Contains(got, SecretNotSaved) {
			t.Errorf("RedactSecrets(%q) = %q", c.in, got)
		}
	}
	if got := RedactSecrets("python train.py --epochs 10"); got != "python train.py --epochs 10" {
		t.Errorf("plain text changed: %q", got)
	}
}
