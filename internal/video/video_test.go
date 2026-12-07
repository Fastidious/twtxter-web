package video

import "testing"

func TestParse(t *testing.T) {
	const id = "aqz-KE-bpKQ"
	for _, c := range []struct {
		link string
		want Video // ID "" for no video
	}{
		{"https://www.youtube.com/watch?v=" + id, Video{ID: id}},
		{"https://youtube.com/watch?v=" + id + "&list=PL123&index=2", Video{ID: id}},
		{"http://m.youtube.com/watch?feature=share&v=" + id, Video{ID: id}},
		{"https://music.youtube.com/watch?v=" + id + "&si=abc", Video{ID: id}},
		{"https://WWW.YouTube.com/watch?v=" + id, Video{ID: id}},
		{"https://youtu.be/" + id, Video{ID: id}},
		{"https://youtu.be/" + id + "?si=xyz&t=90", Video{ID: id, Start: 90}},
		{"https://www.youtube.com/watch?v=" + id + "&t=1m30s", Video{ID: id, Start: 90}},
		{"https://www.youtube.com/watch?v=" + id + "&t=1h2m3s", Video{ID: id, Start: 3723}},
		{"https://www.youtube.com/watch?v=" + id + "&t=45s", Video{ID: id, Start: 45}},
		{"https://www.youtube.com/watch?v=" + id + "#t=2m", Video{ID: id, Start: 120}},
		{"https://www.youtube.com/embed/" + id + "?start=30", Video{ID: id, Start: 30}},
		{"https://www.youtube-nocookie.com/embed/" + id, Video{ID: id}},
		{"https://www.youtube.com/live/" + id + "?feature=shared", Video{ID: id}},
		{"https://www.youtube.com/shorts/" + id, Video{ID: id, Vertical: true}},
		{"https://youtube.com/shorts/" + id + "/", Video{ID: id, Vertical: true}},
		// A start that isn't one starts at the beginning.
		{"https://youtu.be/" + id + "?t=1m30", Video{ID: id}},
		{"https://youtu.be/" + id + "?t=soon", Video{ID: id}},
		{"https://youtu.be/" + id + "?t=-5", Video{ID: id}},
		{"https://youtu.be/" + id + "?t=99999999999999999999h", Video{ID: id}},

		{"https://www.youtube.com/playlist?list=PL123", Video{}},
		{"https://www.youtube.com/embed/videoseries?list=PL123", Video{}},
		{"https://www.youtube.com/@BlenderOfficial", Video{}},
		{"https://www.youtube.com/results?search_query=twtxt", Video{}},
		{"https://www.youtube.com/watch?v=short", Video{}},
		{"https://www.youtube.com/watch?v=" + id + "x", Video{}},
		{"https://www.youtube.com/watch?v=aqz-KE<bpKQ", Video{}},
		{"https://youtu.be/" + id + "/more", Video{}},
		{"https://youtube.com.evil.example/watch?v=" + id, Video{}},
		{"https://notyoutube.com/watch?v=" + id, Video{}},
		{"https://www.youtube.com:8443/watch?v=" + id, Video{}},
		{"ftp://www.youtube.com/watch?v=" + id, Video{}},
		{"gemini://youtu.be/" + id, Video{}},
		{"https://vimeo.com/123456", Video{}},
	} {
		got, ok := Parse(c.link)
		if c.want.ID == "" {
			if ok {
				t.Errorf("%s: %+v, want no video", c.link, got)
			}
			continue
		}
		c.want.Provider = YouTube
		if !ok || got != c.want {
			t.Errorf("%s: %+v %v, want %+v", c.link, got, ok, c.want)
		}
	}
}

func TestAddresses(t *testing.T) {
	v := Video{Provider: YouTube, ID: "aqz-KE-bpKQ"}
	if got := v.Thumb(); got != "https://i.ytimg.com/vi/aqz-KE-bpKQ/hqdefault.jpg" {
		t.Errorf("thumb: %s", got)
	}
	if got := v.OEmbed(YouTubeOEmbed); got != "https://www.youtube.com/oembed?format=json&url=https%3A%2F%2Fwww.youtube.com%2Fwatch%3Fv%3Daqz-KE-bpKQ" {
		t.Errorf("oembed: %s", got)
	}
}
