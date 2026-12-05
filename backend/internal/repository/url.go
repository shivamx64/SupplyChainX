package repository

import (
	"fmt"
	"net/url"
	"regexp"
	"strings"
)

var (
	ownerPattern = regexp.MustCompile(`^[A-Za-z0-9](?:[A-Za-z0-9-]{0,37}[A-Za-z0-9])?$`)
	repoPattern  = regexp.MustCompile(`^[A-Za-z0-9._-]{1,100}$`)
)

type Parsed struct {
	Owner        string
	Name         string
	CanonicalURL string
}

// ParseGitHubURL accepts only public GitHub HTTPS repository URLs and returns
// a canonical form. It never passes the raw user string to git.
func ParseGitHubURL(raw string) (Parsed, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" || len(raw) > 300 {
		return Parsed{}, fmt.Errorf("repository URL is required and must be at most 300 characters")
	}
	for _, r := range raw {
		if r < 0x20 || r == 0x7f {
			return Parsed{}, fmt.Errorf("repository URL must not contain control characters")
		}
	}

	u, err := url.Parse(raw)
	if err != nil {
		return Parsed{}, fmt.Errorf("repository URL is invalid")
	}
	if !strings.EqualFold(u.Scheme, "https") {
		return Parsed{}, fmt.Errorf("only https:// GitHub URLs are supported")
	}
	if u.User != nil {
		return Parsed{}, fmt.Errorf("repository URL must not contain credentials")
	}
	if u.Port() != "" {
		return Parsed{}, fmt.Errorf("repository URL must not contain a port")
	}
	host := strings.ToLower(u.Hostname())
	if host != "github.com" && host != "www.github.com" {
		return Parsed{}, fmt.Errorf("only github.com repository URLs are supported")
	}
	if u.RawQuery != "" || u.Fragment != "" {
		return Parsed{}, fmt.Errorf("repository URL must not contain a query or fragment")
	}

	path := strings.TrimSuffix(u.Path, "/")
	if path == "" || !strings.HasPrefix(path, "/") {
		return Parsed{}, fmt.Errorf("repository URL must include an owner and repository name")
	}
	if strings.Contains(path, "\\") || strings.Contains(path, "//") {
		return Parsed{}, fmt.Errorf("repository URL path is invalid")
	}
	decoded, err := url.PathUnescape(path)
	if err != nil {
		return Parsed{}, fmt.Errorf("repository URL path is invalid")
	}
	if strings.Contains(decoded, "..") {
		return Parsed{}, fmt.Errorf("repository URL path must not contain traversal")
	}
	for _, r := range decoded {
		if r < 0x20 || r == 0x7f {
			return Parsed{}, fmt.Errorf("repository URL path contains control characters")
		}
	}

	parts := strings.Split(strings.TrimPrefix(decoded, "/"), "/")
	if len(parts) != 2 {
		return Parsed{}, fmt.Errorf("repository URL must be https://github.com/{owner}/{repo}")
	}
	owner, name := parts[0], strings.TrimSuffix(parts[1], ".git")
	if !ownerPattern.MatchString(owner) {
		return Parsed{}, fmt.Errorf("GitHub owner name is invalid")
	}
	if !repoPattern.MatchString(name) || name == "." || name == ".." {
		return Parsed{}, fmt.Errorf("GitHub repository name is invalid")
	}

	return Parsed{
		Owner:        owner,
		Name:         name,
		CanonicalURL: "https://github.com/" + owner + "/" + name,
	}, nil
}
