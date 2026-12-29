package account

import "testing"

func TestName(t *testing.T) {
	upn := func() string { return "Jane.Doe@example.edu" }
	none := func() string { return "" }
	for _, c := range []struct {
		full string
		upn  func() string
		want string
	}{
		{"jane", none, "jane"},
		{"jane@example.edu", none, "jane"}, // Linux, sssd with full names
		{`CORP\JaneD`, upn, "janed"},
		{`AzureAD\JaneDoe`, upn, "jane.doe"},
		{`AzureAD\JaneDoe`, none, "janedoe"},
	} {
		if got := name(c.full, c.upn); got != c.want {
			t.Errorf("%s: %q, want %q", c.full, got, c.want)
		}
	}
	if Name() == "" {
		t.Error("no name for the signed-in user")
	}
}
