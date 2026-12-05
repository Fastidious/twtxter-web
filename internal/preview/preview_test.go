package preview

import (
	"net/url"
	"strings"
	"testing"
)

func TestParse(t *testing.T) {
	base, _ := url.Parse("https://www.example.org/posts/1")
	for _, tc := range []struct {
		name, page string
		want       Card
	}{
		{
			name: "OpenGraph",
			page: `<html><head><meta property="og:title" content="A title"><meta property="og:description" content="What it says">
				<meta property="og:site_name" content="Example"><meta property="og:image" content="/img/a.png"></head><body>`,
			want: Card{Site: "Example", Title: "A title", Description: "What it says", Image: "https://www.example.org/img/a.png"},
		},
		{
			name: "title and description, the site from the host",
			page: `<head><title>  Plain
				page </title><meta name="description" content="Its description"></head>`,
			want: Card{Site: "example.org", Title: "Plain page", Description: "Its description"},
		},
		{
			name: "OpenGraph wins over twitter, whichever comes first",
			page: `<head><meta name="twitter:title" content="Twitter's"><meta name="twitter:description" content="Twitter's text">
				<meta property="og:title" content="OpenGraph's"><title>The title</title></head>`,
			want: Card{Site: "example.org", Title: "OpenGraph's", Description: "Twitter's text"},
		},
		{
			name: "the first og:title counts",
			page: `<head><meta property="og:title" content="First"><meta property="og:title" content="Second"></head>`,
			want: Card{Site: "example.org", Title: "First"},
		},
		{
			name: "name=og:title, as some pages write it",
			page: `<head><meta name="og:title" content="Named"></head>`,
			want: Card{Site: "example.org", Title: "Named"},
		},
		{
			name: "entities decoded once",
			page: `<head><title>Fish &amp; chips</title><meta property="og:description" content="Use &amp;lt;b&amp;gt; for bold"></head>`,
			want: Card{Site: "example.org", Title: "Fish & chips", Description: "Use &lt;b&gt; for bold"},
		},
		{
			name: "only http(s) images",
			page: `<head><title>T</title><meta property="og:image" content="javascript:alert(1)"></head>`,
			want: Card{Site: "example.org", Title: "T"},
		},
		{
			name: "the secure image first",
			page: `<head><title>T</title><meta property="og:image" content="http://cdn.example/a.png"><meta property="og:image:secure_url" content="https://cdn.example/a.png"></head>`,
			want: Card{Site: "example.org", Title: "T", Image: "https://cdn.example/a.png"},
		},
		{
			name: "nothing read past the head",
			page: `<head><title>Head</title></head><body><meta property="og:title" content="Body"><title>Later</title>`,
			want: Card{Site: "example.org", Title: "Head"},
		},
		{
			name: "no head at all",
			page: `<body><title>Late</title>`,
			want: Card{Site: "example.org"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := Parse(base, strings.NewReader(tc.page)); got != tc.want {
				t.Errorf("got  %+v\nwant %+v", got, tc.want)
			}
		})
	}
}

func TestParseCuts(t *testing.T) {
	base, _ := url.Parse("https://example.org/")
	long := strings.Repeat("é", 500)
	c := Parse(base, strings.NewReader(`<head><title>`+long+`</title><meta name="description" content="`+long+`"></head>`))
	if n := len([]rune(c.Title)); n != 200 || !strings.HasSuffix(c.Title, "…") {
		t.Errorf("title: %d runes, %q…", n, c.Title[:10])
	}
	if n := len([]rune(c.Description)); n != 300 {
		t.Errorf("description: %d runes", n)
	}
}
