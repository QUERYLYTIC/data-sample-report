package privacy

import (
	"net"
	"regexp"
	"strings"
)

// Personal data kinds counted in the sample. Nothing is changed; the counts
// are listed so the owner can check those files before sending.
const (
	PIIEmail = "email"
	PIIPhone = "phone"
	PIICard  = "card_number"
	PIIIP    = "public_ip"
	PIISSN   = "us_ssn_like"
	PIIGPS   = "gps_location"
)

var (
	emailRe = regexp.MustCompile(`\b[A-Za-z0-9._%+-]+@[A-Za-z0-9-]+(?:\.[A-Za-z0-9-]+)*\.[A-Za-z]{2,}\b`)
	phoneRe = regexp.MustCompile(`(?:\+\d{1,3}[\s.-]?)?\(?\b\d{3}\)?[\s.-]\d{3}[\s.-]\d{4}\b|\+\d{1,3}[\s.-]?\d{2,5}[\s.-]?\d{3,5}[\s.-]?\d{3,5}\b`)
	cardRe  = regexp.MustCompile(`\b(?:\d[ -]?){12,18}\d\b`)
	ipRe    = regexp.MustCompile(`\b(?:(?:25[0-5]|2[0-4]\d|1\d\d|[1-9]?\d)\.){3}(?:25[0-5]|2[0-4]\d|1\d\d|[1-9]?\d)\b`)
	ssnRe   = regexp.MustCompile(`\b\d{3}-\d{2}-\d{4}\b`)
)

// ScanPII adds the personal data found in one line to counts.
func ScanPII(line string, counts map[string]int) {
	if strings.IndexByte(line, '@') >= 0 {
		for _, m := range emailRe.FindAllString(line, -1) {
			if !strings.HasSuffix(strings.ToLower(m), ".png") && !strings.HasSuffix(strings.ToLower(m), ".jpg") {
				counts[PIIEmail]++
			}
		}
	}
	if !hasDigits(line, 7) {
		return
	}
	for _, loc := range cardRe.FindAllStringIndex(line, -1) {
		m := line[loc[0]:loc[1]]
		// Card numbers start with 3 to 6, pass the Luhn check and are not
		// part of a decimal number.
		if loc[0] > 0 && line[loc[0]-1] == '.' || loc[1] < len(line) && line[loc[1]] == '.' {
			continue
		}
		if m[0] >= '3' && m[0] <= '6' && luhn(m) {
			counts[PIICard]++
		}
	}
	if n := len(phoneRe.FindAllString(line, -1)); n > 0 {
		counts[PIIPhone] += n
	}
	for _, m := range ipRe.FindAllString(line, -1) {
		if ip := net.ParseIP(m); ip != nil && !ip.IsPrivate() && !ip.IsLoopback() && !ip.IsUnspecified() && !ip.IsLinkLocalUnicast() && !ip.IsMulticast() && ip.To4()[0] != 255 {
			counts[PIIIP]++
		}
	}
	if n := len(ssnRe.FindAllString(line, -1)); n > 0 {
		counts[PIISSN] += n
	}
}

func hasDigits(s string, n int) bool {
	c := 0
	for i := 0; i < len(s); i++ {
		if s[i] >= '0' && s[i] <= '9' {
			c++
			if c >= n {
				return true
			}
		}
	}
	return false
}

// luhn checks a card-number candidate, ignoring spaces and dashes.
func luhn(s string) bool {
	var digits []int
	for _, r := range s {
		if r >= '0' && r <= '9' {
			digits = append(digits, int(r-'0'))
		}
	}
	if len(digits) < 13 || len(digits) > 19 {
		return false
	}
	same := true
	for _, d := range digits[1:] {
		if d != digits[0] {
			same = false
			break
		}
	}
	if same {
		return false
	}
	sum := 0
	for i := len(digits) - 1; i >= 0; i-- {
		d := digits[i]
		if (len(digits)-1-i)%2 == 1 {
			d *= 2
			if d > 9 {
				d -= 9
			}
		}
		sum += d
	}
	return sum%10 == 0
}
