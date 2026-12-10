package accountrpc

import (
	"database/sql"
	"time"

	v1 "github.com/Kirari04/your_spotify/internal/gen/yourspotify/v1"
	"github.com/Kirari04/your_spotify/internal/storage/storedb"
	"google.golang.org/protobuf/types/known/timestamppb"
)

const trackingReadTimeout = 15 * time.Second

// trackingStatus describes an account's recorded tracking. Accounts without a
// recorded check or interruption have no status. Interruptions are newest first.
func trackingStatus(recordedSince, lastChecked sql.NullInt64, count int64, interruptions []storedb.SpotifyTrackingInterruption, ranges []storedb.HistoryImportSourceRange) *v1.TrackingStatus {
	if !recordedSince.Valid {
		return nil
	}
	stamp := func(ms sql.NullInt64) *timestamppb.Timestamp {
		if !ms.Valid {
			return nil
		}
		return timestamppb.New(time.UnixMilli(ms.Int64))
	}
	status := &v1.TrackingStatus{
		LastCheckedAt:     stamp(lastChecked),
		InterruptionCount: uint64(count),
		RecordedSince:     stamp(recordedSince),
		Interruptions:     make([]*v1.TrackingInterruption, 0, len(interruptions)),
	}
	for _, row := range interruptions {
		cause := v1.TrackingInterruption_CAUSE_UNSPECIFIED
		switch row.Cause {
		case "authorization":
			cause = v1.TrackingInterruption_CAUSE_AUTHORIZATION
		case "collection":
			cause = v1.TrackingInterruption_CAUSE_COLLECTION
		}
		status.Interruptions = append(status.Interruptions, &v1.TrackingInterruption{
			StartedAt: timestamppb.New(time.UnixMilli(row.StartedAtMS)),
			EndedAt:   stamp(row.EndedAtMS),
			Cause:     cause,
		})
	}
	for _, row := range ranges {
		status.ImportRanges = append(status.ImportRanges, &v1.TrackingImportRange{
			FirstPlayAt: timestamppb.New(time.UnixMilli(row.FirstMS)),
			LastPlayAt:  timestamppb.New(time.UnixMilli(row.LastMS)),
		})
	}
	return status
}
