package awsconf

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func use(t *testing.T, credentials, config string) (cred, conf string) {
	t.Helper()
	dir := t.TempDir()
	cred, conf = filepath.Join(dir, ".aws", "credentials"), filepath.Join(dir, ".aws", "config")
	t.Setenv("AWS_SHARED_CREDENTIALS_FILE", cred)
	t.Setenv("AWS_CONFIG_FILE", conf)
	for f, text := range map[string]string{cred: credentials, conf: config} {
		if text == "" {
			continue
		}
		if err := os.MkdirAll(filepath.Dir(f), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(f, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return cred, conf
}

const twoKeys = "aws_access_key_id = AK\naws_secret_access_key=SK/+x=\n"

func TestProfiles(t *testing.T) {
	use(t, "\ufeff# comment\n[default]\n"+twoKeys+"\n[ s3-onprem ]\r\n"+twoKeys+"[half]\naws_access_key_id = AK\n[far]\n"+twoKeys,
		"[default]\nregion = us-west-2 # near\n[profile s3-onprem]\nendpoint_url = https://s3.example.edu\ns3 =\n  addressing_style = virtual\n  endpoint_url = no\nregion = x\n"+
			"[profile sso]\nsso_start_url = https://x\n[profile inconf]\n"+twoKeys+
			"[profile far]\nservices = lab\nendpoint_url = https://other\n[services lab]\ns3 =\n  endpoint_url = https://lab.example.edu:8443\n")
	got, err := Profiles()
	want := []Profile{
		{Name: "default", Region: "us-west-2"},
		{Name: "s3-onprem", Region: "x", Endpoint: "https://s3.example.edu", Style: "virtual"},
		{Name: "far", Endpoint: "https://lab.example.edu:8443"},
		{Name: "inconf"},
	}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("%+v, %v", got, err)
	}
	if h := want[2].Host() + " " + want[0].Where(); h != "lab.example.edu Amazon AWS" {
		t.Error(h)
	}
	if _, err := Find("half"); err == nil {
		t.Error("a profile without a secret key")
	}
	use(t, "", "")
	if got, err := Profiles(); err != nil || got != nil {
		t.Errorf("without files: %v, %v", got, err)
	}
}

func TestWrite(t *testing.T) {
	const oldCred, oldConf = "[default]\r\nkeep = 1\r\n[s3-onprem]\r\nold = 1\r\n[last]\r\nkeep = 2", "[profile s3-onprem-2]\nkeep = 1\n\n[profile  s3-onprem]\nold = 1\ns3 =\n  old = 2\n"
	cred, conf := use(t, oldCred, oldConf)
	p := Profile{Name: Local, Region: "us-east-1", Endpoint: "https://s3.example.edu", Style: "path"}
	for range 2 { // again changes nothing
		if err := Write(p, "AK", "SK"); err != nil {
			t.Fatal(err)
		}
	}
	b, _ := os.ReadFile(cred)
	if want := "[default]\r\nkeep = 1\r\n[last]\r\nkeep = 2\r\n\r\n[s3-onprem]\r\naws_access_key_id = AK\r\naws_secret_access_key = SK\r\n"; string(b) != want {
		t.Errorf("credentials: %q", b)
	}
	b, _ = os.ReadFile(conf)
	if s := string(b); !strings.HasPrefix(s, "[profile s3-onprem-2]\nkeep = 1\n\n[profile s3-onprem]\nregion = us-east-1\nendpoint_url = https://s3.example.edu\n") || strings.Contains(s, "old") {
		t.Errorf("config: %q", s)
	}
	if got, err := Find(Local); err != nil || got != p {
		t.Errorf("read back: %+v, %v", got, err)
	}
	for f, old := range map[string]string{cred: oldCred, conf: oldConf} {
		kept := false
		all, _ := filepath.Glob(f + ".drivethru-backup-*")
		for _, n := range all {
			b, _ := os.ReadFile(n)
			kept = kept || string(b) == old
		}
		if !kept {
			t.Errorf("no backup of %s", f)
		}
	}
	// A new installation, at Amazon.
	cred, conf = use(t, "", "")
	if err := Write(Profile{Name: Cloud, Region: "us-west-2"}, "AK", "SK"); err != nil {
		t.Fatal(err)
	}
	if got, err := Find(Cloud); err != nil || got != (Profile{Name: Cloud, Region: "us-west-2"}) {
		t.Errorf("%+v, %v", got, err)
	}
	for _, c := range []struct{ name, region, endpoint, access, secret string }{
		{"a]\n[b", "r", "", "A", "S"}, {"", "r", "", "A", "S"}, {"n", "r\nx = 1", "", "A", "S"}, {"n", "r", "", "A\nx", "S"}, {"n", "r", "", "A", ""},
		{"n", "r", "", "A", "S S"}, {"n", "r", "ftp://x", "A", "S"}, {"n", "r", "https://x y", "A", "S"},
	} {
		if Write(Profile{Name: c.name, Region: c.region, Endpoint: c.endpoint}, c.access, c.secret) == nil {
			t.Errorf("accepted %+v", c)
		}
	}
}

func TestCleanEndpoint(t *testing.T) {
	for in, want := range map[string]string{" s3.example.edu/ ": "https://s3.example.edu", "http://localhost:9000": "http://localhost:9000", "": "", "https://": "", "a b": "", "https://u:p@x": "", "https://x?y=1": ""} {
		if got, err := CleanEndpoint(in); got != want || (err == nil) != (want != "") {
			t.Errorf("%q: %q, %v", in, got, err)
		}
	}
}

// TestSignInProfiles: which profiles without access keys are offered, and
// which profile "aws sso login" needs.
func TestSignInProfiles(t *testing.T) {
	const sso = "sso_account_id = 123456789012\nsso_role_name = Lab\n"
	use(t, "[keys]\n"+twoKeys+"[role-in-cred]\nrole_arn = arn:aws:iam::1:role/x\nsource_profile = keys\n",
		"[profile work]\nsso_session = corp\n"+sso+"region = us-west-2\n"+
			"[sso-session corp]\nsso_start_url = https://example.awsapps.com/start\nsso_region = us-east-1\n"+
			"[profile legacy]\nsso_start_url = https://example.awsapps.com/start\nsso_region = us-east-1\n"+sso+
			"[profile admin]\nrole_arn = arn:aws:iam::2:role/admin\nsource_profile = work\nregion = eu-west-1\n"+
			"[profile chain]\nrole_arn = arn:aws:iam::3:role/y\nsource_profile = admin\n"+
			// Not offered:
			"[profile no-session]\nsso_session = gone\n"+sso+
			"[profile half-session]\nsso_session = half\n"+sso+"[sso-session half]\nsso_region = us-east-1\n"+
			"[profile no-role]\nsso_session = corp\nsso_account_id = 1\n"+
			"[profile mfa]\nrole_arn = arn:aws:iam::4:role/z\nsource_profile = keys\nmfa_serial = arn:aws:iam::4:mfa/me\n"+
			"[profile program]\ncredential_process = /usr/bin/something\n"+
			"[profile program-role]\nrole_arn = arn:aws:iam::5:role/z\nsource_profile = program\n"+
			"[profile ec2]\nrole_arn = arn:aws:iam::6:role/z\ncredential_source = Ec2InstanceMetadata\n"+
			"[profile web]\nrole_arn = arn:aws:iam::7:role/z\nweb_identity_token_file = /tmp/token\n"+
			"[profile self]\nrole_arn = arn:aws:iam::8:role/z\nsource_profile = self\n"+
			"[profile loop-a]\nrole_arn = arn:aws:iam::9:role/z\nsource_profile = loop-b\n"+
			"[profile loop-b]\nrole_arn = arn:aws:iam::9:role/z\nsource_profile = loop-a\n"+
			"[profile no-arn]\nsource_profile = keys\n"+
			"[profile nowhere]\nrole_arn = arn:aws:iam::9:role/z\nsource_profile = missing\n"+
			"[profile empty]\nregion = us-east-1\n")
	got, err := Profiles()
	want := []Profile{
		{Name: "keys"},
		{Name: "role-in-cred"},
		{Name: "work", Region: "us-west-2", Login: "work"},
		{Name: "legacy", Login: "legacy"},
		{Name: "admin", Region: "eu-west-1", Login: "work"},
		{Name: "chain", Login: "work"},
	}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("%+v, %v", got, err)
	}
	if _, err := Find("program"); err == nil || !strings.Contains(err.Error(), "no profile program that DriveThru can use") {
		t.Error(err)
	}
}
