package repository

import (
	"strings"
	"testing"
)

func TestParseGitHubURLValid(t *testing.T) {
	cases := map[string]string{
		"https://github.com/owner/repo":           "https://github.com/owner/repo",
		"https://github.com/owner/repo/":          "https://github.com/owner/repo",
		"https://github.com/owner/repo.git":       "https://github.com/owner/repo",
		"https://www.github.com/owner/repo":       "https://github.com/owner/repo",
		"https://GitHub.com/owner/repo":           "https://github.com/owner/repo",
		"https://github.com/owner-name/repo.name": "https://github.com/owner-name/repo.name",
	}
	for raw, expected := range cases {
		parsed, err := ParseGitHubURL(raw)
		if err != nil {
			t.Fatalf("ParseGitHubURL(%q): %v", raw, err)
		}
		if parsed.CanonicalURL != expected {
			t.Fatalf("ParseGitHubURL(%q) = %q, want %q", raw, parsed.CanonicalURL, expected)
		}
	}
}

func TestParseGitHubURLRejects(t *testing.T) {
	cases := []string{
		"",
		"http://github.com/owner/repo",
		"git@github.com:owner/repo.git",
		"ssh://git@github.com/owner/repo",
		"https://github.com.evil.example/owner/repo",
		"https://user:pass@github.com/owner/repo",
		"https://github.com:8443/owner/repo",
		"https://github.com/owner/repo?x=1",
		"https://github.com/owner/repo#readme",
		"https://github.com/owner",
		"https://github.com/owner/repo/extra",
		"https://github.com/owner/../repo",
		"https://github.com/owner/%2e%2e/repo",
		"https://github.com/-owner/repo",
		"https://github.com/owner/re po",
		"https://github.com/owner/repo%00",
		"https://github.com/owner/repo\nx",
		"not a url",
		strings.Repeat("a", 301),
	}
	for _, raw := range cases {
		if _, err := ParseGitHubURL(raw); err == nil {
			t.Fatalf("expected rejection for %q", raw)
		}
	}
}
