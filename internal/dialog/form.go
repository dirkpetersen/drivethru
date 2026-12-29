package dialog

import (
	"fmt"
	"strings"
)

// splitForm reads n values, each followed (the last one maybe) by sep.
func splitForm(out, sep string, n int) ([]string, error) {
	v := strings.Split(out, sep)
	if len(v) > n && strings.Trim(v[n], "\r\n") == "" {
		v = v[:n]
	}
	if len(v) != n {
		return nil, fmt.Errorf("the dialog returned %d values instead of %d", len(v), n)
	}
	for i := range v {
		v[i] = strings.Trim(v[i], "\r\n")
	}
	return v, nil
}
