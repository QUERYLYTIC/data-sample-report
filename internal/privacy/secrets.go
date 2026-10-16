// Package privacy finds secrets (which keep a file out of the sample) and
// personal data (which is counted and listed for the owner, not changed).
package privacy

import (
	"math"
	"regexp"
	"sort"
	"strings"
)

type rule struct {
	name string
	// hint must appear in the line before the regexp runs (fast path).
	// Several hints are separated by "|"; any one is enough.
	hint string
	// fold makes the hint check case-insensitive.
	fold bool
	re   *regexp.Regexp
	// check, if set, must accept the first submatch (or whole match).
	check func(string) bool
}

var rules = []rule{
	{name: "AWS access key", hint: "AKIA|ASIA|AGPA|AIDA|AROA|ANPA|ANVA", re: regexp.MustCompile(`\b(?:AKIA|ASIA|AGPA|AIDA|AROA|ANPA|ANVA)[0-9A-Z]{16}\b`)},
	{name: "AWS secret key", hint: "aws", fold: true, re: regexp.MustCompile(`(?i)aws.{0,20}(?:secret|private).{0,20}[=:]\s*["']?([A-Za-z0-9/+=]{40})\b`), check: entropic},
	{name: "GitHub token", hint: "gh", re: regexp.MustCompile(`\bgh[pousr]_[A-Za-z0-9]{36,}\b`)},
	{name: "GitHub token", hint: "github_pat_", re: regexp.MustCompile(`\bgithub_pat_[A-Za-z0-9_]{60,}\b`)},
	{name: "GitLab token", hint: "glpat-", re: regexp.MustCompile(`\bglpat-[A-Za-z0-9_-]{20,}\b`)},
	{name: "Slack token", hint: "xox", re: regexp.MustCompile(`\bxox[baprs]-[A-Za-z0-9-]{10,}\b`)},
	{name: "Slack webhook", hint: "hooks.slack.com", re: regexp.MustCompile(`hooks\.slack\.com/services/T[A-Z0-9]+/B[A-Z0-9]+/[A-Za-z0-9]+`)},
	{name: "Stripe live key", hint: "_live_", re: regexp.MustCompile(`\b(?:sk|rk)_live_[A-Za-z0-9]{20,}\b`)},
	{name: "Google API key", hint: "AIza", re: regexp.MustCompile(`\bAIza[0-9A-Za-z_-]{35}\b`)},
	{name: "Google OAuth secret", hint: "GOCSPX-", re: regexp.MustCompile(`GOCSPX-[A-Za-z0-9_-]{28}`)},
	{name: "Private key", hint: "PRIVATE KEY", re: regexp.MustCompile(`-----BEGIN (?:RSA |EC |DSA |OPENSSH |PGP |ENCRYPTED )?PRIVATE KEY(?: BLOCK)?-----`)},
	{name: "JSON web token", hint: "eyJ", re: regexp.MustCompile(`\beyJ[A-Za-z0-9_-]{10,}\.eyJ[A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]{20,}`)},
	{name: "Anthropic API key", hint: "sk-ant-", re: regexp.MustCompile(`\bsk-ant-[A-Za-z0-9_-]{32,}`)},
	{name: "OpenAI API key", hint: "sk-", re: regexp.MustCompile(`\bsk-(?:proj-|svcacct-)?[A-Za-z0-9_-]{40,}`), check: entropic},
	{name: "SendGrid key", hint: "SG.", re: regexp.MustCompile(`\bSG\.[A-Za-z0-9_-]{22}\.[A-Za-z0-9_-]{43}\b`)},
	{name: "npm token", hint: "npm_", re: regexp.MustCompile(`\bnpm_[A-Za-z0-9]{36}\b`)},
	{name: "PyPI token", hint: "pypi-", re: regexp.MustCompile(`pypi-AgEIcHlwaS5vcmc[A-Za-z0-9_-]{50,}`)},
	{name: "Azure storage key", hint: "AccountKey=", re: regexp.MustCompile(`AccountKey=[A-Za-z0-9+/=]{80,}`)},
	{name: "Database URL with password", hint: "://", re: regexp.MustCompile(`\b(?:postgres(?:ql)?|mysql|mariadb|mongodb(?:\+srv)?|redis|rediss|amqps?|mssql|sqlserver)://[^\s:/@"']+:([^\s@/"']{3,})@`), check: notPlaceholder},
	{name: "Password or secret in config", hint: "", re: regexp.MustCompile(`(?i)\b[a-z0-9_.-]*(?:password|passwd|pwd|secret|api[_-]?key|apikey|access[_-]?token|auth[_-]?token|client[_-]?secret|private[_-]?key|secret[_-]?key)\b["']?\s*[:=]>?\s*["']([^"'\s]{8,})["']`), check: secretValue},
}

var keywords = []string{"pass", "pwd", "secret", "key", "token"}

// ScanLine returns the names of the secret rules the line matches.
func ScanLine(line string) []string {
	var hits []string
	var lower string
	for i := range rules {
		r := &rules[i]
		if r.hint == "" {
			if !strings.ContainsAny(line, "=:") {
				continue
			}
			if lower == "" {
				lower = strings.ToLower(line)
			}
			found := false
			for _, k := range keywords {
				if strings.Contains(lower, k) {
					found = true
					break
				}
			}
			if !found {
				continue
			}
		} else if r.fold {
			if lower == "" {
				lower = strings.ToLower(line)
			}
			if !strings.Contains(lower, r.hint) {
				continue
			}
		} else if !containsAny(line, r.hint) {
			continue
		}
		for _, m := range r.re.FindAllStringSubmatch(line, -1) {
			v := m[0]
			if len(m) > 1 && m[1] != "" {
				v = m[1]
			}
			if r.check == nil || r.check(v) {
				hits = append(hits, r.name)
				break
			}
		}
	}
	return hits
}

func containsAny(line, hints string) bool {
	for _, h := range strings.Split(hints, "|") {
		if strings.Contains(line, h) {
			return true
		}
	}
	return false
}

// Merge adds rule names to a sorted unique list.
func Merge(list []string, add ...string) []string {
	set := map[string]bool{}
	for _, s := range list {
		set[s] = true
	}
	for _, s := range add {
		set[s] = true
	}
	out := make([]string, 0, len(set))
	for s := range set {
		out = append(out, s)
	}
	sort.Strings(out)
	return out
}

var placeholderWords = []string{
	"example", "changeme", "change_me", "your", "xxx", "***", "placeholder", "dummy", "sample", "secret",
	"password", "passwd", "redacted", "todo", "fixme", "test", "<", ">", "${", "{{", "%(", "process.env",
	"os.environ", "getenv", "env(", "env[", "config.", "settings.", "none", "null", "undefined", "localhost",
	"user", "admin", "root", "pass", "1234", "abcd", "qwerty", "foo", "bar",
}

func notPlaceholder(v string) bool {
	lv := strings.ToLower(v)
	for _, w := range placeholderWords {
		if strings.Contains(lv, w) {
			return false
		}
	}
	if strings.HasPrefix(v, "$") || strings.HasPrefix(v, "%") {
		return false
	}
	return !allSame(v)
}

func secretValue(v string) bool { return notPlaceholder(v) && entropy(v) >= 3.0 && hasMix(v) }

func entropic(v string) bool { return entropy(v) >= 3.5 }

func hasMix(v string) bool {
	var letter, digit bool
	for _, r := range v {
		switch {
		case r >= '0' && r <= '9':
			digit = true
		case (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z'):
			letter = true
		}
	}
	return letter && (digit || len(v) >= 16)
}

func allSame(v string) bool {
	for i := 1; i < len(v); i++ {
		if v[i] != v[0] {
			return false
		}
	}
	return true
}

// entropy is the Shannon entropy of s in bits per character.
func entropy(s string) float64 {
	if s == "" {
		return 0
	}
	counts := map[rune]int{}
	n := 0
	for _, r := range s {
		counts[r]++
		n++
	}
	e := 0.0
	for _, c := range counts {
		p := float64(c) / float64(n)
		e -= p * math.Log2(p)
	}
	return e
}
