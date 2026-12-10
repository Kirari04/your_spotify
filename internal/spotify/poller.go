package spotify

import (
	"context"
	"errors"
	"log/slog"
	"time"
)

const (
	pollInterval    = 2 * time.Minute
	idleInterval    = 10 * time.Minute
	activeWindow    = 15 * time.Minute
	duplicateWindow = 30 * time.Second
	pollAttempts    = 10
	pollRetryDelay  = 30 * time.Second
	lateThreshold   = 30 * time.Minute
)

type PollAccount struct {
	UserID         string
	ReauthRequired bool
	// ImageURL is the stored profile picture and ProfileCheckedAt the last
	// profile read. A zero time means the profile was never read.
	ImageURL         string
	ProfileCheckedAt time.Time
}

// ProfileReader reads the Spotify profile of a stored account.
type ProfileReader interface {
	AccountProfile(ctx context.Context, userID string) (Profile, error)
}

// ProfileStore saves the profile picture chosen from a profile read. An empty
// imageURL means the account has no picture.
type ProfileStore interface {
	SaveProfileImage(ctx context.Context, userID, imageURL string, checkedAt time.Time) error
}

type Listen struct {
	UserID          string
	TrackID         string // Resolved canonical Spotify ID.
	OriginalTrackID string // Spotify ID of the version that was played.
	AlbumID         string // Album credited on this play.
	PrimaryArtistID string
	ArtistIDs       []string // Ordered credits from this play.
	PlayedAt        time.Time
	DurationMS      int
}

type PollStore interface {
	ListPollAccounts(context.Context) ([]PollAccount, error)
	// MissingCatalog returns candidates absent from or incomplete in the catalog.
	MissingCatalog(ctx context.Context, candidates CatalogIDs) (CatalogIDs, error)
	// WithIngestion executes fn in one write transaction and rolls back on error.
	WithIngestion(ctx context.Context, fn func(IngestionTx) error) error
}

type IngestionTx interface {
	// UpsertArtist stores an artist lookup result before tracks reference the
	// artist. An empty name represents a definitive miss.
	UpsertArtist(ctx context.Context, artist Artist) error
	// UpsertTrack stores the Spotify version and embedded catalog data and
	// returns its canonical Spotify ID when one can be resolved. Simplified
	// artist credits must preserve full metadata already stored for the artist.
	UpsertTrack(ctx context.Context, track Track) (canonicalID string, err error)
	// HasListen uses exclusive time bounds and includes all listens, with
	// removed and artist-blacklisted rows still eligible to match.
	HasListen(ctx context.Context, userID string, trackIDs []string, after, before time.Time) (bool, error)
	// InsertListen stores the playback's original credits and duration. If
	// artist blacklisting is stored on the listen, derive it from its primary artist.
	InsertListen(ctx context.Context, listen Listen) error
	// RecordTrackingCheck marks a completed Spotify poll in the same transaction as its plays.
	RecordTrackingCheck(ctx context.Context, userID string, startedAt, checkedAt time.Time) error
}

type RecentPlayer interface {
	RecentlyPlayed(ctx context.Context, userID string) (RecentPage, error)
	TrackISRC(ctx context.Context, userID, trackID string) (string, error)
	Artist(ctx context.Context, userID, artistID string) (Artist, error)
}

type Poller struct {
	client   RecentPlayer
	store    PollStore
	logger   *slog.Logger
	disabled bool
	nextPoll map[string]time.Time

	profiles     ProfileReader
	profileStore ProfileStore
	// profileRetry delays the next profile read after a failed one.
	profileRetry map[string]time.Time
}

func NewPoller(client RecentPlayer, store PollStore, disabled bool, logger *slog.Logger) *Poller {
	if logger == nil {
		logger = slog.Default()
	}
	return &Poller{client: client, store: store, logger: logger, disabled: disabled, nextPoll: make(map[string]time.Time)}
}

// RefreshProfiles makes the poller read the profile of each account it polls
// when ProfileRefreshDue reports the stored picture as due. Call it before Run.
func (p *Poller) RefreshProfiles(reader ProfileReader, store ProfileStore) *Poller {
	p.profiles, p.profileStore = reader, store
	p.profileRetry = make(map[string]time.Time)
	return p
}

// Run polls accounts sequentially until ctx is canceled. When disabled it
// returns immediately. The caller should run at most one loop per Poller.
func (p *Poller) Run(ctx context.Context) error {
	if p.disabled {
		return nil
	}
	for ctx.Err() == nil {
		if err := p.pollOnce(ctx); err != nil && ctx.Err() == nil {
			p.logger.Error("Could not list Spotify poll accounts", "error", err)
		}
		if err := wait(ctx, pollInterval); err != nil {
			return err
		}
	}
	return ctx.Err()
}

func (p *Poller) pollOnce(ctx context.Context) error {
	accounts, err := p.store.ListPollAccounts(ctx)
	if err != nil {
		return err
	}
	// Keep only the idle schedules for accounts still eligible for polling.
	nextPoll := make(map[string]time.Time)
	for _, account := range accounts {
		if err := ctx.Err(); err != nil {
			return err
		}
		if account.ReauthRequired {
			continue
		}
		if next := p.nextPoll[account.UserID]; next.After(time.Now()) {
			nextPoll[account.UserID] = next
			continue
		}
		startedAt := time.Now()
		page, err := p.fetch(ctx, account.UserID)
		if err == nil {
			err = p.ingest(ctx, account.UserID, page.Plays, startedAt)
		}
		if err != nil {
			var limited *RateLimitedError
			switch {
			case ctx.Err() != nil:
				return ctx.Err()
			case errors.Is(err, ErrReauthRequired):
				p.logger.Debug("Spotify poll needs reauthorization", "user", account.UserID)
			case errors.As(err, &limited):
				p.logger.Debug("Spotify poll rate limited", "user", account.UserID, "until", limited.Until)
			default:
				p.logger.Error("Spotify poll failed", "user", account.UserID, "error", err)
			}
			continue
		}

		now := time.Now()
		if now.Sub(page.LatestPlayedAt) >= activeWindow {
			nextPoll[account.UserID] = now.Add(idleInterval)
		}
		if err := p.refreshProfile(ctx, account); err != nil {
			return err
		}
	}
	p.nextPoll = nextPoll
	return nil
}

// refreshProfile reads the account's profile after a successful poll when its
// picture is due. Failures are retried after profileRetryInterval and do not
// affect polling. It returns only the cancellation of ctx.
func (p *Poller) refreshProfile(ctx context.Context, account PollAccount) error {
	if p.profiles == nil {
		return nil
	}
	now := time.Now()
	if now.Before(p.profileRetry[account.UserID]) || !ProfileRefreshDue(account.ProfileCheckedAt, account.ImageURL, now) {
		return nil
	}
	profile, err := p.profiles.AccountProfile(ctx, account.UserID)
	if err == nil {
		err = p.profileStore.SaveProfileImage(ctx, account.UserID, ProfileImage(profile.Images, ProfileImageSize), time.Now())
	}
	if err == nil {
		delete(p.profileRetry, account.UserID)
		return nil
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	p.profileRetry[account.UserID] = now.Add(profileRetryInterval)
	var limited *RateLimitedError
	var budget *BudgetExceededError
	if errors.Is(err, ErrReauthRequired) || errors.As(err, &limited) || errors.As(err, &budget) {
		p.logger.Debug("Spotify profile read deferred", "user", account.UserID, "error", err)
	} else {
		p.logger.Warn("Spotify profile read failed", "user", account.UserID, "error", err)
	}
	return nil
}

func (p *Poller) fetch(ctx context.Context, userID string) (RecentPage, error) {
	var err error
	for attempt := 1; attempt <= pollAttempts; attempt++ {
		var page RecentPage
		page, err = p.client.RecentlyPlayed(ctx, userID)
		if err == nil {
			return page, nil
		}
		if attempt == pollAttempts || !retryablePollError(err) {
			break
		}
		p.logger.Warn("Retrying Spotify recent history", "user", userID, "attempt", attempt, "error", err)
		if err := wait(ctx, pollRetryDelay); err != nil {
			return RecentPage{}, err
		}
	}
	return RecentPage{}, err
}

func retryablePollError(err error) bool {
	var limited *RateLimitedError
	var budget *BudgetExceededError
	var httpErr *HTTPError
	return !errors.Is(err, ErrReauthRequired) &&
		!errors.Is(err, ErrCredentialsChanged) &&
		!errors.Is(err, errInvalidResponse) &&
		!errors.Is(err, context.Canceled) &&
		!errors.As(err, &limited) &&
		!errors.As(err, &budget) &&
		(!errors.As(err, &httpErr) || httpErr.StatusCode >= 500)
}

func (p *Poller) ingest(ctx context.Context, userID string, plays []PlayedTrack, startedAt time.Time) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if len(plays) == 0 {
		return p.store.WithIngestion(ctx, func(tx IngestionTx) error {
			return tx.RecordTrackingCheck(ctx, userID, startedAt, time.Now())
		})
	}
	plays, artists, err := p.enrichCatalog(ctx, userID, plays)
	if err != nil {
		return err
	}
	var inserted []Listen
	err = p.store.WithIngestion(ctx, func(tx IngestionTx) error {
		for _, artist := range artists {
			if err := tx.UpsertArtist(ctx, artist); err != nil {
				return err
			}
		}
		listens, err := newListens(ctx, tx, userID, plays)
		if err != nil {
			return err
		}
		for _, listen := range listens {
			if err := tx.InsertListen(ctx, listen); err != nil {
				return err
			}
		}
		inserted = listens
		return tx.RecordTrackingCheck(ctx, userID, startedAt, time.Now())
	})
	if err != nil {
		return err
	}

	now := time.Now()
	var oldestLate time.Time
	var lateCount int
	for _, listen := range inserted {
		if now.Sub(listen.PlayedAt) > lateThreshold {
			lateCount++
			if oldestLate.IsZero() || listen.PlayedAt.Before(oldestLate) {
				oldestLate = listen.PlayedAt
			}
		}
	}
	if lateCount > 0 {
		p.logger.Info("Stored late Spotify plays", "user", userID, "plays", lateCount, "oldest", oldestLate)
	}
	return nil
}

// Check the whole page against existing history before inserting. Two plays
// returned together can be genuine repeats of a track shorter than the window.
func newListens(ctx context.Context, tx IngestionTx, userID string, plays []PlayedTrack) ([]Listen, error) {
	canonicalIDs := make(map[string]string)
	var listens []Listen
	for _, play := range plays {
		track := play.Track
		canonicalID, seen := canonicalIDs[track.ID]
		if !seen {
			var err error
			canonicalID, err = tx.UpsertTrack(ctx, track)
			if err != nil {
				return nil, err
			}
			if canonicalID == "" {
				canonicalID = track.ID
			}
			canonicalIDs[track.ID] = canonicalID
		}

		ids := []string{canonicalID}
		if track.ID != canonicalID {
			ids = append(ids, track.ID)
		}
		duplicate, err := tx.HasListen(ctx, userID, ids, play.PlayedAt.Add(-duplicateWindow), play.PlayedAt.Add(duplicateWindow))
		if err != nil {
			return nil, err
		}
		if duplicate {
			continue
		}

		artistIDs := make([]string, len(track.Artists))
		for i, artist := range track.Artists {
			artistIDs[i] = artist.ID
		}
		listens = append(listens, Listen{
			UserID:          userID,
			TrackID:         canonicalID,
			OriginalTrackID: track.ID,
			AlbumID:         track.Album.ID,
			PrimaryArtistID: artistIDs[0],
			ArtistIDs:       artistIDs,
			PlayedAt:        play.PlayedAt,
			DurationMS:      track.DurationMS,
		})
	}
	return listens, nil
}
