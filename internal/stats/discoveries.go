package stats

import (
	"cmp"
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
func Discoveries(history []Listen, start, end time.Time, limit int) DiscoverySummary {
	firstTracks := make(map[string]time.Time)
	artists := make(map[string]DiscoveredArtist)
	for _, listen := range history {
		at := listen.PlayedAt
		if !at.Before(end) {
			continue
		}
		if first, found := firstTracks[listen.TrackID]; !found || at.Before(first) {
			firstTracks[listen.TrackID] = at
		}

		artist, found := artists[listen.PrimaryArtistID]
		if !found || at.Before(artist.FirstPlayed) || (at.Equal(artist.FirstPlayed) && listen.TrackID < artist.FirstTrackID) {
			artist.ArtistID = listen.PrimaryArtistID
			artist.FirstPlayed = at
			artist.FirstTrackID = listen.TrackID
		}
		if at.After(start) {
			artist.Plays++
		}
		artists[listen.PrimaryArtistID] = artist
	}

	var result DiscoverySummary
	for _, first := range firstTracks {
		if first.After(start) {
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
	result.TopArtists = result.TopArtists[:min(max(limit, 0), len(result.TopArtists))]
	return result
}
