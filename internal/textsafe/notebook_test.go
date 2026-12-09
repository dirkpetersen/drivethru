package textsafe

import (
	"strings"
	"testing"
)

const nbToken = "0123456789abcdef0123456789abcdef"

func TestNotebookTokenHidden(t *testing.T) {
	for _, in := range []string{
		"DRIVETHRU_NOTEBOOK host=n1 port=2000 token=" + nbToken,
		"line before\nDRIVETHRU_NOTEBOOK host=n1 port=2000 token=" + nbToken + "\nline after",
		"x.out:12:DRIVETHRU_NOTEBOOK host=n1 port=2000 token=" + nbToken,
		"12:DRIVETHRU_NOTEBOOK host=n1 port=2000 token=" + nbToken,
		"[1] DRIVETHRU_NOTEBOOK host=n1 port=2000 token=" + nbToken,
		"http://n1:2000/lab?token=" + nbToken,
		"    or http://127.0.0.1:2000/lab?token=" + nbToken + " (copy it)",
		"open http://127.0.0.1:8888/lab?x=1&token=" + nbToken,
		"JUPYTER_TOKEN=" + nbToken,
	} {
		for name, fn := range map[string]func(string) string{"RedactSecrets": RedactSecrets, "RedactNotebookToken": RedactNotebookToken} {
			if name == "RedactNotebookToken" && strings.HasPrefix(in, "JUPYTER_TOKEN=") {
				continue // an environment variable line is RedactSecrets' job
			}
			got := fn(in)
			if strings.Contains(got, nbToken) {
				t.Errorf("%s(%q) = %q still has the token", name, in, got)
			}
		}
	}
}

func TestRedactNotebookTokenKeepsOtherText(t *testing.T) {
	for _, in := range []string{
		"num_tokens: 512",
		"epoch 3 loss 0.1\nDRIVETHRU_NOTEBOOK is the marker",
		"tokenizer=bert max_new_tokens=64",
	} {
		if got := RedactNotebookToken(in); got != in {
			t.Errorf("RedactNotebookToken(%q) = %q, want it unchanged", in, got)
		}
	}
	got := RedactNotebookToken("DRIVETHRU_NOTEBOOK host=n1 port=2000 token=" + nbToken)
	if !strings.Contains(got, "host=n1 port=2000") {
		t.Errorf("host and port should stay: %q", got)
	}
}
