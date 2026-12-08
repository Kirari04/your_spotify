package spotify

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
)

const albumPageSize = 50
const maxAlbumPages = 20

// AlbumTracks reads a full release in provider order. Rebuild pagination
// locally, since the provider's next URL is untrusted.
func (c *Client) AlbumTracks(ctx context.Context, userID, albumID string) ([]Track, error) {
	out := []Track{}
	for page := range maxAlbumPages {
		var result struct {
			Items []Track `json:"items"`
			Next  string  `json:"next"`
		}
		path := fmt.Sprintf("/albums/%s/tracks?limit=%d&offset=%d", url.PathEscape(albumID), albumPageSize, page*albumPageSize)
		err := c.Do(ctx, userID, http.MethodGet, path, nil, &result, RequestOptions{Source: SourceAlbums, NoRetry429: true})
		if err != nil {
			return nil, err
		}
		if result.Items == nil || len(result.Items) > albumPageSize || (result.Next != "" && len(result.Items) != albumPageSize) {
			return nil, fmt.Errorf("%w: incomplete album track page", errInvalidResponse)
		}
		for _, track := range result.Items {
			if track.ID == "" || track.DurationMS < 0 || track.DiscNumber < 0 || track.TrackNumber < 0 {
				return nil, fmt.Errorf("%w: invalid album track", errInvalidResponse)
			}
			out = append(out, track)
		}
		if result.Next == "" {
			return out, nil
		}
	}
	return nil, fmt.Errorf("%w: album tracklist exceeds %d tracks", errInvalidResponse, maxAlbumPages*albumPageSize)
}
