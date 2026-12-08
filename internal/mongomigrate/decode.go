package mongomigrate

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"math"
	"path"
	"strings"

	"go.mongodb.org/mongo-driver/v2/bson"
)

var errInvalidObjectID = errors.New("expected a BSON ObjectID")

// RowError identifies a document requiring attention without including its
// data. BSON decoder errors can include source field values.
type RowError struct {
	Collection Collection
	SourceID   SourceID
	Problem    string
}

func (e *RowError) Error() string {
	if e.SourceID == "" {
		return fmt.Sprintf("%s: %s", e.Collection, e.Problem)
	}
	return fmt.Sprintf("%s/%s: %s", e.Collection, e.SourceID, e.Problem)
}

type IssueCode string

const (
	MissingListenOwner     IssueCode = "missing-listen-owner"
	UnknownListenOwner     IssueCode = "unresolved-listen-owner"
	MissingPlaybackFacts   IssueCode = "missing-playback-facts"
	MissingTrackID         IssueCode = "missing-listen-track-id"
	AmbiguousVisibility    IssueCode = "ambiguous-listen-visibility"
	MissingImportOwner     IssueCode = "missing-import-owner"
	UnknownImportOwner     IssueCode = "unresolved-import-owner"
	MissingImportUploads   IssueCode = "missing-import-upload-references"
	InvalidImportPath      IssueCode = "invalid-import-upload-path"
	UnrecognizedImport     IssueCode = "unrecognized-import-type-or-status"
	InvalidImportProgress  IssueCode = "invalid-import-progress"
	InvalidLookupProgress  IssueCode = "invalid-import-lookup-progress"
	MissingSpotifyID       IssueCode = "missing-account-spotify-id"
	IncompleteSpotifyGrant IssueCode = "incomplete-account-spotify-grant"
	InvalidAccountSettings IssueCode = "invalid-account-settings"
	MissingCatalogID       IssueCode = "missing-catalog-spotify-id"
)

// Decode accepts the document layouts used by upstream 1.20.0, adopted
// Hanuta and 1.20.2. It reports reviewable rows while preserving their
// original values. An unrepresentable BSON shape stops the migration.
func Decode(collection Collection, raw bson.Raw) (Record, []IssueCode, error) {
	header, ok := raw.Lookup("_id").ObjectIDOK()
	if !ok {
		return nil, nil, &RowError{Collection: collection, Problem: errInvalidObjectID.Error()}
	}

	var record Record
	switch collection {
	case Users:
		record = &Account{Settings: AccountSettings{
			HistoryLine: true, PreferredStatsPeriod: "day", NBElements: 10,
			MetricUsed: "number", DarkMode: "follow", DateFormat: "default",
			WeekStartsOn: 1,
		}}
	case Artists:
		record = &Artist{}
	case Albums:
		record = &Album{}
	case Tracks:
		record = &Track{}
	case AlbumTracklists:
		record = &AlbumTracklist{}
	case Listens:
		record = &Listen{}
	case GlobalPreferences:
		record = &Preferences{AllowRegistrations: true, AllowAffinity: true, SpotifyDailyBudget: 4500}
	case SpotifyUsages:
		record = &SpotifyUsage{}
	case SpotifyLimitEvents:
		record = &SpotifyLimitEvent{Count: 1}
	case Imports:
		record = &Import{Status: ImportProgress}
	case ISRCLookups:
		record = &ISRCLookup{}
	case ISRCMergeJobs:
		record = &ISRCMergeJob{Key: "job"}
	default:
		return nil, nil, &RowError{Collection: collection, Problem: "unsupported collection"}
	}

	decoder := bson.NewDecoder(bson.NewDocumentReader(bytes.NewReader(raw)))
	if err := decoder.Decode(record); err != nil {
		return nil, nil, &RowError{
			Collection: collection, SourceID: SourceID(header.Hex()), Problem: decodeProblem(err),
		}
	}
	var issues []IssueCode
	var err error
	switch row := record.(type) {
	case *Account:
		issues = accountIssues(row)
	case *Artist:
		issues = catalogIssues(row.SpotifyID)
	case *Album:
		issues = catalogIssues(row.SpotifyID)
	case *Track:
		issues = catalogIssues(row.SpotifyID)
	case *Listen:
		issues, err = decodeListenVisibility(row, raw.Lookup("blacklistedBy"))
	case *AlbumTracklist:
		err = decodeTracklistISRCState(row, raw.Lookup("entries"))
	case *Import:
		issues = importIssues(row)
		err = checkSlowdown(raw.Lookup("slowdownMs"), row.SlowdownMS)
	case *ISRCMergeJob:
		err = checkSlowdown(raw.Lookup("slowdownMs"), row.SlowdownMS)
	}
	if err != nil {
		return nil, nil, &RowError{Collection: collection, SourceID: record.MongoID(), Problem: err.Error()}
	}
	return record, issues, nil
}

func decodeProblem(err error) string {
	var decodeErr *bson.DecodeError
	if errors.As(err, &decodeErr) && len(decodeErr.Keys()) > 0 {
		// Nested keys can be arbitrary strings from the source document.
		return "invalid BSON type or value at " + decodeErr.Keys()[0]
	}
	return "invalid BSON document"
}

func decodeListenVisibility(row *Listen, value bson.RawValue) ([]IssueCode, error) {
	var issues []IssueCode
	if row.OwnerID == "" {
		issues = append(issues, MissingListenOwner)
	}
	if row.TrackID == "" {
		issues = append(issues, MissingTrackID)
	}
	if row.PlayedAt == nil || row.AlbumID == "" || row.PrimaryArtistID == "" ||
		len(row.ArtistIDs) == 0 || row.DurationMS == nil || *row.DurationMS < 0 {
		issues = append(issues, MissingPlaybackFacts)
	}

	row.OverallHidden = value.Type != 0
	switch value.Type {
	case bson.TypeNull, 0:
	case bson.TypeString:
		// Old writers supplied a scalar. Mongoose normally cast it into a
		// one-element array, but Mongo's equality filter handles either.
		reason, ok := value.StringValueOK()
		if !ok {
			return nil, errors.New("invalid blacklistedBy string")
		}
		row.VisibilityReasons = []string{reason}
	case bson.TypeArray:
		if err := value.Unmarshal(&row.VisibilityReasons); err != nil {
			return nil, errors.New("invalid blacklistedBy array")
		}
	default:
		return nil, errors.New("unsupported blacklistedBy type")
	}

	ambiguous := row.OverallHidden && len(row.VisibilityReasons) == 0
	for _, reason := range row.VisibilityReasons {
		switch reason {
		case "artist":
			row.ArtistBlacklisted = true
		case "listen":
			row.Removed = true
		default:
			ambiguous = true
		}
	}
	if ambiguous {
		issues = append(issues, AmbiguousVisibility)
	}
	return issues, nil
}

func decodeTracklistISRCState(row *AlbumTracklist, value bson.RawValue) error {
	if len(row.Entries) == 0 {
		return nil
	}
	array, ok := value.ArrayOK()
	if !ok {
		return errors.New("invalid entries array")
	}
	entries, err := array.Values()
	if err != nil {
		return errors.New("invalid entries array")
	}
	if len(entries) != len(row.Entries) {
		return errors.New("tracklist entry count differs")
	}
	for i, entry := range entries {
		doc, ok := entry.DocumentOK()
		if !ok {
			return errors.New("invalid tracklist entry")
		}
		row.Entries[i].ISRCLookedUp = doc.Lookup("isrc").Type != 0
	}
	return nil
}

func checkSlowdown(raw bson.RawValue, ms *float64) error {
	switch raw.Type {
	case 0, bson.TypeNull:
		return nil
	case bson.TypeDouble, bson.TypeInt32, bson.TypeInt64:
		if ms != nil && *ms >= 0 && !math.IsInf(*ms, 0) {
			return nil
		}
	}
	return errors.New("slowdownMs must be a nonnegative finite number or null")
}

func nonempty(value *string) bool {
	return value != nil && *value != ""
}

func accountIssues(row *Account) []IssueCode {
	var issues []IssueCode
	if !nonempty(row.SpotifyID) {
		issues = append(issues, MissingSpotifyID)
	}
	if row.ExpiresAtMS < 0 ||
		(!row.SpotifyReauthRequired && nonempty(row.AccessToken) && !nonempty(row.RefreshToken)) {
		issues = append(issues, IncompleteSpotifyGrant)
	}
	settings := row.Settings
	switch settings.PreferredStatsPeriod {
	case "day", "week", "month", "year":
		if settings.NBElements >= 5 && settings.NBElements <= 50 &&
			settings.WeekStartsOn >= 0 && settings.WeekStartsOn <= 6 &&
			(settings.MetricUsed == "number" || settings.MetricUsed == "duration") &&
			(settings.DarkMode == "follow" || settings.DarkMode == "dark" || settings.DarkMode == "light") {
			return issues
		}
	}
	return append(issues, InvalidAccountSettings)
}

func catalogIssues(spotifyID string) []IssueCode {
	if spotifyID == "" {
		return []IssueCode{MissingCatalogID}
	}
	return nil
}

func importIssues(row *Import) []IssueCode {
	var issues []IssueCode
	if row.OwnerID == "" {
		issues = append(issues, MissingImportOwner)
	}
	if row.Current < 0 || row.Total < 0 || row.Current > row.Total {
		issues = append(issues, InvalidImportProgress)
	}
	if row.Lookups != nil &&
		(row.Lookups.Done < 0 || row.Lookups.Total < 0 || row.Lookups.Done > row.Lookups.Total) {
		issues = append(issues, InvalidLookupProgress)
	}
	knownStatus := true
	switch row.Status {
	case ImportProgress, ImportFailure, ImportWaiting, ImportPaused, ImportSuccess, ImportFailureRemoved:
	default:
		knownStatus = false
	}
	if !knownStatus || (row.Kind != Privacy && row.Kind != FullPrivacy) {
		issues = append(issues, UnrecognizedImport)
	}
	if row.NeedsUploads() && len(row.UploadPaths) == 0 {
		issues = append(issues, MissingImportUploads)
	}
	for _, sourcePath := range row.UploadPaths {
		if _, err := UploadName(sourcePath); err != nil {
			issues = append(issues, InvalidImportPath)
			break
		}
	}
	return issues
}

// UploadName maps a legacy Multer path to a filename in an explicitly
// supplied uploads root. File order matters for the import checkpoint.
func UploadName(sourcePath string) (string, error) {
	name, ok := strings.CutPrefix(sourcePath, "/tmp/imports/")
	if !ok || !fs.ValidPath(name) || name == "." || name != path.Base(name) ||
		strings.ContainsAny(name, "\\\x00") {
		return "", errors.New("upload path is outside the legacy import directory")
	}
	return name, nil
}
