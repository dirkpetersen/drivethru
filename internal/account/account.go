// Package account finds the name of the signed-in user. The Enterprise
// edition uses it as the user name on every server.
package account

import (
	"os/user"
	"strings"
)

// Name is the signed-in user's name without a domain, or "" when unknown.
func Name() string {
	u, err := user.Current()
	if err != nil {
		return ""
	}
	return name(u.Username, principal)
}

// Clean takes the domain off a name: jane for CORP\jane and jane@example.edu.
func Clean(s string) string {
	s = strings.TrimSpace(s)
	s = s[strings.LastIndex(s, `\`)+1:]
	s, _, _ = strings.Cut(s, "@")
	return s
}

// name turns DOMAIN\user into user. Entra ID accounts have no such name: they
// show as AzureAD\FirstLast, so the part before the @ of the sign-in name
// (from upn) is used. Windows names ignore case and servers do not, so they
// are given in lower case.
func name(full string, upn func() string) string {
	domain, n, ok := strings.Cut(full, `\`)
	if !ok {
		return Clean(full) // Linux, macOS
	}
	if strings.EqualFold(domain, "AzureAD") {
		if u, _, ok := strings.Cut(upn(), "@"); ok && u != "" {
			n = u
		}
	}
	return strings.ToLower(n)
}
