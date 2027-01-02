# The API

A script or an app can use a twtxterd pod as you: post, attach images,
read, follow. It sends JSON over HTTPS with a token of its own, which you
approve in the browser and can take back at any time. Your password never
leaves the browser. twtxter connects this way too.

The API has no version of its own, and it can change from one twtxterd
release to the next. Ignore fields you don't know. `GET /api/session` tells
which release a pod runs, in `pod.version`. The full contract, every field
explained, is in [internal/api](../internal/api).

The examples are for bash, with curl and [jq](https://jqlang.org), and
start with your pod's address:

```sh
POD=https://pod.example.com
```

## Get a token

Ask to connect, giving a name that you'll recognise in Settings:

```sh
req=$(curl -sS "$POD/api/connect" \
  -H 'Content-Type: application/json' -d '{"name":"my script"}')
jq -r '"Open \(.url) and check that it shows \(.code)"' <<<"$req"
```

Open the link in a browser where you're signed in, compare the code and
approve. The request lasts ten minutes. Meanwhile, ask every five seconds
(the answer's `interval`) whether it was approved, then keep the token in a
file only you can read:

```sh
device=$(jq '{deviceCode}' <<<"$req")
while
  ans=$(curl -sS "$POD/api/connect/poll" \
    -H 'Content-Type: application/json' -d "$device")
  [ "$(jq -r .pending <<<"$ans")" = true ]
do sleep 5; done
(umask 077; jq -r '.token // empty' <<<"$ans" > ~/.twtxterd-token)
```

The pod gives the token **once**, with your `nick` and `feedUrl`. If you
lose it, connect again. Denied requests answer `connect_denied`, and late
ones `connect_expired`.

From then on, every request carries the token:

```sh
TOKEN=$(cat ~/.twtxterd-token)
curl -sS "$POD/api/session" -H "Authorization: Bearer $TOKEN" | jq .user.nick
```

Whoever has the token can post as you, so keep it out of repositories and
shared scripts. It stops working when you disconnect the app in Settings,
change or reset your password, or leave it unused for 90 days. An app can
also disconnect itself, with `DELETE /api/apps/current`.

## Post

```sh
curl -sS "$POD/api/twts" -H "Authorization: Bearer $TOKEN" \
  -H 'Content-Type: application/json' -d '{"text":"Hello from a script"}'
```

The pod answers `201` with the twt: its `hash`, its text as the feed has it
(`raw`) and more. To post text from a variable, let jq quote it:

```sh
jq -n --arg text "$text" '{text: $text}' |
  curl -sS "$POD/api/twts" -H "Authorization: Bearer $TOKEN" \
    -H 'Content-Type: application/json' -d @-
```

| Field | What it does |
|---|---|
| `text` | The twt, in Markdown. `\n` breaks the line. Optional with images. |
| `replyTo` | The hash of the twt it answers. The pod adds the `(#hash)` and a mention of its author, unless that's you. |
| `branch` | `true` starts a sub-thread under that twt, instead of going on with its conversation. |
| `whole` | `true` when a reply's `text` already starts with the mentions you want: the pod adds only the `(#hash)`. |
| `picked` | Feeds for the mentions in `text`, by nick: `{"ada": "https://pod.example.com/~ada/twtxt.txt"}`. |
| `images` | Up to 4 uploads, in order. See [Images](#images). |

A plain `@nick` becomes a mention by itself when you follow that feed and
no other feed the pod knows has that nick. Otherwise name the feed in
`picked`, or write `@<nick url>` yourself.

If you hold new twts for a while before they're published (Settings),
those from an app wait too, and the answer has `state.held.releaseAt`.
`POST /api/holds/release` publishes them now.

## Images

Upload the file first, as multipart form data named `file`, then post with
the `id` you get:

```sh
id=$(curl -sS "$POD/api/uploads" -H "Authorization: Bearer $TOKEN" \
  -F file=@lake.jpg | jq -r .id)

jq -n --arg id "$id" '{
  text: "Morning walk",
  images: [{uploadId: $id, alt: "The lake at dawn"}]
}' | curl -sS "$POD/api/twts" -H "Authorization: Bearer $TOKEN" \
  -H 'Content-Type: application/json' -d @-
```

- JPEG, PNG, GIF and WebP, up to 10 MB and 40 megapixels. The pod turns
  the image upright, strips its metadata (where it was taken, too), makes
  it at most 2048 pixels a side and encodes it again.
- `alt` describes the image for people who can't see it, in up to 1000
  characters.
- **Attach uploads with `images`.** The pod deletes those attached to no
  twt after a day, even if a twt's text has their address.
- An image that's elsewhere on the web needs no upload: write
  `![alt](https://…)` in the text.
- 20 uploads at once, then one every 6 seconds, counted together with
  those you make on the web.

Pods running v0.3.10 or earlier refuse uploads from apps, with
`app_not_allowed`.

## Edit and delete

```sh
curl -sS -X PATCH "$POD/api/twts/$HASH" -H "Authorization: Bearer $TOKEN" \
  -H 'Content-Type: application/json' -d '{"text":"Hello again","whole":true}'

curl -sS -X DELETE "$POD/api/twts/$HASH" -H "Authorization: Bearer $TOKEN"
```

An edit replaces the whole text, images included: to keep them, leave
their `![alt](url)` lines in. With `whole`, `text` is all of the twt but
the `(#hash)` it answers. Without it, a reply keeps the mentions it starts
with. A twt's hash comes from its text, so **an edited twt has a new
hash**: use the one in the answer. Archived twts can't be edited or
deleted.

## Read

| Request | Answer |
|---|---|
| `GET /api/timeline` | Twts of the feeds you follow |
| `GET /api/unread` | Those you haven't read in your timeline, your mentions and the pod's list |
| `GET /api/mentions` | Twts that mention you or answer yours |
| `GET /api/bookmarks` | Your bookmarks |
| `GET /api/pod` | Twts of everyone on the pod |
| `GET /api/search?q=` | What a search finds: words, `#tags`, `from:nick`, dates |
| `GET /api/twts/{hash}` | One twt |
| `GET /api/threads/{hash}` | The whole conversation a twt is in |
| `GET /api/following` | The feeds you follow |
| `GET /api/feeds/{id}` | A feed's profile |
| `GET /api/feeds/{id}/twts` | A feed's twts; `?archive=1` for its archived ones |
| `POST /api/feeds/lookup` | A feed's profile, and so its `id`, from `{"url": …}` |
| `GET /api/counts` | How many unread twts you have |

Lists of twts come in pages, newest first, as `{"items": […], "next": "…"}`.
For the next page, ask again with `?before=` and the value of `next`. The
last page has no `next`. `/api/timeline` and `/api/pod` take
`?view=grouped`, for one item per conversation.

```sh
curl -sS "$POD/api/mentions" -H "Authorization: Bearer $TOKEN" |
  jq -r '.items[] | "\(.feed.nick): \(.snippet)"'
```

In a twt, `raw` is the text as its feed has it, `snippet` is one plain line
of it, and `body` is the rich text the web app draws. Times are in Unix
milliseconds.

What the people on the pod publish needs no token:
`GET /api/public/users/{nick}`, `GET /api/public/users/{nick}/twts` and
`GET /api/public/twts/{hash}`.

## Follow, mark and mute

| Request | What it does |
|---|---|
| `POST /api/follows` | Follows the feed at `{"url": …}`, with a `nick` of your own for it if you like |
| `PATCH /api/follows/{id}` | Changes your `nick` for it |
| `DELETE /api/follows/{id}` | Unfollows it |
| `PUT`, `DELETE /api/twts/{hash}/read` | Marks a twt read or unread |
| `POST /api/read` | Marks up to 500 twts, `{"hashes": […]}`, or a list, `{"view": "timeline"}` |
| `PUT`, `DELETE /api/twts/{hash}/bookmark` | Bookmarks a twt, or not |
| `PUT`, `DELETE /api/mutes/{id}` | Mutes or unmutes a feed |
| `PUT`, `DELETE /api/threads/{hash}/mute` | Mutes or unmutes a conversation |
| `GET`, `PUT /api/me/profile` | Your feed's description, links and choices. A `PUT` replaces them all: send back what you got, changed. A link's `verified` is the pod's to say, and ignored in a `PUT` |

`{id}` is a feed's number on this pod, the `id` of any `feed` you get.

## Live events and sync

`GET /api/events` is a stream of
[server-sent events](https://developer.mozilla.org/en-US/docs/Web/API/Server-sent_events):
`twts.new`, `mention`, `counts` and others, with a `ping` every 25 seconds.
They're listed in [events.go](../internal/api/events.go).

```sh
curl -sSN "$POD/api/events" -H "Authorization: Bearer $TOKEN"
```

An app that keeps its own copy of your timeline, as twtxter does, asks
`GET /api/sync` for what changed since it last did. See
[sync.go](../internal/api/sync.go).

## Errors

Errors are [RFC 9457](https://www.rfc-editor.org/rfc/rfc9457) problems. Go
by the `code`; `detail`, when there is one, is a sentence to show people:

```json
{
  "type": "about:blank",
  "title": "Too many uploads",
  "status": 429,
  "detail": "Wait a few seconds, then try again.",
  "code": "rate_limited"
}
```

| Status | `code` | Why |
|---|---|---|
| 400 | `bad_json`, `no_file` | The body isn't the JSON, or the upload, it should be |
| 401 | `app_disconnected` | The token doesn't work any more: connect again |
| 401 | `signed_out` | The request has no token |
| 403 | `app_not_allowed` | Apps can't do that |
| 404 | `not_found` | No such twt or feed, or the twt isn't yours to change |
| 413 | `too_large` | JSON over 64 KB, or an image over 10 MB |
| 415 | `json_only`, `unsupported_type` | No `Content-Type: application/json`, or not an image the pod takes |
| 422 | `empty_twt`, `bad_image`, `bad_images` | Nothing to post, a damaged image, or an upload that isn't there or isn't yours |
| 429 | `rate_limited` | Too many requests: wait the seconds `Retry-After` says |
| 500 | `internal` | Something went wrong on the pod |

## What apps can't do

A token can't change your password, passkeys, settings, avatar or domains,
import a feed, send invites, connect or list other apps, or do anything as
an admin, even when you are one.
