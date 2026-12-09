package stats

import (
	"cmp"
	"slices"
)

type CollaborativeMode uint8

const (
	CollaborativeAverage CollaborativeMode = iota
	CollaborativeMinimum
)

type UserItemPlays struct {
	UserID string
	ItemID string
	Plays  int64
}

type UserShare struct {
	Plays int64
	Share float64
}

type CollaborativeRank struct {
	ItemID  string
	Users   map[string]UserShare
	Average float64
	Minimum float64
}

// RankCollaborative normalizes item plays by each selected user's total plays
// for the same visible period. Totals include all the user's listens in that
// period, even when counts only includes the items being ranked. Selected
// users are equally weighted, including users with no plays. The caller
// groups by canonical track ID, recorded album ID, or recorded primary artist
// ID as appropriate. An empty item ID represents missing metadata and may occupy
// a rank. Catalog enrichment can follow ranking.
func RankCollaborative(users []string, totals map[string]int64, counts []UserItemPlays, mode CollaborativeMode, limit int) []CollaborativeRank {
	if len(users) == 0 || limit <= 0 {
		return nil
	}

	selected := make(map[string]struct{}, len(users))
	uniqueUsers := make([]string, 0, len(users))
	for _, user := range users {
		if _, seen := selected[user]; !seen {
			selected[user] = struct{}{}
			uniqueUsers = append(uniqueUsers, user)
		}
	}
	plays := make(map[string]map[string]UserShare)
	for _, row := range counts {
		if _, ok := selected[row.UserID]; !ok || row.Plays <= 0 {
			continue
		}
		if plays[row.ItemID] == nil {
			plays[row.ItemID] = make(map[string]UserShare, len(uniqueUsers))
		}
		perUser := plays[row.ItemID]
		perUser[row.UserID] = UserShare{Plays: perUser[row.UserID].Plays + row.Plays}
	}

	ranks := make([]CollaborativeRank, 0, len(plays))
	for item, perUser := range plays {
		rank := CollaborativeRank{ItemID: item, Users: perUser}
		for i, user := range uniqueUsers {
			entry := perUser[user]
			if total := totals[user]; total > 0 {
				entry.Share = float64(entry.Plays) / float64(total)
			}
			perUser[user] = entry
			rank.Average += entry.Share
			if i == 0 || entry.Share < rank.Minimum {
				rank.Minimum = entry.Share
			}
		}
		rank.Average /= float64(len(uniqueUsers))
		ranks = append(ranks, rank)
	}

	slices.SortFunc(ranks, func(a, b CollaborativeRank) int {
		if mode == CollaborativeMinimum {
			return cmp.Or(cmp.Compare(b.Minimum, a.Minimum), cmp.Compare(a.ItemID, b.ItemID))
		}
		return cmp.Or(cmp.Compare(b.Average, a.Average), cmp.Compare(a.ItemID, b.ItemID))
	})
	return ranks[:min(limit, len(ranks))]
}

// CountShared counts the items with a catalog identity that every selected
// user played, whatever the ranking limit.
func CountShared(users []string, counts []UserItemPlays) int {
	selected := make(map[string]struct{}, len(users))
	for _, user := range users {
		selected[user] = struct{}{}
	}
	if len(selected) == 0 {
		return 0
	}
	listeners := make(map[string]map[string]struct{})
	for _, row := range counts {
		if _, ok := selected[row.UserID]; !ok || row.Plays <= 0 || row.ItemID == "" {
			continue
		}
		if listeners[row.ItemID] == nil {
			listeners[row.ItemID] = make(map[string]struct{}, len(selected))
		}
		listeners[row.ItemID][row.UserID] = struct{}{}
	}
	shared := 0
	for _, users := range listeners {
		if len(users) == len(selected) {
			shared++
		}
	}
	return shared
}
