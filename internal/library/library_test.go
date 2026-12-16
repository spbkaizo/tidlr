package library

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/simonb/tidlr/internal/adm"
)

func TestScan(t *testing.T) {
	root := t.TempDir()
	mk := func(rel string, files ...string) {
		dir := filepath.Join(root, rel)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		for _, f := range files {
			if err := os.WriteFile(filepath.Join(dir, f), nil, 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	mk("Archive Albums/Hip-Hop/Kendrick Lamar - 2015 - To Pimp a Butterfly", "01 - Wesley's Theory.m4a")
	mk("Archive Albums/Indie/Foals - 2019 - Everything Not Saved Will Be Lost, Part 1", "01.flac")
	// No year: falls back to "Artist - Album" because it holds audio.
	mk("Archive Compilations/Electronic/Various Artists - Young Turks 2014", "01.m4a")
	// Not an album: no audio, and the name doesn't parse.
	mk("_pipes", "fixup.sh")
	mk(".hidden/Someone - 2001 - Secret", "01.m4a")

	albums, err := Scan(root)
	if err != nil {
		t.Fatalf("Scan: %v", err)
	}
	got := map[string]string{}
	for _, a := range albums {
		got[a.Artist] = a.Title
	}
	want := map[string]string{
		"Kendrick Lamar":  "To Pimp a Butterfly",
		"Foals":           "Everything Not Saved Will Be Lost, Part 1",
		"Various Artists": "Young Turks 2014",
	}
	if len(got) != len(want) {
		t.Fatalf("Scan found %v, want %v", got, want)
	}
	for artist, title := range want {
		if got[artist] != title {
			t.Errorf("%s: title %q, want %q", artist, got[artist], title)
		}
	}
}

func TestMatchReleases(t *testing.T) {
	// Folder names and ADM titles taken from a real library scan.
	albums := []Album{
		{Path: "tpab", Artist: "Kendrick Lamar", Title: "To Pimp a Butterfly"},
		{Path: "deadmau5", Artist: "deadmau5", Title: "4×4=12"},
		{Path: "roisin", Artist: "Róisín Murphy", Title: "Róisín Machine"},
		{Path: "dangelo", Artist: "D'Angelo & The Vanguard", Title: "Black Messiah"},
		{Path: "hotchip", Artist: "Hot Chip", Title: "Why Make Sense~"},
		{Path: "soul2", Artist: "Joss Stone", Title: "The Soul Sessions Vol 2"},
		{Path: "pinkfriday2", Artist: "Nicki Minaj", Title: "Pink Friday 2"},
		{Path: "rtj3", Artist: "Run the Jewels", Title: "Run the Jewels 3"},
		{Path: "tomorrows2", Artist: "Son Lux", Title: "Tomorrows II"},
		{Path: "foals1", Artist: "Foals", Title: "Everything Not Saved Will Be Lost, Part 1"},
		{Path: "bdb", Artist: "Badly Drawn Boy", Title: "It's What I'm Thinking, Part One~ Photographing Snowflakes"},
	}
	cases := []struct {
		artist, album string
		want          string // matched path, "" for no match
	}{
		{"Kendrick Lamar", "To Pimp A Butterfly", "tpab"},
		{"Deadmau5", "4 X 4 = 12", "deadmau5"},
		{"Róisín Murphy", "Roisin Machine", "roisin"},
		{"D'Angelo And The Vanguard ", "Black Messiah", "dangelo"},
		{"Hot Chip", "Why Makes Sense?", "hotchip"},
		{"Joss Stone", "Soul Sessions 2", "soul2"},
		{"Badly Drawn Boy", "It's What I'm Thinking Part 1: Photographing Snowflakes", "bdb"},
		// Sequels: close as strings, but a different album.
		{"Nicki Minaj", "Pink Friday", ""},
		{"Run The Jewels", "Run The Jewels 2", ""},
		{"Son Lux", "Tomorrows III", ""},
		{"Foals", "Everything Not Saved Will Be Lost Part 2", ""},
		// Right title, wrong artist.
		{"Kendrick Lamarr Tribute Band", "To Pimp A Butterfly", ""},
	}
	var releases []adm.Release
	for i, c := range cases {
		releases = append(releases, adm.Release{ReviewID: i + 1, Artist: c.artist, Album: c.album})
	}
	got := map[int]string{}
	for _, m := range MatchReleases(releases, albums) {
		got[m.ReviewID] = m.Path
	}
	for i, c := range cases {
		if got[i+1] != c.want {
			t.Errorf("%s — %s matched %q, want %q", c.artist, c.album, got[i+1], c.want)
		}
	}
}
