// Package stats calculates listening statistics over records selected by its callers.
//
// For overall stats, callers must exclude both removed and artist-blacklisted
// listens before building any inputs, including discovery history and
// collaborative denominators. Item detail queries include artist-blacklisted
// listens and exclude removed listens in both the item and its comparison
// population. Duplicate detection uses the unfiltered history.
//
// Callers also select the owner and period. Most legacy period queries use
// played_at > start and played_at < end. Discoveries requires visible history
// before start as well. Resolve canonical track identity while keeping each
// listen's recorded album, primary artist, timestamp, and duration.
package stats

import "time"

// Listen is a playback record selected for statistics. IDs are Spotify IDs so
// callers can keep the legacy ordering when results tie.
type Listen struct {
	PlayedAt        time.Time
	DurationMS      int64
	TrackID         string
	AlbumID         string
	PrimaryArtistID string
}

// Counts holds the number of listens and their total recorded duration.
type Counts struct {
	Plays      int64
	DurationMS int64
}

func (c Counts) add(other Counts) Counts {
	return Counts{c.Plays + other.Plays, c.DurationMS + other.DurationMS}
}

func (l Listen) counts() Counts {
	return Counts{Plays: 1, DurationMS: l.DurationMS}
}
