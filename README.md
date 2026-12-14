# twtxter-web

A self-hosted pod for [twtxt](https://twtxt.dev), the decentralised
microblog made of plain text files. One binary hosts the feeds of the
people on it and reads every feed they follow, in a web app that works
on phones and desktops alike. It's the web sibling of
[twtxter](https://git.mills.io/fastidious/twtxter), the terminal client,
and shares its twtxt code.

A pod is invite-only: its admins, and anyone they give invites to, bring
people in.

## Features

- **All current twtxt.dev extensions**, from twtxter's `twtxt` package:
  Twt Hash v1 and v2, Twt Subject threads, multiline twts, metadata, the
  multi-user User-Agent and Archive Feeds.
- **Your feed stays a plain file.** The pod serves it at
  `/~nick/twtxt.txt` and edits it line by line, the way twtxter edits its
  own, so whatever it doesn't change stays as it was. Follows are public
  `# follow` lines unless you choose otherwise.
- **Your own domain.** Add one in Settings, prove it's yours with a DNS TXT
  record, and it serves your feed. It can even be your feed's main
  address. An admin can also add pod domains that anyone on the pod may
  use, such as `example.com/~nick/twtxt.txt`.
- **Bring your feed along.** Import the feed you had elsewhere, with its
  archives and follows. Its address stays its identity, so its twts keep
  their hashes and conversations hold together.
- **Conversations as trees**, opened in place of the timeline, with a flat
  view a key away. Replies follow the twtxt convention, so they thread
  the same in every client.
- **Reading:** a timeline of the feeds you follow, mentions, conversations,
  the Pod tab (everyone here), bookmarks, suggestions from your follows'
  follows, full-text search, keyword and regex filters, muted feeds and
  conversations, and a "new since you left" divider. Archives load on
  demand.
- **Feeds on the web, Gemini and Gopher.** Gemini certificates are trusted
  on first use; when one changes, its feeds pause until an admin reviews it.
- **Writing:** Markdown (the yarn subset), emoji shortcodes, @-mention
  completion and images (turned upright, metadata stripped). An optional
  hold keeps a new twt off your feed for a while, so you can still fix
  or delete it.
- **Link previews, quoted twts and hover cards:** a link's card is
  fetched once by the pod, and a link to a twt shows that twt.
- **Public pages:** profiles and twt permalinks anyone can open, with
  OpenGraph tags, so links unfurl in chat apps.
- **An installable app (PWA)** that opens offline, with push notifications
  for mentions and replies.
- **Passkeys** to sign in, besides the password.
- **In your terminal too.** twtxter can connect to your account and keep
  timeline, read marks, bookmarks and follows in step with the web. You
  approve it in the browser, and can disconnect it in Settings.
- **Four themes**, light and dark each, keyboard shortcuts (`?` lists them)
  and a command palette (`⌘K`).
- **An admin page:** people (admins, invite quotas, password reset links,
  disabling and deleting accounts), invites, certificates waiting for
  review, failing feeds, domains, the publish hook's runs and the pod's
  numbers.

## Running a pod

### Build

You need Go 1.27.4 or later and Node 22.

```sh
make web build    # bin/twtxter-web, with the web client embedded
```

`make snapshot` builds release archives for Linux and macOS (amd64 and
arm64) into `dist/`.

### First run

```sh
bin/twtxter-web serve -config twtxter-web.toml
```

A pod with no accounts prints a link that creates the first one, an
admin. It works once, and only until the pod restarts. From then on,
admins invite people from Settings, or with `twtxter-web admin invite`.

### Behind Caddy

The pod speaks plain HTTP and leaves TLS to a reverse proxy.
[deploy/Caddyfile](deploy/Caddyfile) puts Caddy in front of it, with
on-demand TLS: Caddy asks the pod's `/_caddy/ask` endpoint before getting a
certificate for a name, and the pod says yes only for its own domain, its
pod domains and verified custom domains. Point a domain's DNS at the
server and Caddy takes care of the rest.

`deploy/smoke.sh` (`make smoke`) runs that setup locally, with Caddy's own
CA, and checks that only those names get certificates.

### systemd

[contrib/systemd/twtxter-web.service](contrib/systemd/twtxter-web.service)
runs the pod as its own user, with its data in `/var/lib/twtxter-web` and
the rest of the system closed to it. Its comments walk through the setup.
[contrib/config-example/twtxter-web.toml](contrib/config-example/twtxter-web.toml)
is the configuration to go with it, every setting explained.

### Docker

```sh
docker build -t twtxter-web -f deploy/Dockerfile .
docker compose -f deploy/docker-compose.yml up -d
docker compose -f deploy/docker-compose.yml logs pod   # the setup link
```

Set `public_url` in [deploy/twtxter-web.toml](deploy/twtxter-web.toml)
first.

## Configuration

A TOML file, given with `-config`. Unknown keys are refused, so a typo
never leaves a default in place quietly. `-data`, `-listen` and
`-public-url` override the file.

```toml
# Where people reach the pod, as the proxy serves it. Feed URLs, and so
# twt hashes, are built on it: don't change it once people post.
public_url = "https://pod.example.com"
listen = "127.0.0.1:8080"     # behind the proxy
data_dir = "data"
name = "twtxter"              # what the pod calls itself
# Whose X-Forwarded-For to believe: the proxy's address.
trusted_proxies = ["127.0.0.1", "::1"]

[sync]
interval = "5m"               # each feed, however many follow it
contact = "https://pod.example.com"  # in the User-Agent; public_url by default

[fetch]
allow_private = []            # private prefixes the pod may fetch from
no_previews = false           # true: never fetch the pages twts link to

[publish]
hook = ""                     # see below
timeout = "60s"
env = {}
```

The data folder holds `pod.db` (SQLite), `feeds/<id>/` (each person's
feed, archives and avatar), `media/` (uploads), `cache/` (images) and
`backups/`. The pod backs the database up there before every schema
change, and `twtxter-web backup <file>` makes a copy while it runs.

### The publish hook

An admin's shell command, run after a person's feed changes, to mirror it
elsewhere: a git push, an rsync. It runs in the feed's folder with
`TWTXTER_USER`, `TWTXTER_FEED_FILE`, `TWTXTER_FEED_DIR`,
`TWTXTER_CHANGED_FILES`, `TWTXTER_ACTION` and `TWTXTER_TWT_HASH`, and
otherwise only `PATH`, `HOME`, `LANG` and the variables in `env`.
`TWTXTER_ACTION` is `post`, `edit`, `delete`, `release`, `follow`,
`unfollow`, `metadata` or `import`. When an admin deletes an account the
hook runs once more with `remove`, in the folder above the feed's, which
is gone by then. People on the pod never run commands. Keep the
configuration file owned by root and read-only to the pod's user.

## Command line

```
twtxter-web serve                 run the pod
twtxter-web admin invite          print an invite link (-by nick: whose invite it is)
twtxter-web admin passwd <nick>   give an account a new random password, signing it out
twtxter-web admin promote <nick>  make an account an admin
twtxter-web admin demote <nick>   make an admin an ordinary account
twtxter-web admin quota <nick> <n>  let an account invite n more people
twtxter-web admin users           list the accounts
twtxter-web admin domains         list the custom domains, the pod's too
twtxter-web admin verify <host>   verify a custom domain without its DNS record
twtxter-web migrate               bring the database to this version's schema
twtxter-web backup <file>         write a copy of the database, while the pod runs
twtxter-web version               print the version
```

## Privacy

- **Readers stay private.** Images and avatars from other servers reach
  the browser through the pod's proxy, which draws them again, so those
  servers never see who reads. Its URLs are signed, so nobody can use it to
  fetch anything else.
- **The pod stays on the public internet.** It refuses to fetch private
  and loopback addresses, DNS rebinding included, unless `allow_private`
  lists them.
- **Feed owners see who follows them**, as twtxt asks. Each feed is
  fetched once per interval, however many follow it. Its User-Agent names
  the one person here who follows it, or, once several do, links to their
  list; each link works for a day. People who keep their follows private
  are never named.

## Development

```sh
make devpod     # a pod following twtxter's fixture feeds, with ada, bob and carol on it
make dev-mock   # the web client alone, on a mock API over fixture data
make check      # formatting, vet, generated types, the type check and every test
make suite      # the browser suite, against the mock or a pod
make ui-check   # widths, accessibility and keyboard checks of the running mock
make help       # every target
```

The twtxter version is the one `go.mod` names. To work on both at once,
`make work` creates a `go.work` that uses a twtxter checkout in
`../twtxter` instead (`TWTXTER=<path>` for another). Releases always build
without it.

| Package | Role |
|---|---|
| `internal/server` | HTTP: the JSON API and event stream under `/api`, feeds and custom domains, public pages, the image proxy, the admin pages |
| `internal/pod` | fetching followed feeds, publishing people's feeds, imports and the publish hook |
| `internal/ingest` | a fetched feed into what the store keeps: metadata, twts, threads and mentions |
| `internal/store` | SQLite (pure Go, FTS5), with numbered migrations embedded in the binary |
| `internal/view`, `internal/richtext` | what a person sees: feeds told apart, twts as rich text |
| `internal/api` | the JSON contract with the client; `make types` generates `web/src/api/types.gen.ts` from it |
| `internal/netguard` | keeps outgoing connections on the public internet |
| `internal/media`, `internal/preview` | uploads, and link preview cards |
| `internal/auth`, `internal/events`, `internal/config` | passwords and tokens, live updates, configuration |
| `internal/webui` | the embedded web client |
| `web` | the client: React, TypeScript, Vite, TanStack Router and Query, Tailwind |

## License

MIT. See [LICENSE](LICENSE). The composer's emoji shortcodes come from
GitHub's gemoji, by way of twtxter, also MIT: its notice is in
[web/src/lib/emoji/gemoji-license.txt](web/src/lib/emoji/gemoji-license.txt).
