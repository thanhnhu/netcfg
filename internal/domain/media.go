package domain

import (
	"net/url"
	"strings"
)

// MediaStatus describes the audio player. Available is false when the host is
// missing the tools needed to play anything, in which case Detail says which.
// Volume is the output level in percent, and belongs to the sound server rather
// than to the player: it survives a track ending and applies to the next one.
type MediaStatus struct {
	Available bool    `json:"available"`
	Playing   bool    `json:"playing"`
	Title     string  `json:"title,omitempty"`
	URL       string  `json:"url,omitempty"`
	Volume    int     `json:"volume"`
	Muted     bool    `json:"muted"`
	Detail    Message `json:"detail,omitempty"`
}

// MaxVolume is the loudest level the UI may ask for. The sound server accepts
// more than 100% by amplifying in software, which distorts on a small speaker.
const MaxVolume = 100

// ClampVolume keeps a requested level inside what the hardware does well.
func ClampVolume(percent int) int {
	switch {
	case percent < 0:
		return 0
	case percent > MaxVolume:
		return MaxVolume
	default:
		return percent
	}
}

// mediaHosts is the allowlist of sites a link may point at. The URL is handed
// to yt-dlp, which will fetch whatever it is given: without this an operator
// could reach the device's own network, or a local file, through the player.
var mediaHosts = map[string]bool{
	"youtube.com":       true,
	"www.youtube.com":   true,
	"m.youtube.com":     true,
	"music.youtube.com": true,
	"youtu.be":          true,
	"www.youtu.be":      true,
}

// NormalizeMediaURL validates a link from the browser and returns it stripped
// of anything the player does not need.
func NormalizeMediaURL(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", Invalid("paste a YouTube link first")
	}
	// A bare "youtu.be/xyz" parses as a path, not a host, so give it a scheme.
	if !strings.Contains(raw, "://") {
		raw = "https://" + raw
	}

	parsed, err := url.Parse(raw)
	if err != nil {
		return "", Invalid("this does not look like a link: %q", raw)
	}
	if parsed.Scheme != "https" && parsed.Scheme != "http" {
		return "", Invalid("only http and https links can be played")
	}
	if parsed.User != nil {
		return "", Invalid("links with credentials cannot be played")
	}
	if !mediaHosts[strings.ToLower(parsed.Hostname())] {
		return "", Invalid("only YouTube links can be played, not %q", parsed.Hostname())
	}
	parsed.Fragment = ""
	return parsed.String(), nil
}
