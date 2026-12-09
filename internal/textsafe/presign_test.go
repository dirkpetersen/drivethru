package textsafe

import (
	"strings"
	"testing"
)

func TestPresignedQueryHidden(t *testing.T) {
	in := "GET https://b.s3.us-west-2.amazonaws.com/k?X-Amz-Algorithm=AWS4-HMAC-SHA256&X-Amz-Credential=AKIAEXAMPLE%2F2026%2Fus-west-2&X-Amz-Security-Token=TOKENVALUE&x-amz-signature=SIGVALUE&X-Amz-Expires=60 failed"
	for name, fn := range map[string]func(string) string{"RedactSecrets": RedactSecrets, "RedactNotebookToken": RedactNotebookToken} {
		out := fn(in)
		for _, leak := range []string{"AKIAEXAMPLE", "TOKENVALUE", "SIGVALUE"} {
			if strings.Contains(out, leak) {
				t.Errorf("%s leaks %s: %s", name, leak, out)
			}
		}
		if !strings.Contains(out, "X-Amz-Expires=60 failed") {
			t.Errorf("%s over-redacts: %s", name, out)
		}
	}
}
