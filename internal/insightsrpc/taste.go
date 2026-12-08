package insightsrpc

import (
	"cmp"
	"context"
	"encoding/json"
	"maps"
	"slices"
	"time"

	v1 "github.com/Kirari04/your_spotify/internal/gen/yourspotify/v1"
	"github.com/Kirari04/your_spotify/internal/readstats"
	"github.com/Kirari04/your_spotify/internal/stats"
	"github.com/Kirari04/your_spotify/internal/storage/storedb"
)

func (svc *Service) GetTaste(ctx context.Context, req *v1.GetTasteRequest) (*v1.GetTasteResponse, error) {
	return readInsight(ctx, svc, "taste", req, func(s snapshot) (*v1.GetTasteResponse, error) {
		p, err := periodFor(req.GetPeriod())
		if err != nil {
			return nil, err
		}
		step, err := s.stepFor(p, req.GetStep(), v1.InsightStep_INSIGHT_STEP_YEAR)
		if err != nil {
			return nil, err
		}
		taste, err := s.taste(p, step, limitFor(req.GetLimit()))
		if err != nil {
			return nil, err
		}
		return &v1.GetTasteResponse{Taste: taste, Timezone: s.opts.Now.Location().String(), TrendStep: trendStep(step)}, nil
	})
}

type tasteKey struct {
	track, album int64
	day          stats.Day
	playedYear   int
}

type albumFacts struct {
	ReleaseDate string `json:"release_date"`
	Type        string `json:"album_type"`
}

type trackFacts struct {
	id       string
	duration int64
	explicit bool
}

func (s snapshot) taste(p period, step readstats.BucketSize, limit int) (*v1.TasteSummary, error) {
	byRecording := make(map[tasteKey]stats.Counts)
	artistSteps := make(map[stats.Day]map[int64]stats.Counts)
	artistTotals := make(map[int64]stats.Counts)
	trackKeys, albumKeys := make(map[int64]struct{}), make(map[int64]struct{})
	loc := s.opts.Now.Location()
	err := s.q.StreamVisibleStatsListens(s.ctx, s.opts.UserID, p.firstMS, p.lastMS, func(row storedb.StatsListenRow) bool {
		local := time.UnixMilli(row.PlayedAtMS).In(loc)
		day := s.stepDay(local, step)
		trackKeys[row.TrackID] = struct{}{}
		if row.AlbumID.Valid {
			albumKeys[row.AlbumID.Int64] = struct{}{}
		}
		key := tasteKey{row.TrackID, row.AlbumID.Int64, day, local.Year()}
		byRecording[key] = addPlay(byRecording[key], row.DurationMS)
		if row.PrimaryArtistID.Valid {
			if artistSteps[day] == nil {
				artistSteps[day] = make(map[int64]stats.Counts)
			}
			addRank(artistSteps[day], row.PrimaryArtistID.Int64, row.DurationMS)
			addRank(artistTotals, row.PrimaryArtistID.Int64, row.DurationMS)
		}
		return true
	})
	if err != nil {
		return nil, err
	}

	rawTracks, rawAlbums, err := s.q.TasteMetadata(s.ctx, slices.Collect(maps.Keys(trackKeys)), slices.Collect(maps.Keys(albumKeys)))
	if err != nil {
		return nil, err
	}
	tracks := make(map[int64]trackFacts, len(rawTracks))
	for key, track := range rawTracks {
		var flags struct{ Explicit bool }
		_ = json.Unmarshal([]byte(track.Metadata), &flags)
		tracks[key] = trackFacts{track.ID, track.DurationMS, flags.Explicit}
	}
	albums := make(map[int64]albumFacts, len(rawAlbums))
	for key, raw := range rawAlbums {
		var album albumFacts
		_ = json.Unmarshal([]byte(raw), &album)
		albums[key] = album
	}
	summary, stepYears := stats.SummarizeTasteSteps(func(yield func(stats.Day, stats.TasteRow) bool) {
		for key, counts := range byRecording {
			track, album := tracks[key.track], albums[key.album]
			if !yield(key.day, stats.TasteRow{
				TrackID: track.id, PlayedYear: key.playedYear, ReleaseDate: album.ReleaseDate, AlbumType: album.Type,
				Explicit: track.explicit, TrackDurationMS: &track.duration, Counts: counts,
			}) {
				return
			}
		}
	})
	out := &v1.TasteSummary{
		ExplicitListens: uint64(summary.Explicit), CleanListens: uint64(summary.Clean),
		FreshListens: uint64(summary.Fresh), NostalgicListens: uint64(summary.Nostalgic),
	}
	if median, ok := stats.MedianReleaseYear(summary.Years); ok {
		out.MedianReleaseYear = new(int32(median))
		asOf := s.opts.Now
		if p.End != nil && p.End.Before(asOf) {
			asOf = p.End.In(loc)
		}
		out.MusicalAge = new(int32(stats.MusicalAge(median, asOf.Year())))
	}
	out.ReleaseYears, err = s.releaseYears(summary.Years, true)
	if err != nil {
		return nil, err
	}
	out.TopArtists, err = s.ranksByKey(readstats.Artist, artistTotals, min(limit, 10), listenScore)
	if err != nil {
		return nil, err
	}
	out.Genres, out.GenreCoveredListens, err = s.genres(artistTotals, limit)
	if err != nil {
		return nil, err
	}
	for _, name := range slices.Sorted(maps.Keys(summary.AlbumTypes)) {
		out.ReleaseTypes = append(out.ReleaseTypes, &v1.ReleaseTypeListening{ReleaseType: name, Listens: uint64(summary.AlbumTypes[name])})
	}
	for _, count := range summary.Lengths {
		out.LengthBucketListens = append(out.LengthBucketListens, uint64(count))
	}
	for _, day := range slices.Sorted(maps.Keys(stepYears)) {
		group := &v1.TasteStep{Date: day.String()}
		years := stepYears[day]
		group.ReleaseYears, _ = s.releaseYears(years, false)
		if median, ok := stats.MedianReleaseYear(years); ok {
			year, _, _ := day.Date()
			group.MusicalAge = new(int32(stats.MusicalAge(median, year)))
		}
		group.Artists, err = s.ranksByKey(readstats.Artist, artistSteps[day], min(limit, 5), listenScore)
		if err != nil {
			return nil, err
		}
		out.Steps = append(out.Steps, group)
	}
	return out, nil
}

func listenScore(counts stats.Counts) int64 {
	return counts.Plays
}

func (s snapshot) releaseYears(years []stats.ReleaseYear, hydrate bool) ([]*v1.ReleaseYearListening, error) {
	out := make([]*v1.ReleaseYearListening, 0, len(years))
	for _, year := range years {
		row := &v1.ReleaseYearListening{Year: int32(year.Year), Total: total(year.Counts)}
		if hydrate {
			var err error
			row.TopTrack, err = s.rank(readstats.Song, year.TopTrackID, stats.Counts{Plays: year.TopPlays})
			if err != nil {
				return nil, err
			}
		}
		out = append(out, row)
	}
	return out, nil
}

func (s snapshot) genres(artists map[int64]stats.Counts, limit int) ([]*v1.GenreListening, uint64, error) {
	counts := make(map[string]stats.Counts)
	genreArtists := make(map[string]map[int64]stats.Counts)
	var covered uint64
	for key, count := range artists {
		artist, err := s.q.GetStatsArtistByID(s.ctx, key)
		if err != nil {
			return nil, 0, err
		}
		var metadata struct {
			Spotify     []string `json:"genres"`
			MusicBrainz []string `json:"mbGenres"`
		}
		_ = json.Unmarshal([]byte(artist.MetadataJSON), &metadata)
		names := metadata.Spotify
		if len(names) == 0 {
			raw, err := s.q.GetEnrichmentArtistGenres(s.ctx, artist.SpotifyID)
			if err != nil {
				return nil, 0, err
			}
			_ = json.Unmarshal([]byte(raw), &names)
			if len(names) == 0 {
				names = metadata.MusicBrainz
			}
		}
		seen := make(map[string]bool, len(names))
		for _, name := range names {
			if name == "" || seen[name] {
				continue
			}
			seen[name] = true
			if genreArtists[name] == nil {
				genreArtists[name] = make(map[int64]stats.Counts)
			}
			genreArtists[name][key] = count
			current := counts[name]
			counts[name] = stats.Counts{Plays: current.Plays + count.Plays, DurationMS: current.DurationMS + count.DurationMS}
		}
		if len(seen) > 0 {
			covered += uint64(count.Plays)
		}
	}
	names := slices.SortedFunc(maps.Keys(counts), func(a, b string) int {
		return cmp.Or(cmp.Compare(counts[b].Plays, counts[a].Plays), cmp.Compare(a, b))
	})
	var out []*v1.GenreListening
	for _, name := range names[:min(limit, len(names))] {
		examples, err := s.ranksByKey(readstats.Artist, genreArtists[name], 3, listenScore)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, &v1.GenreListening{Genre: name, Total: total(counts[name]), Artists: examples})
	}
	return out, covered, nil
}
