package privacy

import "testing"

func TestScanPII(t *testing.T) {
	c := map[string]int{}
	for _, l := range []string{
		"mail jane.doe@example.org now",
		"call +1 415 555 0100 or (212) 555-0199",
		"card 4111 1111 1111 1111",
		"server 8.8.8.8 and 10.0.0.1",
		"ssn 123-45-6789",
		"score 3.3333333333333335 and id 1700000000000",
		"version 1.2.3.4 build",
	} {
		ScanPII(l, c)
	}
	want := map[string]int{PIIEmail: 1, PIIPhone: 2, PIICard: 1, PIIIP: 1, PIISSN: 1} // "1.2.3.4" alone is too short to count
	for k, v := range want {
		if c[k] != v {
			t.Errorf("%s: got %d, want %d (all %v)", k, c[k], v, c)
		}
	}
}
