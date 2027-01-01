package main

import (
	"encoding/base64"
	"fmt"
	"os"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

// Config holds all runtime configuration loaded from environment variables.
type Config struct {
	AppID            int64
	InstallationID   int64
	PrivateKey       []byte // decoded PEM bytes
	Org              string
	Repo             string
	TeamSlug         string
	ExcludeLabel     string
	ExcludeReviewers []string
}

// LoadConfig reads configuration from environment variables and validates required fields.
func LoadConfig() (*Config, error) {
	appIDStr := os.Getenv("GITHUB_APP_ID")
	if appIDStr == "" {
		return nil, fmt.Errorf("GITHUB_APP_ID is required")
	}
	appID, err := strconv.ParseInt(appIDStr, 10, 64)
	if err != nil {
		return nil, fmt.Errorf("invalid GITHUB_APP_ID: %w", err)
	}

	installIDStr := os.Getenv("GITHUB_APP_INSTALLATION_ID")
	if installIDStr == "" {
		return nil, fmt.Errorf("GITHUB_APP_INSTALLATION_ID is required")
	}
	installID, err := strconv.ParseInt(installIDStr, 10, 64)
	if err != nil {
		return nil, fmt.Errorf("invalid GITHUB_APP_INSTALLATION_ID: %w", err)
	}

	privateKeyB64 := os.Getenv("GITHUB_APP_PRIVATE_KEY")
	if privateKeyB64 == "" {
		return nil, fmt.Errorf("GITHUB_APP_PRIVATE_KEY is required")
	}
	privateKey, err := base64.StdEncoding.DecodeString(privateKeyB64)
	if err != nil {
		return nil, fmt.Errorf("GITHUB_APP_PRIVATE_KEY must be base64-encoded: %w", err)
	}

	// GITHUB_REPOSITORY is set automatically by GitHub Actions as "owner/repo".
	repoFull := os.Getenv("GITHUB_REPOSITORY")
	if repoFull == "" {
		return nil, fmt.Errorf("GITHUB_REPOSITORY is required (set automatically by GitHub Actions)")
	}
	parts := strings.SplitN(repoFull, "/", 2)
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return nil, fmt.Errorf("invalid GITHUB_REPOSITORY %q: expected \"owner/repo\" format", repoFull)
	}
	// GITHUB_ORG overrides the org derived from GITHUB_REPOSITORY if set.
	org := os.Getenv("GITHUB_ORG")
	if org == "" {
		org = parts[0]
	}
	repo := parts[1]

	teamSlug := os.Getenv("GITHUB_TEAM_SLUG")
	if teamSlug == "" {
		teamSlug = "developers"
	}

	excludeLabel := os.Getenv("EXCLUDE_LABEL")
	if excludeLabel == "" {
		excludeLabel = "skip-dependassign"
	}

	var excludeReviewers []string
	if raw := os.Getenv("EXCLUDE_REVIEWERS"); raw != "" {
		for _, part := range strings.Split(raw, ",") {
			if login := strings.TrimSpace(part); login != "" {
				excludeReviewers = append(excludeReviewers, login)
			}
		}
	}

	return &Config{
		AppID:            appID,
		InstallationID:   installID,
		PrivateKey:       privateKey,
		Org:              org,
		Repo:             repo,
		TeamSlug:         teamSlug,
		ExcludeLabel:     excludeLabel,
		ExcludeReviewers: excludeReviewers,
	}, nil
}

// RepoOverride is the schema for .github/dependassign.yml or .github/dependassign.yaml in a target repo.
// Exactly one of Team or Reviewers should be set; if both are set, Reviewers takes precedence.
// If neither is set the global default team is used.
type RepoOverride struct {
	Team      string   `yaml:"team"`
	Reviewers []string `yaml:"reviewers"`
}

// ParseOverrideYAML parses the contents of a .github/dependassign.yml or .github/dependassign.yaml file.
// Returns nil (no error) when the file is empty or contains no usable configuration,
// signalling that the global default should be used.
func ParseOverrideYAML(data []byte) (*RepoOverride, error) {
	if len(strings.TrimSpace(string(data))) == 0 {
		return nil, nil
	}
	var override RepoOverride
	if err := yaml.Unmarshal(data, &override); err != nil {
		return nil, fmt.Errorf("invalid dependassign config: %w", err)
	}
	// Treat an override with no usable fields the same as an absent file.
	if override.Team == "" && len(override.Reviewers) == 0 {
		return nil, nil
	}
	return &override, nil
}
