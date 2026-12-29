package dialog

import (
	"reflect"
	"testing"
)

func TestSplitForm(t *testing.T) {
	for _, c := range []struct {
		out  string
		want []string
	}{
		{"a\nb\n\n", []string{"a", "b", ""}}, // the last value is empty
		{"a\r\n\r\nc\r\n", []string{"a", "", "c"}},
		{"\n\n\n", []string{"", "", ""}},
		{"a\nb\nc", []string{"a", "b", "c"}},
	} {
		if got, err := splitForm(c.out, "\n", 3); err != nil || !reflect.DeepEqual(got, c.want) {
			t.Errorf("%q: %q %v", c.out, got, err)
		}
	}
	if _, err := splitForm("a\n", "\n", 3); err == nil {
		t.Error("missing values accepted")
	}
}
