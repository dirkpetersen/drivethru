package textsafe

import (
	"strings"
	"testing"
)

func TestRedactSecretsFlags(t *testing.T) {
	for _, c := range []struct{ in, gone string }{
		{"run --password 'p@ss w' now", "p@ss"},
		{`run --password="x y z" now`, "x y z"},
		{"run --hf-token abc123 now", "abc123"},
		{"run --api_key abc123 now", "abc123"},
		{"run --auth-token abc123 now", "abc123"},
		{"login -password abc123", "abc123"},
	} {
		got := RedactSecrets(c.in)
		if strings.Contains(got, c.gone) || strings.Count(got, SecretNotSaved) != 1 || strings.Contains(got, "saved» ") && strings.Contains(got, "saved» not") {
			t.Errorf("RedactSecrets(%q) = %q", c.in, got)
		}
	}
	for _, keep := range []string{
		"python gen.py --max_new_tokens 256", "python gen.py --tokenizer gpt2", "git log --author Jane",
		"ssh-keygen -t ed25519", "python x.py --keep-going yes", "python x.py --key-size 4096",
		"a top-secret project", "the auth-token is expired", "see /data/api-key notes",
	} {
		if got := RedactSecrets(keep); got != keep {
			t.Errorf("ordinary text changed: %q -> %q", keep, got)
		}
	}
}
