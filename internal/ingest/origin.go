package ingest

import (
	"net/url"
	"strings"
)

// CanonicalOrigin groups known service aliases without rewriting durable snapshots or exclusion keys.
func CanonicalOrigin(origin string) string {
	origin = strings.TrimSpace(origin)
	switch strings.ToLower(origin) {
	case "spotify.com", "www.spotify.com", "open.spotify.com", "spotify":
		return "Spotify"
	case "navidrome":
		return "Navidrome"
	case "youtube.com", "www.youtube.com", "youtube":
		return "YouTube"
	case "music.youtube.com", "youtube music":
		return "YouTube Music"
	case "bandcamp.com", "bandcamp":
		return "Bandcamp"
	case "music.apple.com", "apple_music", "apple music":
		return "Apple Music"
	case "last.fm", "lastfm":
		return "Last.fm"
	case "libre.fm", "librefm":
		return "Libre.fm"
	case "soundcloud.com", "soundcloud":
		return "SoundCloud"
	}
	return origin
}

// ListenOrigin reads service evidence without changing stored client grouping or occurrence identity.
// Older receipts may only carry Client; normalization is always a read projection.
func ListenOrigin(s Snapshot) string {
	for _, value := range []string{s.MusicService, s.MusicServiceName, s.MediaPlayer, s.OriginalSubmissionClient, s.SubmissionClient, s.Client} {
		if strings.TrimSpace(value) != "" {
			return CanonicalOrigin(value)
		}
	}
	return ""
}

// SafeOriginURL retains a bounded HTTP(S) reference, never userinfo, query credentials or fragments.
// Rejecting oversized input avoids turning a truncated URL into a different resource.
func SafeOriginURL(raw string) string {
	if len(raw) > 2048 {
		return ""
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Hostname() == "" || u.Opaque != "" {
		return ""
	}
	u.User = nil
	u.RawQuery = ""
	u.ForceQuery = false
	u.Fragment = ""
	u.RawFragment = ""
	clean := u.String()
	if len(clean) > 2048 {
		return ""
	}
	return clean
}
