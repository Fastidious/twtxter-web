package store

import (
	"context"
	"testing"
)

func TestFTSQuery(t *testing.T) {
	st := open(t, t.TempDir())
	for q, want := range map[string]string{
		"":                          "",
		"sunset":                    `"sunset"*`,
		"  two   words ":            `"two"* "words"*`,
		`"a phrase" and more`:       `"a phrase" "and"* "more"*`,
		`"unclosed phrase`:          `"unclosed phrase"`,
		`say "hi`:                   `"say"* "hi"`,
		`AND OR NOT NEAR`:           `"AND"* "OR"* "NOT"* "NEAR"*`, // words, not operators
		`col:umn ^start -x +y (z)*`: `"col:umn"* "^start"* "-x"* "+y"* "(z)*"*`,
		`... -- !!`:                 "", // nothing to find
		`""`:                        "",
		`a"b`:                       `"a""b"*`,
		"línea\u2028two":            `"línea"* "two"*`, // U+2028 is a space
		"日本語":                       `"日本語"*`,
	} {
		got := ftsQuery(q)
		if got != want {
			t.Errorf("ftsQuery(%q) = %s, want %s", q, got, want)
		}
		if got == "" {
			continue
		}
		// Whatever was typed, SQLite takes it.
		var n int
		if err := st.r.QueryRowContext(context.Background(), "SELECT count(*) FROM twts_fts WHERE twts_fts MATCH ?", got).Scan(&n); err != nil {
			t.Errorf("MATCH %s: %v", got, err)
		}
	}
}
