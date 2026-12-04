// Command emojijson writes the composer's emoji table from twtxter's emoji
// package (gemoji): web/src/lib/emoji/data.json. Run it with `make emoji`.
package main

import (
	"encoding/json"
	"flag"
	"log"
	"os"

	"git.mills.io/fastidious/twtxter-web/internal/api"
	"git.mills.io/fastidious/twtxter/emoji"
)

func main() {
	out := flag.String("out", "web/src/lib/emoji/data.json", "output file")
	flag.Parse()
	var all []api.Emoji
	for _, e := range emoji.All() {
		all = append(all, api.Emoji{Char: e.Char, Name: e.Name, Codes: e.Codes})
	}
	b, err := json.Marshal(all)
	if err != nil {
		log.Fatal(err)
	}
	if err := os.WriteFile(*out, b, 0o644); err != nil {
		log.Fatal(err)
	}
	log.Printf("emojijson: %d emoji, %d KB", len(all), len(b)/1024)
}
