package textsafe

import (
	"regexp"
	"strings"
)

// SecretNotSaved replaces a secret hidden by RedactSecrets.
const SecretNotSaved = "«secret not saved»"

// The patterns are shared by every place that must not keep a secret: the
// saved conversation (internal/launch) and the run record written next to
// downloaded results (internal/app), so they can't drift apart.
var (
	pemBlock   = regexp.MustCompile(`(?s)-----BEGIN [A-Z0-9 ]*PRIVATE KEY(?: BLOCK)?-----.*?-----END [A-Z0-9 ]*PRIVATE KEY(?: BLOCK)?-----`)
	pemOpen    = regexp.MustCompile(`(?s)-----BEGIN [A-Z0-9 ]*PRIVATE KEY(?: BLOCK)?-----.*`) // cut off: no END line
	puttyKey   = regexp.MustCompile(`(?s)PuTTY-User-Key-File-\d+:.*?(?:Private-MAC:[^\n]*|$)`)
	netrcLine  = regexp.MustCompile(`(?i)(\bmachine\s+\S+(?:\s+login\s+\S+)?\s+password\s+)\S+`)
	netrcOwn   = regexp.MustCompile(`(?im)^([ \t]*password[ \t]+)\S+`)
	secretPair = regexp.MustCompile(`(?i)\b([a-z0-9_.-]*(?:password|passwd|passphrase|secret|token|access[_-]?key|api[_-]?key|private[_-]?key|authorization)[a-z0-9_.-]*["']?[ \t]*[:=][ \t]*)("[^"\n]*"|'[^'\n]*'|(?:Bearer[ \t]+|Basic[ \t]+)?[^\s,;]+)`)
	bearer     = regexp.MustCompile(`(?i)(\bBearer[ \t]+)[A-Za-z0-9._~+/=-]{8,}`)
	// hfToken is a bare Hugging Face access token (the token file holds only
	// the value): hf_ and 30 or more letters and digits, so identifiers such
	// as hf_model_name (with underscores) are left alone.
	hfToken = regexp.MustCompile(`\bhf_[A-Za-z0-9]{30,}\b`)
	// flagSecret is an option whose name has a secret word as a whole part
	// (--password x, --hf-token=x, --api_key "x"): not --max_new_tokens or
	// --tokenizer. The value is a word or a quoted string. The dash must
	// start a word, so prose such as "top-secret project" is left alone.
	flagSecret = regexp.MustCompile(`(?i)(^|[\s"'=])(--?(?:\w+[-_])*(?:token|password|passwd|passphrase|secret|api[-_]?key|private[-_]?key|access[-_]?key)(?:[-_]\w+)*(?:=|[ \t]+))("[^"]*"|'[^']*'|[^\s"']+)`)
)

// RedactSecrets hides secrets in s: private key blocks, netrc passwords,
// key=value lines whose name says password, secret, token or key, bearer
// tokens and the values of options such as --password x.
func RedactSecrets(s string) string {
	s = pemBlock.ReplaceAllString(s, SecretNotSaved)
	s = pemOpen.ReplaceAllString(s, SecretNotSaved)
	s = puttyKey.ReplaceAllString(s, SecretNotSaved)
	s = netrcLine.ReplaceAllString(s, "${1}"+SecretNotSaved)
	s = netrcOwn.ReplaceAllString(s, "${1}"+SecretNotSaved)
	s = presigned.ReplaceAllString(s, "${1}"+SecretNotSaved) // before secretPair, which would eat the rest of the URL
	s = secretPair.ReplaceAllStringFunc(s, func(m string) string {
		p := secretPair.FindStringSubmatch(m)
		if strings.HasPrefix(p[2], "«") { // already hidden above
			return m
		}
		return p[1] + SecretNotSaved
	})
	s = bearer.ReplaceAllString(s, "${1}"+SecretNotSaved)
	s = RedactHFToken(s)
	s = flagSecret.ReplaceAllStringFunc(s, func(m string) string {
		p := flagSecret.FindStringSubmatch(m)
		if strings.HasPrefix(p[3], "«") { // already hidden above
			return m
		}
		return p[1] + p[2] + SecretNotSaved
	})
	return s
}

// RedactHFToken hides bare Hugging Face access tokens (M98), wherever they
// appear; it is narrow enough to apply to every remote output.
func RedactHFToken(s string) string {
	return hfToken.ReplaceAllString(s, SecretNotSaved)
}

var (
	notebookLine = regexp.MustCompile(`(\bDRIVETHRU_NOTEBOOK\b[^\n]*?\btoken=)\S*`)
	urlToken     = regexp.MustCompile(`([?&;]token=)[^\s&"'<>]+`)
	// presigned is the secret part of a presigned S3 link (a bearer secret).
	presigned = regexp.MustCompile(`(?i)([?&;](?:X-Amz-)?(?:Signature|Security-Token|Credential)=)[^\s&"'<>]+`)
)

// RedactNotebookToken hides the token of a Jupyter notebook job (M93) in a
// log: the value of the DRIVETHRU_NOTEBOOK line and of a "?token=" in a URL such
// as the one Jupyter prints at start. It is narrower than RedactSecrets, so
// a job's own "num_tokens: 512" stays readable in job logs shown to the
// model; RedactSecrets covers both patterns too (its token=value rule).
func RedactNotebookToken(s string) string {
	s = notebookLine.ReplaceAllString(s, "${1}"+SecretNotSaved)
	s = presigned.ReplaceAllString(s, "${1}"+SecretNotSaved)
	return urlToken.ReplaceAllString(s, "${1}"+SecretNotSaved)
}
