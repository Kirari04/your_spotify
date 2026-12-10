package historyimport

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"strings"
	"time"
)

type privacyRow struct {
	EndTime     *string  `json:"endTime"`
	ArtistName  *string  `json:"artistName"`
	TrackName   *string  `json:"trackName"`
	MSPlayed    *float64 `json:"msPlayed"`
	PodcastName string   `json:"podcastName"`
	EpisodeName string   `json:"episodeName"`
}

type nullableString struct {
	present bool
	value   string
}

func (s *nullableString) UnmarshalJSON(data []byte) error {
	s.present = true
	s.value = ""
	return json.Unmarshal(data, &s.value)
}

type extendedRow struct {
	TS                    *string        `json:"ts"`
	MSPlayed              *float64       `json:"ms_played"`
	TrackURI              nullableString `json:"spotify_track_uri"`
	TrackName             nullableString `json:"master_metadata_track_name"`
	ArtistName            nullableString `json:"master_metadata_album_artist_name"`
	EpisodeURI            string         `json:"spotify_episode_uri"`
	EpisodeName           string         `json:"episode_name"`
	EpisodeShowName       string         `json:"episode_show_name"`
	AudiobookURI          string         `json:"audiobook_uri"`
	AudiobookTitle        string         `json:"audiobook_title"`
	AudiobookChapterURI   string         `json:"audiobook_chapter_uri"`
	AudiobookChapterTitle string         `json:"audiobook_chapter_title"`
	ReasonEnd             *string        `json:"reason_end"`
	Offline               *bool          `json:"offline"`
	OfflineTimestamp      *float64       `json:"offline_timestamp"`
}

func scanUploads[T any](ctx context.Context, uploads fs.FS, paths []string, visit func(int, int64, T) error) (int64, error) {
	var rowIndex int64
	if uploads == nil && len(paths) != 0 {
		return 0, fmt.Errorf("%w: uploads are unavailable", ErrInvalidImport)
	}
	for fileIndex, path := range paths {
		if err := ctx.Err(); err != nil {
			return rowIndex, err
		}
		file, err := uploads.Open(path)
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				return rowIndex, fmt.Errorf("%w: %w", ErrInvalidImport, err)
			}
			return rowIndex, err
		}
		err = scanArray(ctx, file, func(row T) error {
			if err := visit(fileIndex, rowIndex, row); err != nil {
				return err
			}
			rowIndex++
			return nil
		})
		closeErr := file.Close()
		if err != nil {
			return rowIndex, fmt.Errorf("upload %q, row index %d: %w", path, rowIndex, err)
		}
		if closeErr != nil {
			return rowIndex, closeErr
		}
	}
	return rowIndex, nil
}

func scanArray[T any](ctx context.Context, file io.Reader, visit func(T) error) error {
	// Total file size can exceed this window. Bound decoder buffering between
	// records, including whitespace, to keep a single value from using it all.
	const window = 20 << 20
	reader := &io.LimitedReader{R: file, N: window}
	decoder := json.NewDecoder(reader)
	limit := int64(window)
	advanceWindow := func() {
		read := limit - reader.N
		limit = decoder.InputOffset() + window
		reader.N = limit - read
	}
	start, err := decoder.Token()
	if err != nil {
		return classifyJSONError(err)
	}
	if start != json.Delim('[') {
		return fmt.Errorf("%w: expected a JSON array", ErrInvalidImport)
	}
	advanceWindow()
	for decoder.More() {
		if err := ctx.Err(); err != nil {
			return err
		}
		var row T
		if err := decoder.Decode(&row); err != nil {
			return classifyJSONError(err)
		}
		advanceWindow()
		if err := visit(row); err != nil {
			return err
		}
	}
	if _, err := decoder.Token(); err != nil { // closing bracket
		return classifyJSONError(err)
	}
	advanceWindow()
	if _, err := decoder.Token(); err != io.EOF {
		if err != nil {
			return classifyJSONError(err)
		}
		return fmt.Errorf("%w: unexpected content after the JSON array", ErrInvalidImport)
	}
	if reader.N == 0 {
		return fmt.Errorf("%w: trailing whitespace exceeds the JSON read limit", ErrInvalidImport)
	}
	return nil
}

func classifyJSONError(err error) error {
	var syntax *json.SyntaxError
	var shape *json.UnmarshalTypeError
	if errors.As(err, &syntax) || errors.As(err, &shape) || errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
		return fmt.Errorf("%w: %w", ErrInvalidImport, err)
	}
	return err
}

func (row privacyRow) play() (int64, bool, error) {
	if row.EndTime == nil || row.MSPlayed == nil {
		return 0, false, fmt.Errorf("%w: missing required Privacy field", ErrInvalidImport)
	}
	if row.ArtistName == nil || row.TrackName == nil {
		if hasMediaMetadata(row.PodcastName, row.EpisodeName) {
			return 0, false, nil
		}
		return 0, false, fmt.Errorf("%w: missing required Privacy field", ErrInvalidImport)
	}
	if *row.MSPlayed < MinPlayMS {
		return 0, false, nil
	}
	// Privacy endTime omits the zone. Legacy imports append Z.
	value := strings.Replace(*row.EndTime, " ", "T", 1)
	for _, layout := range []string{"2006-01-02T15:04", "2006-01-02T15:04:05"} {
		if parsed, err := time.Parse(layout, value); err == nil {
			return parsed.UnixMilli(), true, nil
		}
	}
	return 0, false, fmt.Errorf("%w: invalid Privacy endTime", ErrInvalidImport)
}

func (row extendedRow) play(index int64) (ExportPlay, bool, error) {
	if row.TS == nil || row.MSPlayed == nil {
		return ExportPlay{}, false, fmt.Errorf("%w: missing required Extended field", ErrInvalidImport)
	}
	uri := strings.SplitN(row.TrackURI.value, ":", 4)
	hasSpotifyURI := len(uri) >= 3 && uri[0] == "spotify" && uri[1] != "" && uri[2] != ""
	hasTrackID := hasSpotifyURI && uri[1] == "track" && len(uri) == 3
	if !hasTrackID {
		hasNonTrackURI := hasSpotifyURI && uri[1] != "track"
		// Older exports include every track key even for rows with null values.
		hasLegacyShape := row.TrackURI.present && row.TrackName.present && row.ArtistName.present
		if hasNonTrackURI || hasLegacyShape || hasMediaMetadata(
			row.EpisodeURI, row.EpisodeName, row.EpisodeShowName,
			row.AudiobookURI, row.AudiobookTitle, row.AudiobookChapterURI, row.AudiobookChapterTitle,
		) {
			return ExportPlay{}, false, nil
		}
		return ExportPlay{}, false, fmt.Errorf("%w: missing required Extended field", ErrInvalidImport)
	}
	if len(uri[2]) > 128 {
		return ExportPlay{}, false, fmt.Errorf("%w: invalid Spotify track ID", ErrInvalidImport)
	}
	parsed, err := time.Parse(time.RFC3339Nano, *row.TS)
	if err != nil {
		return ExportPlay{}, false, nil
	}
	play := ExportPlay{
		Row: index, TrackID: uri[2], ReportedMS: parsed.UnixMilli(),
		StoppedMS: parsed.UnixMilli(), MSPlayed: *row.MSPlayed,
	}
	if row.ReasonEnd != nil && (lateReason(*row.ReasonEnd) || *row.ReasonEnd == "remote") {
		play.ReasonEnd = *row.ReasonEnd
	}
	if row.Offline != nil && *row.Offline && row.OfflineTimestamp != nil {
		play.StoppedMS = offlineStoppedAt(play.ReportedMS, *row.OfflineTimestamp, play.MSPlayed)
	}
	return play, true, nil
}

func hasMediaMetadata(values ...string) bool {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return true
		}
	}
	return false
}

func offlineStoppedAt(reported int64, start, duration float64) int64 {
	// Older exports use milliseconds and can report the later sync time as ts.
	// Keep second-resolution timestamps and delays up to a minute as reported.
	const maxDelay = 30 * 24 * 60 * 60 * 1000
	if delay := float64(reported) - (start + duration); start >= 1e11 && delay > 60_000 && delay <= maxDelay {
		return int64(start + duration)
	}
	return reported
}
