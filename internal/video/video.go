// Package video tells the links a twt shows as a video in place of a link
// card: YouTube's, for now. The client plays one only when the reader
// asks: until then it shows the video's still, through the pod's image
// proxy, and the reader's browser asks the video's site for nothing.
package video

import (
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

// YouTube is the provider of YouTube's videos.
const YouTube = "youtube"

// YouTubeOEmbed is where YouTube describes a video: its title and channel.
// A server gets them there whatever its country: its pages show a server
// in Europe a cookie consent page instead.
const YouTubeOEmbed = "https://www.youtube.com/oembed"

// Video is the video a link plays.
type Video struct {
	Provider string
	ID       string
	// Start is where the link starts the video, in seconds (its t=).
	Start int
	// Vertical is a 9:16 video: a YouTube Short.
	Vertical bool
}

// youTubeID is what a YouTube video's ID looks like.
var youTubeID = regexp.MustCompile(`^[A-Za-z0-9_-]{11}$`)

// youTubeHosts serve a video's page, or its player, at a path naming it.
var youTubeHosts = map[string]bool{
	"youtube.com": true, "www.youtube.com": true, "m.youtube.com": true, "music.youtube.com": true,
	"youtube-nocookie.com": true, "www.youtube-nocookie.com": true,
}

// Parse reports the video a link plays, if it plays one: a YouTube
// video's page (watch?v=, /shorts/, /live/), its short link (youtu.be) or
// its player (/embed/). A playlist, a channel or a search plays none.
func Parse(link string) (Video, bool) {
	u, err := url.Parse(link)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Port() != "" {
		return Video{}, false
	}
	host := strings.ToLower(u.Hostname())
	seg := strings.Split(strings.Trim(u.Path, "/"), "/")
	v := Video{Provider: YouTube}
	switch {
	case host == "youtu.be" || host == "www.youtu.be":
		if len(seg) == 1 {
			v.ID = seg[0]
		}
	case youTubeHosts[host]:
		switch {
		case len(seg) == 1 && seg[0] == "watch":
			v.ID = u.Query().Get("v")
		case len(seg) == 2 && seg[0] == "shorts":
			v.ID, v.Vertical = seg[1], true
		case len(seg) == 2 && (seg[0] == "live" || seg[0] == "embed" || seg[0] == "v"):
			v.ID = seg[1]
		}
	}
	// A playlist's player is /embed/videoseries, which looks like an ID.
	if !youTubeID.MatchString(v.ID) || v.ID == "videoseries" {
		return Video{}, false
	}
	q := u.Query()
	t := q.Get("t")
	if t == "" {
		t = q.Get("start")
	}
	if t == "" && strings.HasPrefix(u.Fragment, "t=") {
		t = u.Fragment[2:]
	}
	v.Start = seconds(t)
	return v, true
}

// Thumb is the video's still. YouTube has this size for every video, as
// 4:3 with black bars around a 16:9 picture (or either side of a Short's),
// which the client crops away.
func (v Video) Thumb() string {
	return "https://i.ytimg.com/vi/" + v.ID + "/hqdefault.jpg"
}

// OEmbed is the address at endpoint (YouTubeOEmbed, but for tests) that
// describes the video.
func (v Video) OEmbed(endpoint string) string {
	q := url.Values{"format": {"json"}, "url": {"https://www.youtube.com/watch?v=" + v.ID}}
	return endpoint + "?" + q.Encode()
}

// seconds reads a YouTube start time: "90", "90s", "1m30s" or "1h2m3s".
// Anything else starts at the beginning.
func seconds(s string) int {
	if n, err := strconv.Atoi(s); err == nil {
		return max(0, min(n, maxStart))
	}
	total, n, digits := 0, 0, false
	for _, r := range s {
		switch {
		case r >= '0' && r <= '9':
			n, digits = n*10+int(r-'0'), true
			if n > maxStart {
				return 0
			}
			continue
		case r == 'h' && digits:
			total += n * 3600
		case r == 'm' && digits:
			total += n * 60
		case r == 's' && digits:
			total += n
		default:
			return 0
		}
		n, digits = 0, false
	}
	if digits || total > maxStart {
		return 0
	}
	return total
}

// maxStart is the latest start a link may ask for: a day in.
const maxStart = 24 * 3600
