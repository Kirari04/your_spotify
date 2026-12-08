package listeningstory

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"time"

	"github.com/Kirari04/your_spotify/internal/storage/storedb"
)

// Month is a Gregorian calendar month in the stats timezone, independent of
// the number of days in the month or the UTC offset.
type Month int

func DateMonth(year int, month time.Month) Month { return Month(year*12 + int(month) - 1) }

func (m Month) Year() int { return int(m) / 12 }

func (m Month) String() string { return fmt.Sprintf("%04d-%02d", m.Year(), int(m)%12+1) }

type EraMonth struct {
	Month Month
	Total int64
	Plays map[string]int64
}

type Era struct {
	Key   string
	From  Month
	To    Month
	Plays int64
	Total int64
}

// FindEras expects consecutive months in calendar order, including quiet
// months. Sorts within the window are unnecessary because a tie has no leader.
func FindEras(months []EraMonth, minShare float64) []Era {
	type run struct {
		key      string
		from, to int
	}
	var runs []run
	window := make(map[string]int64)
	for i, month := range months {
		if month.Total < 30 {
			continue
		}
		clear(window)
		var total int64
		for _, nearby := range months[max(0, i-1):min(len(months), i+2)] {
			total += nearby.Total
			for key, plays := range nearby.Plays {
				window[key] += plays
			}
		}
		var leader string
		var first, second int64
		for key, plays := range window {
			if plays > first {
				leader, first, second = key, plays, first
			} else if plays > second {
				second = plays
			}
		}
		if leader == "" || month.Plays[leader] == 0 || float64(first) < minShare*float64(total) || float64(first) < 1.2*float64(second) {
			continue
		}
		if n := len(runs); n > 0 && runs[n-1].key == leader && i-runs[n-1].to <= 2 {
			runs[n-1].to = i
		} else {
			runs = append(runs, run{leader, i, i})
		}
	}

	var out []Era
	for _, r := range runs {
		if r.to-r.from+1 < 3 {
			continue
		}
		era := Era{Key: r.key, From: months[r.from].Month, To: months[r.to].Month}
		for _, month := range months[r.from : r.to+1] {
			era.Total += month.Total
			era.Plays += month.Plays[r.key]
		}
		out = append(out, era)
	}
	return out
}

type ArtistEra struct {
	Era        // Key is the Spotify artist ID.
	TopTrackID string
}

type GenreEra struct {
	Era       // Key is the genre.
	ArtistIDs []string
}

type ErasResult struct {
	First, Last *Month
	Artists     []ArtistEra
	Genres      []GenreEra
}

// Eras identifies dominant primary artists and genres. Genre shares use
// each primary artist's first Spotify genre, then their first MusicBrainz
// genre when Spotify supplied none. All visible listens contribute to totals.
func (r *Repository) Eras(ctx context.Context, opts Options) (ErasResult, error) {
	var out ErasResult
	err := r.read(ctx, opts, func(q *storedb.Queries, c calendar) error {
		totals := make(map[Month]int64)
		artists := make(map[Month]map[string]int64)
		var first, last Month
		err := q.StreamStoryListens(ctx, opts.UserID, math.MinInt64, math.MaxInt64, func(row storedb.StoryListenRow) {
			local := time.UnixMilli(row.PlayedAtMS).In(c.loc)
			month := DateMonth(local.Year(), local.Month())
			if len(totals) == 0 {
				first, last = month, month
			}
			first, last = min(first, month), max(last, month)
			totals[month]++
			if artists[month] == nil {
				artists[month] = make(map[string]int64)
			}
			artists[month][row.ArtistID]++
		})
		if err != nil || len(totals) == 0 {
			return err
		}
		genres, err := artistGenres(ctx, q, opts.UserID)
		if err != nil {
			return err
		}
		out.First, out.Last = &first, &last
		artistMonths := make([]EraMonth, 0, last-first+1)
		genreMonths := make([]EraMonth, 0, last-first+1)
		for month := first; month <= last; month++ {
			artistMonths = append(artistMonths, EraMonth{month, totals[month], artists[month]})
			genreCounts := make(map[string]int64)
			for id, plays := range artists[month] {
				if genre := genres[id]; genre != "" {
					genreCounts[genre] += plays
				}
			}
			genreMonths = append(genreMonths, EraMonth{month, totals[month], genreCounts})
		}
		for _, era := range FindEras(genreMonths, 0.05) {
			counts := make(map[string]int64)
			for month := era.From; month <= era.To; month++ {
				for id, plays := range artists[month] {
					if genres[id] == era.Key {
						counts[id] += plays
					}
				}
			}
			out.Genres = append(out.Genres, GenreEra{era, topIDs(counts, 3)})
		}
		out.Artists, err = artistEraTracks(ctx, q, opts.UserID, c.loc, FindEras(artistMonths, 0.03))
		return err
	})
	if err != nil {
		return ErasResult{}, err
	}
	return out, nil
}

func artistGenres(ctx context.Context, q *storedb.Queries, userID int64) (map[string]string, error) {
	genres := make(map[string]string)
	err := q.StreamStoryArtistMetadata(ctx, userID, func(id, raw string) error {
		var artist struct {
			Genres   []string `json:"genres"`
			MBGenres []string `json:"mbGenres"`
		}
		if err := json.Unmarshal([]byte(raw), &artist); err != nil {
			return fmt.Errorf("decode genres for %s: %w", id, err)
		}
		if len(artist.Genres) > 0 {
			genres[id] = artist.Genres[0]
		} else if len(artist.MBGenres) > 0 {
			genres[id] = artist.MBGenres[0]
		}
		return nil
	})
	return genres, err
}

func artistEraTracks(ctx context.Context, q *storedb.Queries, userID int64, loc *time.Location, eras []Era) ([]ArtistEra, error) {
	if len(eras) == 0 {
		return nil, nil
	}
	type key struct {
		id    string
		month Month
	}
	index := make(map[key]int)
	tracks := make([]map[string]int64, len(eras))
	for i, era := range eras {
		tracks[i] = make(map[string]int64)
		for month := era.From; month <= era.To; month++ {
			index[key{era.Key, month}] = i
		}
	}
	err := q.StreamStoryListens(ctx, userID, math.MinInt64, math.MaxInt64, func(row storedb.StoryListenRow) {
		local := time.UnixMilli(row.PlayedAtMS).In(loc)
		if i, ok := index[key{row.ArtistID, DateMonth(local.Year(), local.Month())}]; ok {
			tracks[i][row.TrackID]++
		}
	})
	if err != nil {
		return nil, err
	}
	out := make([]ArtistEra, 0, len(eras))
	for i, era := range eras {
		out = append(out, ArtistEra{era, topIDs(tracks[i], 1)[0]})
	}
	return out, nil
}

func topIDs(counts map[string]int64, limit int) []string {
	ids := make([]string, 0, len(counts))
	for id := range counts {
		ids = append(ids, id)
	}
	slices.SortFunc(ids, func(a, b string) int {
		return cmp.Or(cmp.Compare(counts[b], counts[a]), compareIDs(a, b))
	})
	return ids[:min(limit, len(ids))]
}
