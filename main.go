package main

import (
	"context"
	"fmt"
	"log"
	"os"

	"github.com/google/go-github/v88/github"
)

func main() {
	if err := run(); err != nil {
		fmt.Printf("::error::%v\n", err)
		os.Exit(1)
	}
}

func run() error {
	cfg, err := LoadConfig()
	if err != nil {
		return fmt.Errorf("loading config: %w", err)
	}

	ctx := context.Background()

	client, err := NewGitHubClient(cfg.AppID, cfg.InstallationID, cfg.PrivateKey)
	if err != nil {
		return fmt.Errorf("creating GitHub client: %w", err)
	}

	assigned, err := processRepo(ctx, client, cfg, cfg.Repo)
	if err != nil {
		return err
	}
	log.Printf("Done. Assigned reviewers to %d PR(s) in %s/%s.", assigned, cfg.Org, cfg.Repo)
	return nil
}

func loadMembers(ctx context.Context, client *github.Client, cfg *Config, override *RepoOverride) ([]*github.User, error) {
	var members []*github.User
	var err error
	if override != nil && override.Team != "" {
		members, err = FetchTeamMembers(ctx, client, cfg.Org, override.Team)
		if err != nil {
			fmt.Printf("::warning::repo=%s: could not fetch override team %q, falling back to default: %v\n", cfg.Repo, override.Team, err)
		} else {
			log.Printf("Loaded %d members from %s/%s", len(members), cfg.Org, override.Team)
			return members, nil
		}
	}
	members, err = FetchTeamMembers(ctx, client, cfg.Org, cfg.TeamSlug)
	if err != nil {
		return nil, fmt.Errorf("fetching default team members (%s/%s): %w", cfg.Org, cfg.TeamSlug, err)
	}
	log.Printf("Loaded %d members from %s/%s", len(members), cfg.Org, cfg.TeamSlug)
	return members, nil
}

// processRepo handles a single repository: finds qualifying PRs, resolves the reviewer pool,
// and requests reviews. Returns the number of PRs that received a new review request.
func processRepo(ctx context.Context, client *github.Client, cfg *Config, repo string) (int, error) {
	// 1. Check for a per-repo override config.
	override, err := FetchRepoOverride(ctx, client, cfg.Org, repo)
	if err != nil {
		fmt.Printf("::warning::repo=%s: could not read override config, using default: %v\n", repo, err)
		override = nil
	}

	// 2. Determine which team to use for member lookup if a team override is specified.
	var teamMembers []*github.User
	if override == nil || len(override.Reviewers) == 0 {
		teamMembers, err = loadMembers(ctx, client, cfg, override)
		if err != nil {
			return 0, fmt.Errorf("loading team members: %w", err)
		}
	}

	// 3. Build the reviewer pool.
	pool, err := ResolveReviewers(override, teamMembers, cfg.ExcludeReviewers)
	if err != nil {
		return 0, fmt.Errorf("resolving reviewer pool: %w", err)
	}

	// 4. Fetch qualifying PRs.
	prs, err := FetchOpenDependabotPRs(ctx, client, cfg.Org, repo, cfg.ExcludeLabel)
	if err != nil {
		return 0, fmt.Errorf("fetching Dependabot PRs: %w", err)
	}
	if len(prs) == 0 {
		log.Printf("repo=%s: no unreviewed Dependabot PRs found", repo)
		return 0, nil
	}

	// 5. Assign a random reviewer to each qualifying PR.
	assigned := 0
	for _, pr := range prs {
		reviewer, err := PickRandom(pool)
		if err != nil {
			fmt.Printf("::warning::repo=%s pr=%d: %v\n", repo, *pr.Number, err)
			continue
		}
		if err := RequestReview(ctx, client, cfg.Org, repo, *pr.Number, reviewer); err != nil {
			fmt.Printf("::warning::repo=%s pr=%d: %v\n", repo, *pr.Number, err)
			continue
		}
		log.Printf("repo=%s pr=%d: requested review from %s (title: %q)", repo, *pr.Number, reviewer, *pr.Title)
		assigned++
	}
	return assigned, nil
}
