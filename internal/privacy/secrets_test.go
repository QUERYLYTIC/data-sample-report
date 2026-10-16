package privacy

import "testing"

func TestScanLine(t *testing.T) {
	// Fake keys are put together at run time so that secret scanners do not
	// mistake this file for one holding real keys.
	hits := []string{
		`aws_key = "` + "AKIA" + `IOSFODNN7EXAMPLE"`,
		`token: ` + "ghp" + `_aBcDeFgHiJkLmNoPqRsTuVwXyZ0123456789`,
		`-----BEGIN RSA PRIVATE KEY-----`,
		`STRIPE=` + "sk" + "_live_" + `51HxYzAbCdEfGhIjKlMnOpQr`,
		`url = "postgres://app:S3cr3tPa55@db.internal:5432/app"`,
		`DB_PASSWORD = "Xk92hfL0qPz7RtY3"`,
		`"client_secret": "a8F3kLm29QpZx7Vb"`,
		`key: ` + "AI" + `zaSyA1234567890abcdefghijklmnopqrstuv`,
		"xo" + `xb-123456789012-abcdefghijkl`,
	}
	misses := []string{
		`password = request.form["password"]`,
		`DB_PASSWORD = "changeme"`,
		`api_key = os.environ["API_KEY"]`,
		`url = "postgres://user:password@localhost/db"`,
		`password: "${DB_PASSWORD}"`,
		`const tokenRegex = /token/`,
		`hello world`,
		`"secret": "xxxxxxxxxxxx"`,
	}
	for _, l := range hits {
		if len(ScanLine(l)) == 0 {
			t.Errorf("missed: %s", l)
		}
	}
	for _, l := range misses {
		if h := ScanLine(l); len(h) > 0 {
			t.Errorf("false positive %v: %s", h, l)
		}
	}
}

func TestMerge(t *testing.T) {
	got := Merge([]string{"b", "a"}, "a", "c")
	if len(got) != 3 || got[0] != "a" || got[2] != "c" {
		t.Errorf("Merge = %v", got)
	}
}
