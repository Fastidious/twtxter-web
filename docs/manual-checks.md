# Manual checks on twtxter.com

What the automated suites can't cover: they need real devices, Apple's and
the chat services' servers, and DNS. Do them on the live pod at
https://twtxter.com, signed in as the admin.

## Before you start

- [ ] **A second account.** Settings → Account → Invites → **Invite someone**.
  Open the link in a private window and register a test account: the push and
  unfurl checks need someone to mention you.
- [ ] **A test domain that isn't in the server's Caddyfile.** Sites named
  there (collantes.us, naganu.com, …) are served by Caddy itself and never
  reach the pod. Give it an A record for 167.233.98.170 and **no AAAA
  record**: the server has no IPv6, and Let's Encrypt would try it first and
  fail.

## 1. Passkeys in Safari

- [ ] **Mac:** Settings → Account → Passkeys → **Add a passkey**, confirm
  with Touch ID. It shows in the list.
- [ ] Sign out. On the sign-in page, click the nick field: Safari offers the
  passkey as autofill, and choosing it signs you in with nothing typed.
- [ ] Sign out again, and sign in with the **Sign in with a passkey** button.
- [ ] **iPhone:** iCloud Keychain syncs the passkey, so do the two sign-ins
  above in Safari on the phone.

## 2. Push on iOS (16.4 or later)

- [ ] In Safari on the iPhone, open twtxter.com, then Share → **Add to Home
  Screen**.
- [ ] Open it from the Home Screen icon and sign in. The installed app keeps
  its own sign-in, apart from Safari's.
- [ ] Settings → Notifications → turn on **Mentions and replies** and allow
  notifications. Tap **Test**: a notification arrives.
- [ ] Leave the app (Home Screen, or lock the phone). From the test account,
  post `@yournick hello`. A notification arrives within seconds; tapping it
  opens the twt.
- [ ] With the app open in front of you, get mentioned again: no
  notification, only the update in the app.
- [ ] **The icon's count.** Leave the app with no mentions unread, and get
  mentioned twice from the test account: the Home Screen icon shows 1, then
  2. Open the app and read both: the count goes, and so do the
  notifications in Notification Center.
- [ ] **Coming back.** Lock the phone for a few minutes while the test
  account posts. Open the app again: within seconds the timeline shows a
  "N new twts" pill, and its rows don't move until you tap it.
- [ ] **Pull to refresh.** At the top of the timeline, pull down: a circle
  follows, its arrow turns amber and points up once letting go would
  refresh. Let go: it spins, and the new twts come in. The page itself
  doesn't bounce. A short pull, or one from further down the page, does
  nothing.

## 3. Slack and Discord previews

- [ ] Post one twt with an image and one without.
- [ ] On each, the link icon (or `y`) copies
  `https://twtxter.com/~nick/<hash>`.
- [ ] Paste both into Slack and into Discord. The preview shows your nick,
  the twt's text and its image; the twt without one shows your avatar.
- [ ] Paste your profile, `https://twtxter.com/~nick`, too.

Both services cache what they fetch: if a preview looks wrong after a fix,
try a new twt rather than the same link.

## 4. A custom domain

- [ ] With the A record in place: Settings → Your feed → Custom domains →
  **Add domain**. Leave the feed path at `/twtxt.txt`, or use your own.
- [ ] Add the TXT record it shows (name `_twtxter.<domain>`), then
  **Verify**.
- [ ] Open `https://<domain>/twtxt.txt`. The first visit takes a few seconds
  while Caddy gets a certificate. It's your feed, with an extra `# url` line
  for the domain.
- [ ] `https://<domain>/` redirects to twtxter.com, and
  `http://<domain>/twtxt.txt` to its https address.

(Pod admin → Domains can verify a domain without its TXT record, but leave
that for later: the TXT check is part of what's being tested.)

## Moving an existing feed here

Not needed for the checks above. To bring an existing feed, such as the one
on collantes.us, with its hashes intact:

- **Import before your first post.** Import is what keeps the old address as
  your identity, and so the old hashes. Settings → Your feed offers it only
  while your feed on the pod is still empty; once you've posted, it's gone.
- **That domain is a site in the Caddyfile,** so it needs a rule sending its
  feed path to the pod (127.0.0.1:9696) before the pod can serve it.
