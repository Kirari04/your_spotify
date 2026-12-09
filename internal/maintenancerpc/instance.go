package maintenancerpc

import (
	"context"

	"github.com/Kirari04/your_spotify/internal/gen/yourspotify/v1"
	"github.com/Kirari04/your_spotify/internal/storage/storedb"
)

// GetInstanceStatus returns instance-wide counts for the admin overview.
func (s *Service) GetInstanceStatus(ctx context.Context, _ *yourspotifyv1.GetInstanceStatusRequest) (*yourspotifyv1.GetInstanceStatusResponse, error) {
	if _, err := s.requireAdmin(ctx); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, readTimeout)
	defer cancel()
	res := &yourspotifyv1.GetInstanceStatusResponse{MusicbrainzEnabled: s.jobs.MusicBrainzEnabled()}
	err := s.db.ReadStats(ctx, func(q *storedb.Queries) error {
		counts, err := q.GetInstanceCounts(ctx)
		if err != nil {
			return err
		}
		res.Listens, res.Artists = uint64(counts.Listens), uint64(counts.Artists)
		res.MusicbrainzChecked = uint64(counts.MusicbrainzChecked)
		jobs, err := q.CountImportJobsByStatus(ctx)
		if err != nil {
			return err
		}
		for _, row := range jobs {
			res.Imports = append(res.Imports, &yourspotifyv1.ImportStatusCount{Status: row.Status, Count: uint64(row.Jobs)})
		}
		return nil
	})
	if err != nil {
		return nil, s.rpcError(ctx, "read instance status", err)
	}
	size, err := s.db.Size()
	if err != nil {
		return nil, s.rpcError(ctx, "read database size", err)
	}
	res.DatabaseBytes = uint64(size)
	return res, nil
}
