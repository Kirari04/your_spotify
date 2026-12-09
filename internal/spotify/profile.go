package spotify

import (
	"net/url"
	"strconv"
	"strings"
	"time"
)

const (
	// ProfileImageSize is the smallest edge, in pixels, wanted for the
	// account picture. The largest display is 112 CSS pixels on a 2x screen.
	ProfileImageSize = 224
	// ProfileRefreshInterval is how long a profile read stays current. Spotify
	// changes the picture URL when the account changes its picture.
	ProfileRefreshInterval = 24 * time.Hour
	// profileExpiryLead refreshes an expiring picture URL before it lapses.
	profileExpiryLead = time.Hour
	// profileRetryInterval is the shortest gap between reads while Spotify
	// keeps returning a picture URL that has expired or is about to.
	profileRetryInterval = time.Hour
)

// ProfileImage picks the account picture from the images of a profile. It
// prefers the smallest image with both edges at least minEdge pixels, then an
// image of unknown size, then the largest smaller one. Images without an
// https URL are skipped. An empty result means the account has no picture.
func ProfileImage(images []Image, minEdge int) string {
	var fit, unknown, largest *Image
	for i := range images {
		image := &images[i]
		if !httpsURL(image.URL) {
			continue
		}
		edge := min(image.Width, image.Height)
		switch {
		case image.Width <= 0 || image.Height <= 0:
			if unknown == nil {
				unknown = image
			}
		case edge >= minEdge:
			if fit == nil || edge < min(fit.Width, fit.Height) {
				fit = image
			}
		case largest == nil || edge > min(largest.Width, largest.Height):
			largest = image
		}
	}
	for _, image := range []*Image{fit, unknown, largest} {
		if image != nil {
			return image.URL
		}
	}
	return ""
}

// ProfileRefreshDue reports whether the stored profile picture should be read
// again. A zero checkedAt means the profile was never read. Signed picture
// URLs from Facebook-linked accounts expire, so those are read again shortly
// before they lapse, at most once per profileRetryInterval.
func ProfileRefreshDue(checkedAt time.Time, imageURL string, now time.Time) bool {
	if checkedAt.IsZero() {
		return true
	}
	age := now.Sub(checkedAt)
	if age >= ProfileRefreshInterval || age < 0 {
		return true
	}
	expires, ok := ImageURLExpiry(imageURL)
	return ok && age >= profileRetryInterval && !now.Before(expires.Add(-profileExpiryLead))
}

// CurrentImageURL returns the stored picture URL unless it is known to have
// expired, so the browser does not request a picture that cannot load.
func CurrentImageURL(imageURL string, now time.Time) string {
	if expires, ok := ImageURLExpiry(imageURL); ok && !now.Before(expires) {
		return ""
	}
	return imageURL
}

// ImageURLExpiry reads the expiry of a signed Facebook picture URL. CDN URLs
// carry it in the hexadecimal oe parameter and platform-lookaside URLs in the
// decimal ext parameter, both in Unix seconds. Other URLs report false.
func ImageURLExpiry(imageURL string) (time.Time, bool) {
	parsed, err := url.Parse(imageURL)
	if err != nil {
		return time.Time{}, false
	}
	host := strings.ToLower(parsed.Hostname())
	query := parsed.Query()
	var seconds int64
	switch {
	case hostWithin(host, "fbcdn.net") && query.Has("oe"):
		seconds, err = strconv.ParseInt(query.Get("oe"), 16, 64)
	case hostWithin(host, "fbsbx.com") && query.Has("ext"):
		seconds, err = strconv.ParseInt(query.Get("ext"), 10, 64)
	default:
		return time.Time{}, false
	}
	if err != nil || seconds <= 0 {
		return time.Time{}, false
	}
	return time.Unix(seconds, 0).UTC(), true
}

func hostWithin(host, domain string) bool {
	return host == domain || strings.HasSuffix(host, "."+domain)
}

func httpsURL(value string) bool {
	parsed, err := url.Parse(value)
	return err == nil && parsed.Scheme == "https" && parsed.Host != ""
}
