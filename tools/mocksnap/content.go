package main

import "time"

// The fixtures give the edge cases (two xuus, a deep branched thread, a
// missing parent, Markdown, a bot, a moved and a dead feed). This adds a
// small home pod and enough everyday chatter for the prototype to look
// lived-in. Everyone here is fictional.

const podURL = "https://home.example"

// extraFeed is a feed added on top of the fixtures.
type extraFeed struct {
	id, nick, url, desc string
	links               [][2]string
	follows             []string // ids of feeds it follows
	followed            bool     // the viewer follows it
}

var extraFeeds = []extraFeed{
	{id: "juniper", nick: "juniper", url: podURL + "/~juniper/twtxt.txt", desc: "Houseplants, bad puns, good bread. Running this little pod.", follows: []string{"me", "oskar", "mika", "wren", "lyse"}, followed: true,
		links: [][2]string{{"Garden", "https://garden.example"}}},
	{id: "oskar", nick: "oskar", url: podURL + "/~oskar/twtxt.txt", desc: "Shell scripts and slow mornings.", follows: []string{"juniper", "mika", "movq", "tomas"}, followed: true},
	{id: "mika", nick: "mika", url: podURL + "/~mika/twtxt.txt", desc: "Formerly self-hosted from a closet. Cycling, maps, tea.", follows: []string{"juniper", "oskar", "lin", "wren"}, followed: true},
	{id: "wren", nick: "wren", url: podURL + "/~wren/twtxt.txt", desc: "Allotment notes and the occasional photo.", follows: []string{"juniper", "mika", "lin"}},
	{id: "tomas", nick: "tomas", url: "https://notes.tomas.example/twtxt.txt", desc: "Notes, links and long reads.", follows: []string{"prologic", "oskar", "lin"}, followed: true,
		links: [][2]string{{"Blog", "https://notes.tomas.example"}}},
	{id: "lin", nick: "lin", url: "gemini://lin.example/twtxt.txt", desc: "Gemlog in a capsule. Bicycles and rivers.", follows: []string{"mika", "tomas"}, followed: true},
}

// extraTwt is written like the fixtures': {{h:name}} is the hash of a named
// twt, {{m:id}} a mention of a feed.
type extraTwt struct {
	who  string
	ago  time.Duration
	name string
	text string
	tz   int
}

const (
	h = time.Hour
	m = time.Minute
)

var extraTwts = []extraTwt{
	{who: "oskar", ago: 9 * h, name: "script", text: "Wrote a tiny shell script that turns my reading notes into twts:  ```sh tail -n1 notes.md | sed 's/^- //' | twt ```  Plain text all the way down. #shell"},
	{who: "wren", ago: 8*h + 30*m, name: "quoteit", text: "This is the energy I want to bring into next year → " + podURL + "/~oskar/{{h:script}}"},
	{who: "juniper", ago: 7 * h, name: "plant", text: "Spent the morning re-potting the monstera. It now has *opinions* about which window it lives in. 🌿"},
	{who: "mika", ago: 6 * h, name: "qa", text: "What's everyone using to publish their twtxt feed these days? Mine lives on a Raspberry Pi in the hall closet, behind Caddy. It works, but I'm curious what else is out there. #selfhosting"},
	{who: "juniper", ago: 5*h + 40*m, name: "qa1", text: "(#{{h:qa}}) {{m:mika}} Right here on the pod, honestly. It serves my feed, so there's nothing to publish: I just write."},
	{who: "oskar", ago: 5*h + 20*m, name: "qa2", text: "(#{{h:qa}}) {{m:mika}} A git repo on Codeberg Pages. Every twt is a commit, which is either beautiful or deranged."},
	{who: "tomas", ago: 5 * h, name: "qa3", text: "(#{{h:qa}}) {{m:mika}} rsync to a tiny VPS from a post hook. Boring and bulletproof."},
	{who: "me", ago: 4*h + 30*m, name: "qa4", text: "(#{{h:qa}}) {{m:oskar}}, re: > A git repo on Codeberg Pages. Every twt is a commit, which is either beautiful or deranged.  Beautiful. `git log` as an archive is a lovely idea."},
	{who: "oskar", ago: 4 * h, name: "qa5", text: "(#{{h:qa1}}) {{m:juniper}} Wait, so a pod user never has to think about hooks at all? That's the whole pitch, right there."},
	{who: "juniper", ago: 3*h + 50*m, name: "qa6", text: "(#{{h:qa1}}) {{m:oskar}} Never. Write, send, it's live. I mirror everyone's feeds to a second box as a backup, that's all."},
	{who: "lin", ago: 4 * h, name: "lin1", tz: 2, text: "Gemlog updated: a week of cycling along the Danube, written entirely offline and synced from a café. gemini://lin.example/gemlog/danube.gmi"},
	{who: "me", ago: 3*h + 10*m, name: "ada1", text: "Moved onto the home pod today. Same feed URL as before, so every old thread still lines up. The reading pane on a wide screen is *lovely*. 🎉"},
	{who: "mika", ago: 3*h + 30*m, name: "qa7", text: "(#{{h:qa}}) {{m:juniper}} {{m:oskar}} {{m:tomas}} Thank you all! Very tempted to move onto the pod and retire the closet Pi. It has been through a lot."},
	{who: "wren", ago: 2 * h, name: "qa8", text: "(#{{h:qa}}) {{m:mika}} Keep the Pi! Make it a mirror. Old hardware deserves a quiet retirement job. 🫡"},
	{who: "wren", ago: 1*h + 10*m, name: "frost", text: "First frost on the allotment this morning. The kale doesn't mind at all. ![Frost on kale leaves](" + podURL + "/media/frost.jpg \"First frost\") #allotment"},
	{who: "mika", ago: 2*h + 40*m, name: "film", text: "Rewatched Big Buck Bunny with the kids. Holds up beautifully, and it's free to share. https://www.youtube.com/watch?v=aqz-KE-bpKQ #film"},
	{who: "tomas", ago: 50 * m, name: "essay", text: "Long read, but worth it: https://essays.example/plain-text-forever, on why the boring formats outlive us all. #longread"},
	{who: "juniper", ago: 35 * m, name: "jmention", text: "{{m:me}} did the move go smoothly? Everything feels snappier from here ✨"},
	{who: "mika", ago: 20 * m, name: "hot", text: "Hot take: the best feature of twtxt is that you can read it with `curl`."},
	{who: "oskar", ago: 12 * m, name: "hot1", text: "(#{{h:hot}}) {{m:mika}} Not a hot take. A load-bearing truth."},
	{who: "lin", ago: 26 * h, name: "lin0", tz: 2, text: "Morning light on the river. Nothing else to report, and that's the best kind of day."},
}

// heldText is the viewer's twt still waiting to be published.
const heldText = "Thinking of starting a twtxt reading group: one essay a week, replies in a thread. Who's in? {{m:tomas}} {{m:mika}}"

// history makes followed feeds look lived-in: older twts, already read.
var history = []string{
	"Finally fixed the squeaky gate. Small victories.",
	"Re-reading *The Dispossessed*. It gets better every time. #books",
	"Bread experiment #4: more water, longer proof. The crumb looks promising 🍞",
	"Anyone else keep a paper notebook next to the keyboard?",
	"The rain stopped just long enough for a walk. Worth it.",
	"TIL `git worktree` exists and I've been juggling branches wrong for years.",
	"Tea, a blanket and a backlog of feeds. Perfect Sunday.",
	"New post on tending a small website like a garden: https://garden.example/posts/tending",
	"Two hours debugging a timezone issue. It was UTC. It's always UTC.",
	"Spotted a heron by the canal this morning. Patient creature. #birds",
	"Plain text is a love letter to future you.",
	"Swapped my editor font for a mono serif for a week. Reporting back: I miss nothing.",
	"Made soup from whatever was left in the fridge. Named it _Thursday_.",
	"Re-reading my old twts from a few years ago. We were all so earnest. Still are.",
	"The bike needs a new chain. A good excuse to visit the nice shop.",
	"Sourdough crackers: the discard finally has a purpose.",
	"Cleaned up my feed's metadata: a proper description and some links.",
	"The library had a book sale. I exercised zero restraint. #books",
	"Quiet day. Wrote some code, deleted more of it. Good balance.",
	"If your feed is under a megabyte, you're doing it right.",
	"Lists I keep: - books to read - books I lent out - people who still have them",
	"Fog so thick this morning the street lamps stayed on until ten.",
	"Small web, big heart.",
	"Note to self: back up the backups.",
}

// historyFeeds post the history, in turn.
var historyFeeds = []string{"prologic", "movq", "lyse", "xuu", "juniper", "oskar", "mika", "tomas", "lin", "wren"}

// bookmarked are named twts the viewer bookmarked.
var bookmarked = []string{"script", "essay"}

// previews are the link cards of the links twts carry.
var previews = map[string][3]string{ // url → site, title, description
	"https://www.youtube.com/watch?v=aqz-KE-bpKQ":                          {"YouTube", "Big Buck Bunny 60fps 4K - Official Blender Foundation Short Film", "Blender"},
	"https://essays.example/plain-text-forever":                            [3]string{"essays.example", "Plain text, forever", "Formats come and go. The ones that last are the ones you can read with nothing but your eyes."},
	"https://go.dev/doc/devel/release":                                     {"go.dev", "Release History", "This page summarizes the changes between official stable releases of Go."},
	"https://twtxt.dev/exts/twt-hash-v2.html":                              {"twtxt.dev", "Twt Hash v2", "A longer twt hash for everything written after the 2026-07-01 epoch."},
	"https://garden.example/posts/tending":                                 {"garden.example", "Tending a small website", "On weeding, pruning and leaving room for things to grow."},
	"https://movq.de/git/jenny/commit/hashv2-cutoff-date-agreed-upon-2026": {"movq.de", "jenny: hash v2 cutoff date agreed upon", "Use the agreed epoch for switching to twt hash v2."},
}
