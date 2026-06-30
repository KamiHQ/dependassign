package main

import (
	"fmt"
	"math/rand/v2"
	"slices"

	"github.com/google/go-github/v88/github"
)

var excludeLogins = []string{
	dependabotLogin,
	"Hengjie",
}

// ResolveReviewers returns the pool of GitHub usernames to pick from for a given repo.
// Priority: explicit reviewer list in override > team override > global default team members.
func ResolveReviewers(override *RepoOverride, members []*github.User) ([]string, error) {
	if override != nil && len(override.Reviewers) > 0 {
		return override.Reviewers, nil
	}
	// Team override is resolved by the caller via FetchTeamMembers; if override.Team is
	// set, members will already contain that team's membership.
	logins := make([]string, 0, len(members))
	for _, u := range members {
		if u.Login != nil {
			if slices.Contains(excludeLogins, *u.Login) {
				continue
			}
			logins = append(logins, *u.Login)
		}
	}
	if len(logins) == 0 {
		return nil, fmt.Errorf("reviewer pool is empty")
	}
	return logins, nil
}

// PickRandom returns a single randomly selected element from the provided slice.
func PickRandom(pool []string) (string, error) {
	if len(pool) == 0 {
		return "", fmt.Errorf("cannot pick from empty pool")
	}
	return pool[rand.IntN(len(pool))], nil
}
