package mongomigrate

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash"
	"maps"
)

type OwnerTotals struct {
	Plays               int64
	OverallVisiblePlays int64
	DetailVisiblePlays  int64
	ArtistBlacklisted   int64
	Removed             int64
	OverallDurationMS   int64
	DatedPlays          int64
	FirstPlayMS         int64
	LastPlayMS          int64
}

type Validation struct {
	Counts         map[Collection]int64
	ListensByOwner map[SourceID]OwnerTotals
	// ListenDigest covers the identity, timestamp, playback facts and
	// visibility of each listen in Mongo _id order.
	ListenDigest string
}

// Validator builds expected and actual evidence using the same definitions.
// Feed it all records from the source or persisted destination. Listens must
// be supplied in ascending Mongo _id order. Users without listens and orphan
// owners are included. An empty OwnerID groups listens with no stored owner.
type Validator struct {
	counts  map[Collection]int64
	owners  map[SourceID]OwnerTotals
	listens hash.Hash
	lastID  SourceID
}

func NewValidator() *Validator {
	return &Validator{
		counts: make(map[Collection]int64), owners: make(map[SourceID]OwnerTotals),
		listens: sha256.New(),
	}
}

func (v *Validator) Add(collection Collection, record Record) error {
	switch collection {
	case Users:
		id := record.MongoID()
		if _, ok := v.owners[id]; !ok {
			v.owners[id] = OwnerTotals{}
		}
	case Listens:
		listen, ok := record.(*Listen)
		if !ok {
			return errors.New("validator needs a *Listen for listen rows")
		}
		if err := v.addListen(listen); err != nil {
			return err
		}
	}
	v.counts[collection]++
	return nil
}

func (v *Validator) addListen(row *Listen) error {
	if row.SourceID <= v.lastID {
		return &RowError{Collection: Listens, SourceID: row.SourceID, Problem: "validation requires ordered unique source IDs"}
	}
	v.lastID = row.SourceID

	totals := v.owners[row.OwnerID]
	totals.Plays++
	if !row.OverallHidden {
		totals.OverallVisiblePlays++
		if row.DurationMS != nil {
			totals.OverallDurationMS += *row.DurationMS
		}
	}
	if !row.Removed {
		totals.DetailVisiblePlays++
	}
	if row.ArtistBlacklisted {
		totals.ArtistBlacklisted++
	}
	if row.Removed {
		totals.Removed++
	}

	var playedAtMS *int64
	if row.PlayedAt != nil {
		ms := row.PlayedAt.UnixMilli()
		if totals.DatedPlays == 0 || ms < totals.FirstPlayMS {
			totals.FirstPlayMS = ms
		}
		if totals.DatedPlays == 0 || ms > totals.LastPlayMS {
			totals.LastPlayMS = ms
		}
		totals.DatedPlays++
		playedAtMS = &ms
	}
	v.owners[row.OwnerID] = totals

	// Fixed field order, millisecond dates and an empty array equivalent to
	// a missing array. Hash only playback and visibility data.
	evidence := struct {
		ID, Owner                    SourceID
		Track, Album, MainArtist     string
		Artists, VisibilityReasons   []string
		PlayedAtMS, DurationMS       *int64
		Hidden, Blacklisted, Removed bool
	}{
		row.SourceID, row.OwnerID, row.TrackID, row.AlbumID, row.PrimaryArtistID,
		row.ArtistIDs, row.VisibilityReasons, playedAtMS, row.DurationMS,
		row.OverallHidden, row.ArtistBlacklisted, row.Removed,
	}
	if len(evidence.Artists) == 0 {
		evidence.Artists = nil
	}
	if len(evidence.VisibilityReasons) == 0 {
		evidence.VisibilityReasons = nil
	}
	return json.NewEncoder(v.listens).Encode(evidence)
}

func (v *Validator) Validation() Validation {
	return Validation{
		Counts: maps.Clone(v.counts), ListensByOwner: maps.Clone(v.owners),
		ListenDigest: hex.EncodeToString(v.listens.Sum(nil)),
	}
}

func compareValidation(expected, actual Validation) error {
	for _, collection := range collectionOrder {
		want, got := expected.Counts[collection], actual.Counts[collection]
		if want != got {
			return fmt.Errorf("destination validation for %s: expected %d rows, found %d", collection, want, got)
		}
	}
	if len(expected.ListensByOwner) != len(actual.ListensByOwner) {
		return fmt.Errorf("destination validation: expected %d owners, found %d",
			len(expected.ListensByOwner), len(actual.ListensByOwner))
	}
	for owner, want := range expected.ListensByOwner {
		if got, ok := actual.ListensByOwner[owner]; !ok || got != want {
			return fmt.Errorf("destination validation: listen totals differ for owner %q", owner)
		}
	}
	if expected.ListenDigest != actual.ListenDigest {
		return errors.New("destination validation: recorded playback facts or visibility differ")
	}
	return nil
}
