package api

// The rich text of a twt is a small tree that the web client renders into
// elements, never into HTML strings. The server builds it from twtxt's
// tokenizer, with mentions resolved to feeds and images pointed at the image
// proxy.
//
// In TypeScript these are discriminated unions on "t"; tygo skips this file
// and tygo.yaml carries the hand-written unions, so keep the two in step.

// Inline style bits for Inline.S.
const (
	StyleBold   = 1
	StyleItalic = 2
	StyleStrike = 4
)

// Block is a paragraph ("p", C), a quote ("quote", B), a bulleted list
// ("ul", Items) or a fenced code block ("code", Text).
type Block struct {
	T     string     `json:"t"`
	C     []Inline   `json:"c,omitempty"`
	B     []Block    `json:"b,omitempty"`
	Items [][]Inline `json:"items,omitempty"`
	Text  string     `json:"text,omitempty"`
}

// Inline is one run of text inside a block:
//
//	text     V, S
//	br       a line break inside the paragraph
//	mention  Nick, URL, FeedID, Handle, Ambiguous
//	tag      V (without #), URL
//	link     Text, Href, S
//	img      Alt, Title, Src (proxied), Orig (as written), Width, Height
//	code     V
type Inline struct {
	T         string `json:"t"`
	V         string `json:"v,omitempty"`
	S         int    `json:"s,omitempty"`
	Nick      string `json:"nick,omitempty"`
	URL       string `json:"url,omitempty"`
	FeedID    int64  `json:"feedId,omitempty"`
	Handle    string `json:"handle,omitempty"`
	Ambiguous bool   `json:"ambiguous,omitempty"`
	Text      string `json:"text,omitempty"`
	Href      string `json:"href,omitempty"`
	Alt       string `json:"alt,omitempty"`
	Title     string `json:"title,omitempty"`
	Src       string `json:"src,omitempty"`
	Orig      string `json:"orig,omitempty"`
	// Width and Height of an image, when the pod knows them (its own
	// uploads), so the image keeps its space before it loads.
	Width  int `json:"width,omitempty"`
	Height int `json:"height,omitempty"`
}
