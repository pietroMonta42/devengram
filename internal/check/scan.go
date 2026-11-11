package check

import (
	"regexp"
	"strings"
)

// Scan results never block anything: a hit is a warning (DESIGN.md §13).

type secretRule struct {
	kind string
	re   *regexp.Regexp
}

var secretRules = []secretRule{
	{"AWS access key", regexp.MustCompile(`\bAKIA[0-9A-Z]{16}\b`)},
	{"private key", regexp.MustCompile(`-----BEGIN [A-Z ]*PRIVATE KEY-----`)},
	{"GitHub token", regexp.MustCompile(`\b(?:gh[pousr]_[A-Za-z0-9]{30,}|github_pat_[A-Za-z0-9_]{30,})\b`)},
	{"Slack token", regexp.MustCompile(`\bxox[baprs]-[A-Za-z0-9-]{10,}`)},
	{"API key (sk-)", regexp.MustCompile(`\bsk-[A-Za-z0-9_-]{20,}`)},
	{"JWT", regexp.MustCompile(`\beyJ[A-Za-z0-9_-]{10,}\.eyJ[A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]{10,}`)},
	{"credentials in URL", regexp.MustCompile(`\b[a-z][a-z0-9+.-]*://[^/\s:@<>$]+:[^/\s:@<>$]{3,}@`)},
	{"hard-coded secret", regexp.MustCompile(`(?i)\b(?:password|passwd|secret|api[_-]?key|access[_-]?token|auth[_-]?token)\b["']?\s*[:=]\s*["']?([^\s"'<>$,;|)]{8,})`)},
}

var placeholder = regexp.MustCompile(`(?i)^(x{3,}|\*{3,}|\.{3,}|your|change|example|sample|dummy|fake|test|todo|null|none|redacted|secret|password|\$|\{|%|env\.|process\.|os\.|config|settings|get|read)|<|>|\.\.\.`)

// SecretsIn returns the kinds of secret found on a line, with the match shortened so a report
// does not repeat the secret itself.
func SecretsIn(line string) []string {
	var out []string
	for _, r := range secretRules {
		m := r.re.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		val := m[0]
		if len(m) > 1 {
			if placeholder.MatchString(m[1]) {
				continue
			}
			val = m[1]
		}
		out = append(out, r.kind+" ("+shorten(val)+")")
	}
	return out
}

func shorten(s string) string {
	if len(s) <= 6 {
		return "…"
	}
	return s[:4] + "…"
}

var machinePaths = []*regexp.Regexp{
	regexp.MustCompile(`(?i)\b[A-Z]:[\\/]+Users[\\/]+[^\\/\s` + "`" + `]+`),
	regexp.MustCompile(`(?:^|[\s("'` + "`" + `=])/home/[A-Za-z_][\w.-]*/`),
	regexp.MustCompile(`(?:^|[\s("'` + "`" + `=])/Users/[A-Za-z_][\w.-]*/`),
}

// MachinePathIn reports a user-specific absolute path such as C:\Users\name or /home/name/.
func MachinePathIn(line string) string {
	for _, re := range machinePaths {
		if m := re.FindString(line); m != "" {
			return strings.TrimLeft(m, " \t(\"'`=")
		}
	}
	return ""
}
