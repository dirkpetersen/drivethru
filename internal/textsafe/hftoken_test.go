package textsafe

import "testing"

// M98: a bare Hugging Face token is hidden; identifiers that start with hf_
// are not.
func TestRedactHFToken(t *testing.T) {
	tok := "hf_abcdefghijklmnopqrstuvwxyzABCDEF1234"
	for in, want := range map[string]string{
		tok + "\n":                         SecretNotSaved + "\n",
		"token is " + tok + " ok":          "token is " + SecretNotSaved + " ok",
		"hf_model_name = llama":            "hf_model_name = llama",
		"hf_short123":                      "hf_short123",
		"export HF_HOME=/scratch/hf_cache": "export HF_HOME=/scratch/hf_cache",
	} {
		if got := RedactHFToken(in); got != want {
			t.Errorf("RedactHFToken(%q) = %q, want %q", in, got, want)
		}
	}
	if got := RedactSecrets(tok); got != SecretNotSaved {
		t.Errorf("RedactSecrets(token) = %q", got)
	}
}
