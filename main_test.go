package main

import (
	"encoding/base64"
	"slices"
	"testing"

	"github.com/google/go-github/v88/github"
)

// --- config.go ---

func TestLoadConfig_MissingRequiredFields(t *testing.T) {
	tests := []struct {
		name    string
		env     map[string]string
		wantErr string
	}{
		{
			name:    "missing APP_ID",
			env:     map[string]string{},
			wantErr: "GITHUB_APP_ID is required",
		},
		{
			name:    "invalid APP_ID",
			env:     map[string]string{"GITHUB_APP_ID": "notanumber"},
			wantErr: "invalid GITHUB_APP_ID",
		},
		{
			name:    "missing INSTALLATION_ID",
			env:     map[string]string{"GITHUB_APP_ID": "123"},
			wantErr: "GITHUB_APP_INSTALLATION_ID is required",
		},
		{
			name: "missing PRIVATE_KEY",
			env: map[string]string{
				"GITHUB_APP_ID":              "123",
				"GITHUB_APP_INSTALLATION_ID": "456",
			},
			wantErr: "GITHUB_APP_PRIVATE_KEY is required",
		},
		{
			name: "invalid base64 PRIVATE_KEY",
			env: map[string]string{
				"GITHUB_APP_ID":              "123",
				"GITHUB_APP_INSTALLATION_ID": "456",
				"GITHUB_APP_PRIVATE_KEY":     "!!!notbase64!!!",
			},
			wantErr: "GITHUB_APP_PRIVATE_KEY must be base64-encoded",
		},
		{
			name: "missing GITHUB_REPOSITORY",
			env: map[string]string{
				"GITHUB_APP_ID":              "123",
				"GITHUB_APP_INSTALLATION_ID": "456",
				"GITHUB_APP_PRIVATE_KEY":     base64.StdEncoding.EncodeToString([]byte("fake-key")),
			},
			wantErr: "GITHUB_REPOSITORY is required",
		},
		{
			name: "malformed GITHUB_REPOSITORY",
			env: map[string]string{
				"GITHUB_APP_ID":              "123",
				"GITHUB_APP_INSTALLATION_ID": "456",
				"GITHUB_APP_PRIVATE_KEY":     base64.StdEncoding.EncodeToString([]byte("fake-key")),
				"GITHUB_REPOSITORY":          "no-slash-here",
			},
			wantErr: "invalid GITHUB_REPOSITORY",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			clearEnv(t)
			for k, v := range tc.env {
				t.Setenv(k, v)
			}
			_, err := LoadConfig()
			if err == nil {
				t.Fatal("expected error, got nil")
			}
			if !containsString(err.Error(), tc.wantErr) {
				t.Errorf("expected error containing %q, got %q", tc.wantErr, err.Error())
			}
		})
	}
}

func TestLoadConfig_Defaults(t *testing.T) {
	clearEnv(t)
	t.Setenv("GITHUB_APP_ID", "1")
	t.Setenv("GITHUB_APP_INSTALLATION_ID", "2")
	t.Setenv("GITHUB_APP_PRIVATE_KEY", base64.StdEncoding.EncodeToString([]byte("pem")))
	t.Setenv("GITHUB_REPOSITORY", "example-org/my-repo")

	cfg, err := LoadConfig()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	// Org is derived from GITHUB_REPOSITORY when GITHUB_ORG is not set.
	if cfg.Org != "example-org" {
		t.Errorf("expected org example-org (from GITHUB_REPOSITORY), got %q", cfg.Org)
	}
	if cfg.Repo != "my-repo" {
		t.Errorf("expected repo my-repo, got %q", cfg.Repo)
	}
	if cfg.TeamSlug != "developers" {
		t.Errorf("expected default team developers, got %q", cfg.TeamSlug)
	}
	if cfg.ExcludeLabel != "skip-dependassign" {
		t.Errorf("expected default label skip-dependassign, got %q", cfg.ExcludeLabel)
	}
}

func TestLoadConfig_OrgOverride(t *testing.T) {
	clearEnv(t)
	t.Setenv("GITHUB_APP_ID", "1")
	t.Setenv("GITHUB_APP_INSTALLATION_ID", "2")
	t.Setenv("GITHUB_APP_PRIVATE_KEY", base64.StdEncoding.EncodeToString([]byte("pem")))
	t.Setenv("GITHUB_REPOSITORY", "example-org/my-repo")
	t.Setenv("GITHUB_ORG", "OtherOrg")

	cfg, err := LoadConfig()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cfg.Org != "OtherOrg" {
		t.Errorf("expected GITHUB_ORG override OtherOrg, got %q", cfg.Org)
	}
}

func TestLoadConfig_ExcludeReviewers(t *testing.T) {
	tests := []struct {
		name string
		raw  string
		want []string
	}{
		{
			name: "single value",
			raw:  "alice",
			want: []string{"alice"},
		},
		{
			name: "comma separated without spaces",
			raw:  "lily,elliot",
			want: []string{"lily", "elliot"},
		},
		{
			name: "values are trimmed",
			raw:  " lily , elliot ",
			want: []string{"lily", "elliot"},
		},
		{
			name: "empty entries are dropped",
			raw:  "lily,,elliot,",
			want: []string{"lily", "elliot"},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			clearEnv(t)
			t.Setenv("GITHUB_APP_ID", "1")
			t.Setenv("GITHUB_APP_INSTALLATION_ID", "2")
			t.Setenv("GITHUB_APP_PRIVATE_KEY", base64.StdEncoding.EncodeToString([]byte("pem")))
			t.Setenv("GITHUB_REPOSITORY", "example-org/my-repo")
			t.Setenv("EXCLUDE_REVIEWERS", tc.raw)

			cfg, err := LoadConfig()
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if len(cfg.ExcludeReviewers) != len(tc.want) {
				t.Fatalf("ExcludeReviewers: want %v, got %v", tc.want, cfg.ExcludeReviewers)
			}
			for i, login := range tc.want {
				if cfg.ExcludeReviewers[i] != login {
					t.Errorf("ExcludeReviewers[%d]: want %q, got %q", i, login, cfg.ExcludeReviewers[i])
				}
			}
		})
	}
}

// --- config.go: ParseOverrideYAML ---

func TestParseOverrideYAML(t *testing.T) {
	tests := []struct {
		name          string
		input         string
		wantNil       bool
		wantTeam      string
		wantReviewers []string
	}{
		{
			name:    "empty file returns nil",
			input:   "",
			wantNil: true,
		},
		{
			name:    "whitespace-only returns nil",
			input:   "   \n  ",
			wantNil: true,
		},
		{
			name:    "no usable fields returns nil",
			input:   "# just a comment\n",
			wantNil: true,
		},
		{
			name:     "team override",
			input:    "team: team-frontend\n",
			wantTeam: "team-frontend",
		},
		{
			name:          "reviewers override",
			input:         "reviewers:\n  - alice\n  - bob\n",
			wantReviewers: []string{"alice", "bob"},
		},
		{
			name:          "reviewers takes precedence when both set",
			input:         "team: team-frontend\nreviewers:\n  - carol\n",
			wantTeam:      "team-frontend",
			wantReviewers: []string{"carol"},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			override, err := ParseOverrideYAML([]byte(tc.input))
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if tc.wantNil {
				if override != nil {
					t.Errorf("expected nil, got %+v", override)
				}
				return
			}
			if override == nil {
				t.Fatal("expected non-nil override")
			}
			if override.Team != tc.wantTeam {
				t.Errorf("team: want %q, got %q", tc.wantTeam, override.Team)
			}
			if len(override.Reviewers) != len(tc.wantReviewers) {
				t.Errorf("reviewers length: want %d, got %d", len(tc.wantReviewers), len(override.Reviewers))
			}
			for i, r := range tc.wantReviewers {
				if override.Reviewers[i] != r {
					t.Errorf("reviewers[%d]: want %q, got %q", i, r, override.Reviewers[i])
				}
			}
		})
	}
}

// --- assign.go ---

func TestPickRandom(t *testing.T) {
	t.Run("empty pool returns error", func(t *testing.T) {
		_, err := PickRandom(nil)
		if err == nil {
			t.Fatal("expected error for empty pool")
		}
	})

	t.Run("single element always returned", func(t *testing.T) {
		got, err := PickRandom([]string{"alice"})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if got != "alice" {
			t.Errorf("expected alice, got %q", got)
		}
	})

	t.Run("result is always in the pool", func(t *testing.T) {
		pool := []string{"alice", "bob", "carol"}
		for range 50 {
			got, err := PickRandom(pool)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			found := slices.Contains(pool, got)
			if !found {
				t.Errorf("picked %q which is not in pool %v", got, pool)
			}
		}
	})
}

func TestResolveReviewers(t *testing.T) {
	makeUsers := func(logins ...string) []*github.User {
		users := make([]*github.User, len(logins))
		for i, l := range logins {
			users[i] = &github.User{Login: &l}
		}
		return users
	}

	t.Run("uses explicit reviewers when set", func(t *testing.T) {
		override := &RepoOverride{Reviewers: []string{"alice", "bob"}}
		pool, err := ResolveReviewers(override, makeUsers("carol"), []string{})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(pool) != 2 || pool[0] != "alice" || pool[1] != "bob" {
			t.Errorf("unexpected pool: %v", pool)
		}
	})

	t.Run("uses default members when override is nil", func(t *testing.T) {
		pool, err := ResolveReviewers(nil, makeUsers("alice", "bob"), []string{})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(pool) != 2 {
			t.Errorf("expected 2 members, got %d", len(pool))
		}
	})

	t.Run("returns error when pool is empty", func(t *testing.T) {
		_, err := ResolveReviewers(nil, nil, []string{})
		if err == nil {
			t.Fatal("expected error for empty pool")
		}
	})

	t.Run("team override uses pre-fetched members (team field alone)", func(t *testing.T) {
		// When override.Team is set and reviewers is empty, the caller is expected to
		// have already substituted the correct team members into defaultMembers.
		override := &RepoOverride{Team: "team-frontend"}
		pool, err := ResolveReviewers(override, makeUsers("dave", "eve"), nil)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(pool) != 2 {
			t.Errorf("expected 2 members, got %d: %v", len(pool), pool)
		}
	})
	t.Run("excludes specified reviewers from pool", func(t *testing.T) {
		pool, err := ResolveReviewers(nil, makeUsers("alice", "bob", "carol"), []string{"bob"})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		for _, u := range pool {
			if u == "bob" {
				t.Errorf("excluded user bob should not be in pool: %v", pool)
			}
		}
		if len(pool) != 2 {
			t.Errorf("expected 2 members after exclusion, got %d: %v", len(pool), pool)
		}
	})

	t.Run("returns error when all members are excluded", func(t *testing.T) {
		_, err := ResolveReviewers(nil, makeUsers("alice"), []string{"alice"})
		if err == nil {
			t.Fatal("expected error when entire pool is excluded")
		}
	})
}

// --- github.go: hasLabel (internal, tested via FetchOpenDependabotPRs indirectly) ---
// We test hasLabel directly since it's unexported but in the same package.

func TestHasLabel(t *testing.T) {
	name := func(s string) *string { return &s }
	tests := []struct {
		labels []*github.Label
		search string
		want   bool
	}{
		{labels: nil, search: "skip-dependassign", want: false},
		{labels: []*github.Label{{Name: name("skip-dependassign")}}, search: "skip-dependassign", want: true},
		{labels: []*github.Label{{Name: name("other-label")}}, search: "skip-dependassign", want: false},
		{labels: []*github.Label{{Name: name("a")}, {Name: name("skip-dependassign")}}, search: "skip-dependassign", want: true},
	}
	for _, tc := range tests {
		pr := &github.PullRequest{Labels: tc.labels}
		if got := hasLabel(pr, tc.search); got != tc.want {
			t.Errorf("hasLabel(%v, %q) = %v, want %v", tc.labels, tc.search, got, tc.want)
		}
	}
}

// --- helpers ---

// clearEnv unsets all env vars used by LoadConfig for the duration of the test.
func clearEnv(t *testing.T) {
	t.Helper()
	for _, key := range []string{
		"GITHUB_APP_ID", "GITHUB_APP_INSTALLATION_ID", "GITHUB_APP_PRIVATE_KEY",
		"GITHUB_REPOSITORY", "GITHUB_ORG", "GITHUB_TEAM_SLUG", "EXCLUDE_LABEL", "EXCLUDE_REVIEWERS",
	} {
		t.Setenv(key, "") // t.Setenv restores originals on cleanup
	}
}

func containsString(s, substr string) bool {
	return len(s) >= len(substr) && (s == substr || len(substr) == 0 ||
		func() bool {
			for i := range s {
				if i+len(substr) <= len(s) && s[i:i+len(substr)] == substr {
					return true
				}
			}
			return false
		}())
}
