-- The pages profiles link to, and what each says is its owner's too: the
-- addresses it links with rel="me". A profile's link is verified while its
-- page names the profile among them.
CREATE TABLE link_mes (
	url TEXT PRIMARY KEY,
	mes TEXT NOT NULL DEFAULT '[]', -- JSON, full addresses
	checked_at INTEGER NOT NULL,
	-- When the page last answered: a page that's down keeps what it said
	-- for a while. 0 is never.
	ok_at INTEGER NOT NULL DEFAULT 0
) WITHOUT ROWID;
