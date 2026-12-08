package stats

import (
	"cmp"
	"iter"
	"slices"
	"time"
)

type DiscoveredArtist struct {
	ArtistID     string
	FirstPlayed  time.Time
	FirstTrackID string
	Plays        int64
}

type DiscoverySummary struct {
	NewTracks  int
	NewArtists int
	TopArtists []DiscoveredArtist
}

// Discoveries counts tracks and primary artists first heard strictly between
// start and end. Supply the user's entire visible history before end so earlier
// listens can rule out a discovery. TopArtists is ranked by plays in that
// period, then artist ID, before the caller looks up catalog metadata.
// An empty artist ID represents a missing artist and may occupy a rank.
func Discoveries(history []Listen, start, end time.Time, limit int) DiscoverySummary {
	return DiscoveriesSeq(slices.Values(history), start, end, limit)
}

// DiscoveriesSeq is Discoveries over a single pass in any order. Space scales
// with the number of distinct tracks and primary artists seen before end.
func DiscoveriesSeq(history iter.Seq[Listen], start, end time.Time, limit int) DiscoverySummary {
	heardByStart := make(map[string]bool)
	artists := make(map[string]DiscoveredArtist)
	for listen := range history {
		at := listen.PlayedAt
		if !at.Before(end) {
			continue
		}
		inPeriod := at.After(start)
		if old, found := heardByStart[listen.TrackID]; !found || !inPeriod && !old {
			heardByStart[listen.TrackID] = !inPeriod
		}

		artist, found := artists[listen.PrimaryArtistID]
		if !found || at.Before(artist.FirstPlayed) || (at.Equal(artist.FirstPlayed) && listen.TrackID < artist.FirstTrackID) {
			artist.ArtistID = listen.PrimaryArtistID
			artist.FirstPlayed = at
			artist.FirstTrackID = listen.TrackID
		}
		if inPeriod {
			artist.Plays++
		}
		artists[listen.PrimaryArtistID] = artist
	}

	var result DiscoverySummary
	for _, old := range heardByStart {
		if !old {
			result.NewTracks++
		}
	}
	for _, artist := range artists {
		if artist.FirstPlayed.After(start) {
			result.NewArtists++
			if limit > 0 {
				result.TopArtists = append(result.TopArtists, artist)
			}
		}
	}

	slices.SortFunc(result.TopArtists, func(a, b DiscoveredArtist) int {
		return cmp.Or(cmp.Compare(b.Plays, a.Plays), cmp.Compare(a.ArtistID, b.ArtistID))
	})
	if limit > 0 && len(result.TopArtists) > limit {
		result.TopArtists = slices.Clone(result.TopArtists[:limit])
	}
	return result
}
