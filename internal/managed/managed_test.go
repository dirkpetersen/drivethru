package managed

import (
	"context"
	"errors"
	"runtime"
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

func TestFirstOf(t *testing.T) {
	yes := rule{"yes", func(context.Context) (bool, error) { return true, nil }}
	no := rule{"no", func(context.Context) (bool, error) { return false, nil }}
	bad := rule{"bad", func(context.Context) (bool, error) { return false, errors.New("x") }}
	for _, c := range []struct {
		rules []rule
		want  string
		err   bool
	}{
		{[]rule{no, yes}, "yes", false},
		{[]rule{bad, yes}, "yes", false},
		{[]rule{no, no}, "", false},
		{[]rule{bad, no}, "", true},
	} {
		if got, err := firstOf(context.Background(), c.rules); got != c.want || (err != nil) != c.err {
			t.Errorf("%q, %v; want %q", got, err, c.want)
		}
	}
}

func TestDefenderOrg(t *testing.T) {
	for out, want := range map[string]bool{
		"\"0f0e0d0c-1111-2222-3333-444455556666\"\n": true,
		"0f0e0d0c-1111-2222-3333-444455556666":       true,
		"\"unavailable\"\n":                          false,
		"\"\"\n":                                     false,
		"":                                           false,
	} {
		if got := defenderOrg(out); got != want {
			t.Errorf("%q: %v", out, got)
		}
	}
}

func TestPlatformSSO(t *testing.T) {
	const null = "Time: 2026-12-29 20:00:00 +0000\n\nDevice Configuration:\n (null)\n\nLogin Configuration:\n (null)\n\nUser Configuration:\n (null)\n"
	for out, want := range map[string]bool{
		"": false, null: false,
		"Device Configuration:\n {\n  \"extensionIdentifier\" : \"com.example\"\n}\n\nLogin Configuration:\n (null)\n": true,
	} {
		if got := platformSSO(out); got != want {
			t.Errorf("%q: %v", out, got)
		}
	}
}

func TestAgentRuns(t *testing.T) {
	const jamf, intune = "/library/application support/jamf/", "/library/intune/"
	for _, c := range []struct {
		ps, folder, program string
		want                bool
	}{
		{"/sbin/launchd\n/Library/Application Support/JAMF/Jamf.app/Contents/MacOS/JamfDaemon.app/Contents/MacOS/JamfDaemon\n", jamf, "jamf", true},
		{"/Library/Intune/Microsoft Intune Agent.app/Contents/MacOS/IntuneMdmDaemon\n", intune, "intunemdm", true},
		{"/Users/me/Library/Intune/IntuneMdmDaemon\n/Users/me/JamfDaemon\n", intune, "intunemdm", false},
		{"/Users/me/JamfDaemon\n", jamf, "jamf", false},
		{"", jamf, "jamf", false},
	} {
		if got := agentRuns(c.ps, c.folder, c.program); got != c.want {
			t.Errorf("%q: %v", c.ps, got)
		}
	}
}

func TestLocalUser(t *testing.T) {
	const passwd = "root:x:0:0:root:/root:/bin/bash\njane:x:1000:1000::/home/jane:/bin/bash\n"
	for uid, want := range map[int]bool{0: true, 1000: true, 100: false, 758201234: false} {
		if got := localUser(passwd, uid); got != want {
			t.Errorf("%d: %v", uid, got)
		}
	}
}

// TestThisComputer runs every real rule of this OS. The answers depend on the
// computer, so they are only logged.
func TestThisComputer(t *testing.T) {
	for _, r := range rules {
		ok, err := r.ok(context.Background())
		t.Logf("%s: %v %v", r.name, ok, err)
	}
	t.Logf("organization account: %v", OrgAccount(context.Background()))
	if runtime.GOOS == "darwin" {
		t.Logf("app-sso: %q", output(context.Background(), "/usr/bin/app-sso", "platform", "-s"))
	}
}
