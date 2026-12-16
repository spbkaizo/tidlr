// Package library indexes an existing local music collection by folder name
// and matches it against ADM releases, so albums already owned are known
// without reading any tags. Album folders are expected to be named
// "Artist - Year - Album" (anywhere under the root); folders that don't parse
// but hold audio files directly fall back to "Artist - Album".
package library

import (
	"io/fs"
	"path/filepath"
	"regexp"
	"strings"
	"unicode"

	"github.com/simonb/tidlr/internal/adm"
	"github.com/simonb/tidlr/internal/tidal"
	"golang.org/x/text/runes"
	"golang.org/x/text/transform"
	"golang.org/x/text/unicode/norm"
)

// Album is one album folder found on disk.
type Album struct {
	Path   string
	Artist string
	Title  string
}

var dirRe = regexp.MustCompile(`^(.+?) - (\d{4}) - (.+)$`)

var audioExt = map[string]bool{".flac": true, ".m4a": true, ".mp3": true, ".wav": true, ".aiff": true, ".ogg": true}

// Scan walks root and returns every album folder under it. A folder whose name
// parses as "Artist - Year - Album" is taken without reading inside it, which
// keeps a scan of a network volume to a directory listing per level.
func Scan(root string) ([]Album, error) {
	var out []Album
	seen := map[string]bool{}
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil // unreadable entry: skip it, keep scanning
		}
		name := d.Name()
		if strings.HasPrefix(name, ".") && path != root {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			if m := dirRe.FindStringSubmatch(name); m != nil && path != root {
				out = append(out, Album{Path: path, Artist: m[1], Title: m[3]})
				return filepath.SkipDir
			}
			return nil
		}
		// An audio file in a folder that didn't parse: the folder is an album
		// named "Artist - Album" (or just "Album").
		if !audioExt[strings.ToLower(filepath.Ext(name))] {
			return nil
		}
		dir := filepath.Dir(path)
		if dir == root || seen[dir] {
			return nil
		}
		seen[dir] = true
		artist, title, ok := strings.Cut(filepath.Base(dir), " - ")
		if !ok {
			artist, title = "", artist
		}
		out = append(out, Album{Path: dir, Artist: artist, Title: title})
		return nil
	})
	return out, err
}

// Match is a release found in the local collection.
type Match struct {
	ReviewID int
	Path     string
	// Score is the title similarity in [0,1]; 1 means the normalized titles
	// are identical.
	Score float64
}

const (
	// MinTitleScore is how similar titles must be once artists agree. High,
	// because one artist's albums often share words ("Damn." vs "Damn
	// Collectors Edition" is fine; "Lux" vs "Lust" is not).
	MinTitleScore = 0.85
	// MinArtistScore is how similar artist names must be when they don't
	// normalize identically ("D'Angelo And The Vanguard" vs "D'Angelo & The
	// Vanguard" match exactly anyway; this catches typos and accents).
	MinArtistScore = 0.9
)

// foldAccents strips diacritics ("Róisín" -> "Roisin") so they compare equal to
// their plain spelling instead of being dropped as punctuation.
var foldAccents = transform.Chain(norm.NFD, runes.Remove(runes.In(unicode.Mn)), norm.NFC)

// key normalizes a name for comparison: accents folded, lowercase, no
// punctuation or bracketed edition tags, "&" read as "and", and a leading "the"
// dropped.
func key(s string) string {
	if folded, _, err := transform.String(foldAccents, s); err == nil {
		s = folded
	}
	s = tidal.Normalize(strings.ReplaceAll(s, "&", " and "))
	return strings.TrimPrefix(s, "the ")
}

// similar reports whether a and b reach atLeast similarity. It first rules out
// pairs whose lengths alone cap the ratio below atLeast (ratio <= 2*shorter/total),
// which skips most of the work when comparing against every artist.
func similar(a, b string, atLeast float64) (float64, bool) {
	la, lb := len([]rune(a)), len([]rune(b))
	if la+lb > 0 && 2*float64(min(la, lb))/float64(la+lb) < atLeast {
		return 0, false
	}
	s := tidal.Similarity(a, b)
	return s, s >= atLeast
}

// MatchReleases finds which releases are already in albums. Artists must match
// (exactly after normalizing, else by MinArtistScore), then the best title
// above MinTitleScore wins.
func MatchReleases(releases []adm.Release, albums []Album) []Match {
	type entry struct {
		title string
		path  string
	}
	byArtist := map[string][]entry{}
	for _, a := range albums {
		k := key(a.Artist)
		byArtist[k] = append(byArtist[k], entry{key(a.Title), a.Path})
	}
	artists := make([]string, 0, len(byArtist))
	for k := range byArtist {
		artists = append(artists, k)
	}

	var out []Match
	for _, r := range releases {
		ak := key(r.Artist)
		candidates := byArtist[ak]
		if candidates == nil {
			for _, k := range artists {
				if _, ok := similar(ak, k, MinArtistScore); ok {
					candidates = append(candidates, byArtist[k]...)
				}
			}
		}
		tk := key(r.Album)
		nums := tidal.TitleNumbers(tk)
		best := Match{ReviewID: r.ReviewID}
		for _, c := range candidates {
			s := 1.0
			if c.title != tk {
				var ok bool
				if s, ok = similar(tk, c.title, MinTitleScore); !ok || tidal.TitleNumbers(c.title) != nums {
					continue
				}
			}
			if s > best.Score {
				best.Score, best.Path = s, c.path
			}
		}
		if best.Path != "" {
			out = append(out, best)
		}
	}
	return out
}
