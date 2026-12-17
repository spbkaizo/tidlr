// Package organize finishes a downloaded album: identify it on MusicBrainz,
// pick its genre from Last.fm (falling back to MusicBrainz genres), write the
// tags Picard writes, and file it in the library. An album that can't be identified or filed is
// held in a review folder instead, with the reason.
package organize

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/simonb/tidlr/internal/filing"
	"github.com/simonb/tidlr/internal/genre"
	"github.com/simonb/tidlr/internal/musicbrainz"
	"github.com/simonb/tidlr/internal/tagger"
	"github.com/simonb/tidlr/internal/tidal"
)

// Organizer tags and files albums.
type Organizer struct {
	MB     *musicbrainz.Client
	Prefs  musicbrainz.Prefs
	Lists  genre.Lists
	LastFM *genre.LastFM // nil: genres from MusicBrainz only
	Tagger tagger.Writer
	// Filler, if set, fetches tracks Tidal lists for an album but does not
	// serve; without it such albums are held for review.
	Filler Filler

	LibraryDir string // e.g. /Volumes/music/FLAC
	// Layout arranges the library. KeepArtistTogether, and retag's moves,
	// only apply to filing.LayoutGenre, the one with genre folders.
	Layout    filing.Layout
	ReviewDir string // albums held for review: <ReviewDir>/<Artist>/<Album>
	// LocalDir is a folder on the local disk (the home folder); a library
	// under /Volumes on the same disk means its share is not mounted.
	LocalDir string

	// Merge maps genre folders onto others ("Punk Rock" -> "Punk"), so near
	// duplicates collapse into one folder.
	Merge map[string]string
	// KeepArtistTogether files an album with the artist's other albums: the
	// genre folder holding most of them wins over the computed genre.
	KeepArtistTogether bool

	artists     *artistIndex
	artistsOnce sync.Once
	library     *libraryIndex
	libraryOnce sync.Once

	Log *log.Logger
}

// ReviewError means the album was moved to the review folder rather than
// filed; Reason says why and Dir where it now is.
type ReviewError struct {
	Reason string
	Dir    string
}

func (e *ReviewError) Error() string { return "held for review (" + e.Reason + ") at " + e.Dir }

// Album is a converted album to organize: its folder (tracks named
// tidal.TrackFilename plus extension, and cover.jpg) and Tidal's metadata.
type Album struct {
	Dir    string
	Tidal  tidal.Album
	Tracks []tidal.Track
}

// Organize identifies, tags and files a. It returns the album's library
// folder, or a *ReviewError once a has been moved to the review folder. Any
// other error (including filing.ErrNotMounted and
// musicbrainz.ErrUnavailable) leaves a where it was.
func (o *Organizer) Organize(ctx context.Context, a Album) (string, error) {
	if err := o.checkMounted(); err != nil {
		return "", err
	}
	tracks := append([]tidal.Track(nil), a.Tracks...)
	sort.SliceStable(tracks, func(i, j int) bool {
		if tracks[i].VolumeNumber != tracks[j].VolumeNumber {
			return tracks[i].VolumeNumber < tracks[j].VolumeNumber
		}
		return tracks[i].TrackNumber < tracks[j].TrackNumber
	})

	// Tidal may list more tracks than it serves (some are not licensed here):
	// leave a blank where each is missing, so the rest line up with
	// MusicBrainz's track list and the blanks can be filled once it is known.
	if slots := withGaps(tracks, a.Tidal.NumberOfTracks); slots != nil {
		tracks = slots
	}
	files := make([]string, len(tracks))
	for i, tr := range tracks {
		if tr.ID == 0 {
			continue
		}
		f, err := trackFile(a.Dir, tidal.TrackFilename(tr))
		if err != nil {
			return o.review(a, err.Error())
		}
		files[i] = f
	}

	want := musicbrainz.Want{Artist: a.Tidal.ArtistName(), Title: a.Tidal.Title, Barcode: a.Tidal.UPC}
	for _, tr := range tracks {
		want.Tracks = append(want.Tracks, musicbrainz.WantTrack{Seconds: tr.Duration, ISRC: tr.ISRC})
	}
	match, err := o.MB.Identify(ctx, want, o.Prefs)
	if errors.Is(err, musicbrainz.ErrNoMatch) {
		if n := blanks(tracks); n > 0 {
			return o.review(a, fmt.Sprintf("no MusicBrainz release matches; Tidal serves %d of %d tracks", len(tracks)-n, len(tracks)))
		}
		return o.review(a, "no MusicBrainz release matches")
	}
	if errors.Is(err, musicbrainz.ErrUnavailable) {
		// An outage says nothing about the album: leave it for a retry.
		return "", err
	}
	if err != nil {
		return o.review(a, "MusicBrainz lookup failed: "+err.Error())
	}
	if missing := o.fillGaps(ctx, a, match.Release, tracks, files); len(missing) > 0 {
		return o.review(a, "Tidal is missing "+strings.Join(missing, ", "))
	}
	r := match.Release
	o.logf("identified %s — %s as MusicBrainz release %s (%s, by %s)",
		want.Artist, want.Title, r.ID, strings.TrimSpace(r.Country+" "+r.Date), match.Method)

	sources := make([]tagger.Source, len(tracks))
	for i, tr := range tracks {
		sources[i] = tagger.Source{
			ISRC: tr.ISRC, Copyright: firstNonEmpty(tr.Copyright, a.Tidal.Copyright),
			ReplayGain: tr.ReplayGain, Peak: tr.Peak,
		}
	}
	dest, err := o.file(ctx, r, a.Dir, files, sources, nil)
	var hold *holdError
	if errors.As(err, &hold) {
		return o.review(a, hold.reason)
	}
	return dest, err
}

// withGaps places tracks by disc and track number among total slots, leaving
// a zero Track where Tidal serves none. Each disc runs to its highest track
// number, and the last disc to total. It returns nil when nothing is missing
// or the tracks cannot be placed that way.
func withGaps(tracks []tidal.Track, total int) []tidal.Track {
	if total <= len(tracks) || len(tracks) == 0 {
		return nil
	}
	discs := map[int]int{} // disc -> highest track number
	var order []int
	for _, tr := range tracks {
		v := max(tr.VolumeNumber, 1)
		if _, ok := discs[v]; !ok {
			order = append(order, v)
		}
		discs[v] = max(discs[v], tr.TrackNumber)
	}
	last := order[len(order)-1]
	used := 0
	for _, v := range order[:len(order)-1] {
		used += discs[v]
	}
	if total-used < discs[last] {
		return nil
	}
	discs[last] = total - used

	start := map[int]int{} // disc -> index of its first slot
	n := 0
	for _, v := range order {
		start[v] = n
		n += discs[v]
	}
	out := make([]tidal.Track, total)
	for _, tr := range tracks {
		i := start[max(tr.VolumeNumber, 1)] + tr.TrackNumber - 1
		if tr.TrackNumber < 1 || out[i].ID != 0 {
			return nil
		}
		out[i] = tr
	}
	return out
}

// blanks counts the slots withGaps left empty.
func blanks(tracks []tidal.Track) int {
	n := 0
	for _, tr := range tracks {
		if tr.ID == 0 {
			n++
		}
	}
	return n
}

// Filler fetches a track an album lacks on Tidal from elsewhere on Tidal,
// into the album's folder (*downloader.GapFiller).
type Filler interface {
	// Fill returns the track as filed: its number and title in the album, and
	// the stand-in's ISRC and gain. tidal.ErrNoMatch means nothing qualifies.
	Fill(ctx context.Context, dir string, album tidal.Album, volume, number int, want tidal.WantTrack) (tidal.Track, error)
}

// fillGaps fetches each blank slot in tracks, as r lists it, through o.Filler,
// filling in tracks and files. It returns the tracks still missing, as
// "6 Foundling".
func (o *Organizer) fillGaps(ctx context.Context, a Album, r musicbrainz.Release, tracks []tidal.Track, files []string) []string {
	var missing []string
	i := 0
	for _, m := range r.Media {
		for _, t := range m.Tracks {
			if i >= len(tracks) || tracks[i].ID != 0 {
				i++
				continue
			}
			label := strconv.Itoa(t.Position) + " " + t.Title
			if len(r.Media) > 1 {
				label = strconv.Itoa(m.Position) + "-" + label
			}
			want := tidal.WantTrack{
				Artist:  firstNonEmpty(musicbrainz.CreditName(t.ArtistCredit), musicbrainz.CreditName(r.ArtistCredit)),
				Title:   t.Title,
				Seconds: (firstNonZero(t.Length, t.Recording.Length) + 500) / 1000,
				ISRCs:   t.Recording.ISRCs,
			}
			if o.Filler == nil {
				missing = append(missing, label)
				i++
				continue
			}
			tr, err := o.Filler.Fill(ctx, a.Dir, a.Tidal, m.Position, t.Position, want)
			if err == nil {
				files[i], err = trackFile(a.Dir, tidal.TrackFilename(tr))
			}
			if err != nil {
				if !errors.Is(err, tidal.ErrNoMatch) {
					o.logf("filling %s — %s track %s: %v", a.Tidal.ArtistName(), a.Tidal.Title, label, err)
				}
				missing = append(missing, label)
				i++
				continue
			}
			o.logf("filled %s — %s track %s from Tidal track %d", a.Tidal.ArtistName(), a.Tidal.Title, label, tr.ID)
			tracks[i] = tr
			i++
		}
	}
	return missing
}

func firstNonZero(xs ...int) int {
	for _, x := range xs {
		if x != 0 {
			return x
		}
	}
	return 0
}

// holdError is a filing failure that sends a new album to review.
type holdError struct{ reason string }

func (e *holdError) Error() string { return e.reason }

// file gives the album in dir, whose files are release r's tracks in order,
// its genre and tags, and moves it into the library. sources carries tags
// MusicBrainz doesn't have (ISRC, copyright, ReplayGain), per track. Errors
// the album itself causes are *holdError; dir is left as it was on any error
// short of a part-tagged album.
// file tags, names and places files as release r's tracks. Files go to the
// release's tracks in order, or, when slots is not nil, file i goes to the
// release's track slots[i] (for an album with tracks missing).
func (o *Organizer) file(ctx context.Context, r musicbrainz.Release, dir string, files []string, sources []tagger.Source, slots []int) (string, error) {
	o.sweepTagTemps(dir)
	g := o.genre(ctx, r)
	o.logf("genre: %s (%s)", orUnknown(g.Grouping), strings.Join(g.Genres, ", "))

	// Folder names use the tag values as written (punctuation converted).
	o.loadArtists()
	fa := filing.Album{
		AlbumArtist:  tagger.ASCIIPunct(musicbrainz.CreditName(r.ArtistCredit)),
		Title:        tagger.ASCIIPunct(r.Title),
		Grouping:     g.Grouping,
		ReleaseTypes: r.ReleaseTypes(),
		OriginalDate: r.ReleaseGroup.FirstReleaseDate,
		Date:         r.Date,
		TotalDiscs:   len(r.Media),
	}
	// Merged genres and the artist's other albums can override the genre.
	if o.Layout.ByGenre() {
		name := filepath.Base(o.Layout.AlbumDir(fa))
		if grouping, reason := o.decideGrouping(g, filing.Subdir(fa), name, "", ""); grouping != g.Grouping {
			if reason == "artist" {
				o.logf("filing with the artist's other albums in %s (genre says %s)", grouping, orUnknown(g.Grouping))
			}
			g.Grouping, fa.Grouping = grouping, grouping
		}
	} else {
		g.Grouping = o.merged(g.Grouping)
		fa.Grouping = g.Grouping
	}

	dest := filepath.Join(o.LibraryDir, o.Layout.AlbumDir(fa))
	// Already filed under a slightly different name: don't file it twice.
	if have, ok := o.InLibrary(fa.AlbumArtist, fa.Title, filing.Year(fa)); ok && have != dest {
		return "", &holdError{"already in the library at " + have}
	}

	var moves []filing.Move
	for i, f := range files {
		slot := i
		if slots != nil {
			slot = slots[i]
		}
		tags, err := tagger.FromRelease(r, slot, g, sources[i])
		if err != nil {
			return "", &holdError{err.Error()}
		}
		if err := o.Tagger.Write(ctx, f, tags); err != nil {
			return "", &holdError{"tagging failed: " + err.Error()}
		}
		name := filing.TrackFile(fa, filing.Track{Disc: tags.Disc, Number: tags.Track, Title: tags.Title})
		moves = append(moves, filing.Move{From: f, Name: name + filepath.Ext(f)})
	}
	moves = append(moves, extras(dir)...)

	// The share can drop mid-batch; check again right before writing to it.
	// An unmounted library is not the album's fault: leave it where it is.
	if err := o.checkMounted(); err != nil {
		return "", err
	}
	if err := filing.Place(dest, moves); err != nil {
		if errors.Is(err, filing.ErrExists) {
			return "", &holdError{"already in the library at " + dest}
		}
		return "", err
	}
	if o.artists != nil {
		o.artists.add(dest)
	}
	if o.library != nil {
		o.library.add(fa.AlbumArtist, fa.Title, filing.Year(fa), dest)
	}
	removeDir(dir)
	return dest, nil
}

// genre picks the album's genres: Last.fm first, as lastfmng did, then the
// release group's MusicBrainz genres when Last.fm yields no grouping.
func (o *Organizer) genre(ctx context.Context, r musicbrainz.Release) genre.Result {
	ga := genre.Album{AlbumArtist: musicbrainz.CreditName(r.ArtistCredit), Title: r.Title}
	for _, t := range r.Tracks() {
		credit := t.ArtistCredit
		if len(credit) == 0 {
			credit = r.ArtistCredit
		}
		ga.Tracks = append(ga.Tracks, genre.Track{Artist: musicbrainz.CreditName(credit), Title: t.Title})
	}
	mbGenres := func() []musicbrainz.Genre { return append(r.ReleaseGroup.Genres, r.Genres...) }
	g, _, err := o.genreFor(ctx, ga, mbGenres, true)
	if err != nil {
		// A new album must be filed somewhere: go on with MusicBrainz genres.
		o.logf("warning: Last.fm genres: %v; using MusicBrainz genres", err)
		g, _, _ = o.genreFor(ctx, ga, mbGenres, false)
	}
	return g
}

// genreFor runs Last.fm for ga, then falls back to the MusicBrainz genres
// mbGenres returns (called only if needed). source says which decided the
// grouping: "last.fm", "musicbrainz" or "" when neither had one.
//
// A Last.fm failure (as opposed to Last.fm having no tags) is returned as an
// error rather than quietly falling back: a network blip must not change an
// album's genre. Callers that must decide anyway retry with useLastFM false.
func (o *Organizer) genreFor(ctx context.Context, ga genre.Album, mbGenres func() []musicbrainz.Genre, useLastFM bool) (g genre.Result, source string, err error) {
	if o.LastFM != nil && useLastFM {
		if g, err = o.Lists.ForAlbum(ctx, o.LastFM, ga); err != nil {
			return genre.Result{}, "", err
		}
		if g.Grouping != "" {
			return g, "last.fm", nil
		}
	}
	var tags []genre.Tag
	for _, mg := range mbGenres() {
		tags = append(tags, genre.Tag{Name: mg.Name, Score: float64(max(mg.Count, 1))})
	}
	mb := o.Lists.FromTags(tags)
	g.Grouping = mb.Grouping
	if len(g.Genres) == 0 {
		g.Genres = mb.Genres
	}
	if g.Grouping != "" {
		source = "musicbrainz"
	}
	return g, source, nil
}

// review moves the album folder to the review area and reports why.
func (o *Organizer) review(a Album, reason string) (string, error) {
	artist, album := filepath.Base(filepath.Dir(a.Dir)), filepath.Base(a.Dir)
	dest := filepath.Join(o.ReviewDir, artist, album)
	var moves []filing.Move
	entries, err := os.ReadDir(a.Dir)
	if err != nil {
		return "", err
	}
	for _, e := range entries {
		if !e.IsDir() {
			moves = append(moves, filing.Move{From: filepath.Join(a.Dir, e.Name()), Name: e.Name()})
		}
	}
	if err := filing.Place(dest, moves); err != nil {
		return "", fmt.Errorf("holding for review (%s): %w", reason, err)
	}
	removeDir(a.Dir)
	o.logf("held for review: %s — %s: %s", artist, album, reason)
	return "", &ReviewError{Reason: reason, Dir: dest}
}

// trackFile finds a track's file by base name, whatever the extension the
// converter gave it (.m4a for ALAC or AAC, .mp4 for Dolby Atmos).
func trackFile(dir, base string) (string, error) {
	for _, ext := range []string{".m4a", ".mp4"} {
		p := filepath.Join(dir, base+ext)
		if _, err := os.Stat(p); err == nil {
			return p, nil
		}
	}
	return "", fmt.Errorf("track file %q not found", base)
}

// extras are the non-audio files Picard moves with an album
// (move_additional_files): cover art and lyrics.
func extras(dir string) []filing.Move {
	var out []filing.Move
	for _, m := range filesWithExt(dir, ".jpg", ".png", ".lrc", ".txt") {
		out = append(out, filing.Move{From: m, Name: filepath.Base(m)})
	}
	return out
}

// tagTempRe matches the copy AtomicParsley writes a track to before renaming
// it over the original ("01 - Song-temp-80603.m4a"), left behind if a run
// is killed mid-write.
var tagTempRe = regexp.MustCompile(`(?i)-temp-\d+\.(m4a|mp4)$`)

// isTagTemp reports whether name is an interrupted tag write: AtomicParsley's
// temp copy, or tagger's whole-file fallback (".tidlr-retag-…"). The track
// it was made from is intact; the copy is not a track.
func isTagTemp(name string) bool {
	return tagTempRe.MatchString(name) || strings.HasPrefix(name, ".tidlr-retag-")
}

// sweepTagTemps removes interrupted tag writes from an album folder.
func (o *Organizer) sweepTagTemps(dir string) {
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if !e.IsDir() && isTagTemp(e.Name()) {
			if err := os.Remove(filepath.Join(dir, e.Name())); err == nil {
				o.logf("removed interrupted tag write %s", filepath.Join(dir, e.Name()))
			}
		}
	}
}

// filesWithExt lists the files in dir with one of exts (any case), sorted.
// Not filepath.Glob: album names hold "[" and "]" ("PROOF [Explicit]"),
// which Glob reads as pattern syntax.
func filesWithExt(dir string, exts ...string) []string {
	entries, _ := os.ReadDir(dir)
	var out []string
	for _, e := range entries {
		if e.IsDir() || isTagTemp(e.Name()) {
			continue
		}
		for _, ext := range exts {
			if strings.EqualFold(filepath.Ext(e.Name()), ext) {
				out = append(out, filepath.Join(dir, e.Name()))
				break
			}
		}
	}
	return out // ReadDir sorts by name
}

// checkMounted verifies the library share is mounted and writable.
func (o *Organizer) checkMounted() error { return filing.CheckMounted(o.LibraryDir, o.LocalDir) }

// removeDir deletes an album's working folder, then its artist folder if that
// is now empty (Picard's delete_empty_dirs).
func removeDir(dir string) {
	os.RemoveAll(dir)
	os.Remove(filepath.Dir(dir)) // fails, harmlessly, unless empty
}

func firstNonEmpty(s ...string) string {
	for _, v := range s {
		if v != "" {
			return v
		}
	}
	return ""
}

func orUnknown(s string) string {
	if s == "" {
		return "Unknown"
	}
	return s
}

func (o *Organizer) logf(format string, args ...any) {
	if o.Log != nil {
		o.Log.Printf(format, args...)
	}
}
