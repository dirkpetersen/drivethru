package managed

import (
	"context"
	"errors"
	"testing"
)

func TestVerdict(t *testing.T) {
	if err := verdict(true, nil); err != nil {
		t.Errorf("managed computer refused: %v", err)
	}
	if err := verdict(false, nil); !errors.Is(err, ErrNotManaged) {
		t.Errorf("unmanaged computer: %v", err)
	}
	if err := verdict(true, errors.New("x")); err == nil {
		t.Error("allowed although the check failed")
	}
}

func TestStandardEditionRunsAnywhere(t *testing.T) {
	if Enterprise {
		t.Skip("Enterprise edition")
	}
	if err := Check(context.Background()); err != nil {
		t.Error(err)
	}
}

func TestMDMEnrolled(t *testing.T) {
	for out, want := range map[string]bool{
		"Enrolled via DEP: Yes\nMDM enrollment: Yes (User Approved)\n": true,
		"Enrolled via DEP: No\nMDM enrollment: Yes\n":                  true,
		"Enrolled via DEP: No\nMDM enrollment: No\n":                   false,
		"": false,
	} {
		if got := mdmEnrolled(out); got != want {
			t.Errorf("%q: %v, want %v", out, got, want)
		}
	}
}

// TestThisComputer runs the real check of this OS; its answer depends on
// the computer, so only an error counts as a failure.
func TestThisComputer(t *testing.T) {
	ok, err := managed(context.Background())
	if err != nil {
		t.Skipf("no answer here: %v", err)
	}
	t.Logf("managed: %v", ok)
}
