package mongomigrate

import (
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
)

// SourceID is the ObjectID of a Mongoose document, written as lower-case hex.
// It identifies a record within its source collection independently of its
// Spotify ID or the integer key assigned by SQLite.
type SourceID string

func (id *SourceID) UnmarshalBSONValue(typ byte, data []byte) error {
	value := bson.RawValue{Type: bson.Type(typ), Value: data}
	if value.Type == bson.TypeNull {
		return nil
	}
	oid, ok := value.ObjectIDOK()
	if !ok {
		return errInvalidObjectID
	}
	*id = SourceID(oid.Hex())
	return nil
}

// Identity is embedded in every migrated document.
type Identity struct {
	SourceID SourceID `bson:"_id"`
}

func (i Identity) MongoID() SourceID { return i.SourceID }

// Record is one normalized Mongo document. Batches contain only records of the
// type associated with their collection.
type Record interface {
	MongoID() SourceID
}

type Account struct {
	Identity     `bson:",inline"`
	Username     string  `bson:"username"`
	Admin        bool    `bson:"admin"`
	SpotifyID    *string `bson:"spotifyId"`
	AccessToken  *string `bson:"accessToken" json:"-"`
	RefreshToken *string `bson:"refreshToken" json:"-"`
	// ExpiresAtMS and LastPollAtMS are absolute Unix millisecond timestamps.
	// A stored zero is a sentinel. LastPollAtMS was only used upstream.
	ExpiresAtMS           int64           `bson:"expiresIn"`
	LastPollAtMS          *int64          `bson:"lastTimestamp"`
	SpotifyAuthDate       *time.Time      `bson:"spotifyAuthDate"`
	SpotifyReauthRequired bool            `bson:"spotifyReauthRequired"`
	Settings              AccountSettings `bson:"settings"`
	LastImport            *string         `bson:"lastImport"`
	PublicToken           *string         `bson:"publicToken" json:"-"`
	FirstListenedAt       *time.Time      `bson:"firstListenedAt"`
}

type AccountSettings struct {
	HistoryLine          bool     `bson:"historyLine"`
	PreferredStatsPeriod string   `bson:"preferredStatsPeriod"`
	NBElements           int64    `bson:"nbElements"`
	MetricUsed           string   `bson:"metricUsed"`
	DarkMode             string   `bson:"darkMode"`
	Timezone             *string  `bson:"timezone"`
	DateFormat           string   `bson:"dateFormat"`
	WeekStartsOn         int64    `bson:"weekStartsOn"`
	BlacklistedArtists   []string `bson:"blacklistedArtists"`
}

func defaultAccountSettings() AccountSettings {
	return AccountSettings{
		HistoryLine: true, PreferredStatsPeriod: "day", NBElements: 10,
		MetricUsed: "number", DarkMode: "follow", DateFormat: "default", WeekStartsOn: 1,
	}
}

// WithDefaults replaces unsupported preferences while retaining valid values.
// The decoder keeps the source record intact for the migration report.
func (s AccountSettings) WithDefaults() (AccountSettings, bool) {
	defaults := defaultAccountSettings()
	var corrected bool
	switch s.PreferredStatsPeriod {
	case "day", "week", "month", "year":
	default:
		s.PreferredStatsPeriod = defaults.PreferredStatsPeriod
		corrected = true
	}
	if s.NBElements < 5 || s.NBElements > 50 {
		s.NBElements = defaults.NBElements
		corrected = true
	}
	if s.WeekStartsOn < 0 || s.WeekStartsOn > 6 {
		s.WeekStartsOn = defaults.WeekStartsOn
		corrected = true
	}
	if s.MetricUsed != "number" && s.MetricUsed != "duration" {
		s.MetricUsed = defaults.MetricUsed
		corrected = true
	}
	switch s.DarkMode {
	case "follow", "dark", "light":
	default:
		s.DarkMode = defaults.DarkMode
		corrected = true
	}
	if s.DateFormat == "" {
		s.DateFormat = defaults.DateFormat
		corrected = true
	}
	return s, corrected
}

type Listen struct {
	Identity        `bson:",inline"`
	OwnerID         SourceID   `bson:"owner"`
	TrackID         string     `bson:"id"`
	AlbumID         string     `bson:"albumId"`
	PrimaryArtistID string     `bson:"primaryArtistId"`
	ArtistIDs       []string   `bson:"artistIds"`
	DurationMS      *int64     `bson:"durationMs"`
	PlayedAt        *time.Time `bson:"played_at"`
	// OverallHidden follows the source's field-existence filter, even for
	// an empty/null blacklistedBy or an unrecognized reason.
	OverallHidden     bool     `bson:"-"`
	ArtistBlacklisted bool     `bson:"-"`
	Removed           bool     `bson:"-"`
	VisibilityReasons []string `bson:"-"`
}

type Image struct {
	URL    string `bson:"url"`
	Height *int64 `bson:"height"`
	Width  *int64 `bson:"width"`
}

type Copyright struct {
	Text string `bson:"text"`
	Type string `bson:"type"`
}

type Artist struct {
	Identity          `bson:",inline"`
	SpotifyID         string            `bson:"id"`
	Name              string            `bson:"name"`
	ExternalURLs      map[string]string `bson:"external_urls"`
	Genres            []string          `bson:"genres"`
	Href              string            `bson:"href"`
	Images            []Image           `bson:"images"`
	Type              string            `bson:"type"`
	URI               string            `bson:"uri"`
	MBGenres          []string          `bson:"mbGenres"`
	MBGenresFetchedAt *time.Time        `bson:"mbGenresFetchedAt"`
}

type Album struct {
	Identity             `bson:",inline"`
	SpotifyID            string            `bson:"id"`
	Name                 string            `bson:"name"`
	AlbumType            string            `bson:"album_type"`
	ArtistIDs            []string          `bson:"artists"`
	Copyrights           []Copyright       `bson:"copyrights"`
	ExternalURLs         map[string]string `bson:"external_urls"`
	Genres               []string          `bson:"genres"`
	Href                 string            `bson:"href"`
	Images               []Image           `bson:"images"`
	ReleaseDate          string            `bson:"release_date"`
	ReleaseDatePrecision string            `bson:"release_date_precision"`
	Type                 string            `bson:"type"`
	URI                  string            `bson:"uri"`
}

type Track struct {
	Identity     `bson:",inline"`
	SpotifyID    string            `bson:"id"`
	Name         string            `bson:"name"`
	AlbumID      string            `bson:"album"`
	ArtistIDs    []string          `bson:"artists"`
	DiscNumber   *int64            `bson:"disc_number"`
	DurationMS   *int64            `bson:"duration_ms"`
	Explicit     bool              `bson:"explicit"`
	ExternalURLs map[string]string `bson:"external_urls"`
	Href         string            `bson:"href"`
	ISRC         *string           `bson:"isrc"`
	IsLocal      bool              `bson:"is_local"`
	MergedInto   *string           `bson:"mergedInto"`
	PreviewURL   *string           `bson:"preview_url"`
	TrackNumber  *int64            `bson:"track_number"`
	Type         string            `bson:"type"`
	URI          string            `bson:"uri"`
}

type AlbumTracklist struct {
	Identity  `bson:",inline"`
	AlbumID   string                `bson:"albumId"`
	Entries   []AlbumTracklistEntry `bson:"entries"`
	FetchedAt time.Time             `bson:"fetchedAt"`
}

type AlbumTracklistEntry struct {
	TrackID  string `bson:"id"`
	Name     string `bson:"name"`
	Disc     int64  `bson:"disc"`
	Number   int64  `bson:"no"`
	Duration int64  `bson:"ms"`
	ArtistID string `bson:"artist"`
	// A nil ISRC with ISRCLookedUp indicates Spotify returned no ISRC.
	ISRC         *string `bson:"isrc"`
	ISRCLookedUp bool    `bson:"-"`
}

type Preferences struct {
	Identity           `bson:",inline"`
	AllowRegistrations bool          `bson:"allowRegistrations"`
	AllowAffinity      bool          `bson:"allowAffinity"`
	SpotifyDailyBudget int64         `bson:"spotifyDailyBudget"`
	SpotifyBlock       *SpotifyBlock `bson:"spotifyBlock"`
}

type SpotifyBlock struct {
	Until time.Time `bson:"until"`
	Kind  string    `bson:"kind"`
}

type SpotifyUsage struct {
	Identity `bson:",inline"`
	Hour     time.Time        `bson:"hour"`
	Sources  map[string]int64 `bson:"sources"`
	Outcomes map[string]int64 `bson:"outcomes"`
}

type SpotifyLimitEvent struct {
	Identity    `bson:",inline"`
	At          time.Time        `bson:"at"`
	LastAt      time.Time        `bson:"lastAt"`
	Kind        string           `bson:"kind"`
	Source      string           `bson:"source"`
	Endpoint    string           `bson:"endpoint"`
	Count       int64            `bson:"count"`
	GaveUp      int64            `bson:"gaveUp"`
	Until       *time.Time       `bson:"until"`
	RetryAfter  *string          `bson:"retryAfter"`
	Body        string           `bson:"body"`
	Requests24h map[string]int64 `bson:"requests24h"`
	SinceBan    *int64           `bson:"sinceBan"`
}

type ImportKind string

const (
	Privacy     ImportKind = "privacy"
	FullPrivacy ImportKind = "full-privacy"
)

type ImportStatus string

const (
	ImportProgress       ImportStatus = "progress"
	ImportSuccess        ImportStatus = "success"
	ImportFailure        ImportStatus = "failure"
	ImportFailureRemoved ImportStatus = "failure-removed"
	ImportWaiting        ImportStatus = "waiting"
	ImportPaused         ImportStatus = "paused"
)

type Import struct {
	Identity         `bson:",inline"`
	OwnerID          SourceID     `bson:"user"`
	Kind             ImportKind   `bson:"type"`
	Status           ImportStatus `bson:"status"`
	Current          int64        `bson:"current"`
	Total            int64        `bson:"total"`
	UploadPaths      []string     `bson:"metadata" json:"-"`
	CreatedAt        *time.Time   `bson:"createdAt"`
	UpdatedAt        *time.Time   `bson:"updatedAt"`
	RateLimitedUntil *time.Time   `bson:"rateLimitedUntil"`
	// SlowdownMS is optional, nonnegative, finite milliseconds. It can be
	// fractional and retains the legacy value up to the destination mapping.
	SlowdownMS *float64        `bson:"slowdownMs"`
	BudgetWait bool            `bson:"budgetWait"`
	Lookups    *LookupProgress `bson:"lookups"`
}

type LookupProgress struct {
	Done  int64 `bson:"done"`
	Total int64 `bson:"total"`
}

// NeedsUploads covers jobs the old app could resume/retry, and interrupted
// upstream jobs that the rewrite can offer for manual retry.
func (i Import) NeedsUploads() bool {
	switch i.Status {
	case ImportProgress, ImportFailure, ImportWaiting, ImportPaused:
		return true
	default:
		return false
	}
}

type ISRCLookup struct {
	Identity  `bson:",inline"`
	TrackID   string    `bson:"trackId"`
	ISRC      *string   `bson:"isrc"`
	FetchedAt time.Time `bson:"fetchedAt"`
}

type ISRCMergeJob struct {
	Identity  `bson:",inline"`
	Key       string   `bson:"key"`
	StartedBy SourceID `bson:"startedBy"`
	// SlowdownMS has the same fractional millisecond contract as Import.
	SlowdownMS       *float64    `bson:"slowdownMs"`
	RateLimitedUntil *time.Time  `bson:"rateLimitedUntil"`
	BudgetWait       bool        `bson:"budgetWait"`
	StoppedReason    *string     `bson:"stoppedReason"`
	Applying         bool        `bson:"applying"`
	LastApply        *MergeApply `bson:"lastApply"`
}

type MergeApply struct {
	At               time.Time `bson:"at"`
	TracksMerged     int64     `bson:"tracksMerged"`
	ListensRepointed int64     `bson:"listensRepointed"`
}
