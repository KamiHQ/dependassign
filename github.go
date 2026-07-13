package main

import (
	"context"
	"fmt"
	"net/http"

	"github.com/bradleyfalzon/ghinstallation/v2"
	"github.com/google/go-github/v88/github"
)

const dependabotLogin = "dependabot[bot]"

// NewGitHubClient creates an authenticated GitHub client using GitHub App credentials.
// privateKey must be the raw PEM bytes of the App's RSA private key.
func NewGitHubClient(appID, installationID int64, privateKey []byte) (*github.Client, error) {
	itr, err := ghinstallation.New(http.DefaultTransport, appID, installationID, privateKey)
	if err != nil {
		return nil, fmt.Errorf("creating GitHub App installation transport: %w", err)
	}
	return github.NewClient(github.WithHTTPClient(&http.Client{Transport: itr}))
}

// FetchTeamMembers returns all members of the given GitHub team.
func FetchTeamMembers(ctx context.Context, client *github.Client, org, teamSlug string) ([]*github.User, error) {
	var allMembers []*github.User
	opts := &github.TeamListTeamMembersOptions{
		ListOptions: github.ListOptions{PerPage: 100},
	}
	for {
		members, resp, err := client.Teams.ListTeamMembersBySlug(ctx, org, teamSlug, opts)
		if err != nil {
			return nil, fmt.Errorf("listing team members for %s/%s: %w", org, teamSlug, err)
		}
		allMembers = append(allMembers, members...)
		if resp.NextPage == 0 {
			break
		}
		opts.Page = resp.NextPage
	}
	return allMembers, nil
}

// FetchRepoOverride fetches and parses .github/dependassign.yml (or .yaml) from the given repo.
// Returns nil, nil if the file does not exist or contains no usable configuration.
func FetchRepoOverride(ctx context.Context, client *github.Client, owner, repo string) (*RepoOverride, error) {
	for _, path := range []string{".github/dependassign.yml", ".github/dependassign.yaml"} {
		fileContent, _, resp, err := client.Repositories.GetContents(ctx, owner, repo, path, nil)
		if err != nil {
			if resp != nil && resp.StatusCode == http.StatusNotFound {
				continue
			}
			return nil, fmt.Errorf("fetching %s from %s/%s: %w", path, owner, repo, err)
		}
		if fileContent == nil || fileContent.Content == nil {
			continue
		}
		// GetContent handles the base64-with-embedded-newlines encoding the API returns.
		rawStr, err := fileContent.GetContent()
		if err != nil {
			return nil, fmt.Errorf("decoding %s content from %s/%s: %w", path, owner, repo, err)
		}
		return ParseOverrideYAML([]byte(rawStr))
	}
	return nil, nil
}

// FetchOpenDependabotPRs returns open PRs authored by dependabot[bot] that have no
// requested reviewers and are not labeled with the given exclusion label.
func FetchOpenDependabotPRs(ctx context.Context, client *github.Client, owner, repo, excludeLabel string) ([]*github.PullRequest, error) {
	var result []*github.PullRequest
	opts := &github.PullRequestListOptions{
		State:       "open",
		Sort:        "created",
		Direction:   "asc",
		ListOptions: github.ListOptions{PerPage: 100},
	}
	for {
		prs, resp, err := client.PullRequests.List(ctx, owner, repo, opts)
		if err != nil {
			return nil, fmt.Errorf("listing PRs for %s/%s: %w", owner, repo, err)
		}
		for _, pr := range prs {
			if pr.User == nil || pr.User.Login == nil || *pr.User.Login != dependabotLogin {
				continue
			}
			if len(pr.RequestedReviewers) > 0 || len(pr.RequestedTeams) > 0 {
				continue
			}
			if hasLabel(pr, excludeLabel) {
				continue
			}
			result = append(result, pr)
		}
		if resp.NextPage == 0 {
			break
		}
		opts.Page = resp.NextPage
	}
	return result, nil
}

// RequestReview adds a review request for the given reviewer on the specified PR.
func RequestReview(ctx context.Context, client *github.Client, owner, repo string, prNumber int, reviewer string) error {
	_, _, err := client.PullRequests.RequestReviewers(ctx, owner, repo, prNumber, github.ReviewersRequest{
		Reviewers: []string{reviewer},
	})
	if err != nil {
		return fmt.Errorf("requesting review from %s on %s/%s#%d: %w", reviewer, owner, repo, prNumber, err)
	}
	return nil
}

// hasLabel reports whether the PR has a label with the given name.
func hasLabel(pr *github.PullRequest, label string) bool {
	for _, l := range pr.Labels {
		if l.Name != nil && *l.Name == label {
			return true
		}
	}
	return false
}
