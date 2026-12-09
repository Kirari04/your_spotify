package maintenancerpc

import (
	"context"

	"github.com/Kirari04/your_spotify/internal/gen/yourspotify/v1"
)

// GetUpdateStatus returns the newest stable release the instance knows about.
func (s *Service) GetUpdateStatus(ctx context.Context, _ *yourspotifyv1.GetUpdateStatusRequest) (*yourspotifyv1.GetUpdateStatusResponse, error) {
	if _, err := s.requireAdmin(ctx); err != nil {
		return nil, err
	}
	if s.updates == nil {
		return &yourspotifyv1.GetUpdateStatusResponse{}, nil
	}
	status := s.updates.Status()
	return &yourspotifyv1.GetUpdateStatusResponse{
		Enabled: true, LatestVersion: status.Release.Version, ReleaseUrl: status.Release.URL,
		PublishedAt: timestamp(status.Release.PublishedAt), CheckedAt: timestamp(status.CheckedAt),
		FailedAt: timestamp(status.FailedAt),
	}, nil
}
