// Package downloader fetches albums from Tidal. It defines a swappable
// Downloader interface so the concrete backend (currently the `tiddl` CLI) can
// be replaced when the upstream tool inevitably churns.
package downloader

import (
	"context"
	"fmt"

	"github.com/simonb/tidlr/internal/adm"
	"github.com/simonb/tidlr/internal/tidal"
)

// Result is the outcome of a successful download.
type Result struct {
	// AudioDir is the directory containing the downloaded album's audio files.
	AudioDir string
	// Lossless is true when the download is lossless FLAC (the normal case),
	// false when only a lossy edition was available (e.g. Dolby Atmos) and was
	// taken as a fallback. This tells the converter whether to transcode FLAC
	// to ALAC or pass the files through unchanged.
	Lossless bool
	// Album and Tracks are Tidal's metadata for what was downloaded, used to
	// identify and tag the album afterwards.
	Album  tidal.Album
	Tracks []tidal.Track
	// TidalID is the Tidal album id that was downloaded, so the caller can
	// record it in the library alongside the ADM review id.
	TidalID int64
}

// ErrNoMatch indicates the release could not be confidently matched to any
// Tidal album (e.g. a garbled ADM title). Callers should skip, not retry.
type ErrNoMatch struct{ Query string }

func (e ErrNoMatch) Error() string { return "no confident Tidal match for " + e.Query }

// ErrAlreadyHave indicates the release matched a Tidal album that is already in
// the library (e.g. fetched earlier with --album). Callers should record it as
// done without downloading it again.
type ErrAlreadyHave struct {
	TidalID int64
	Dir     string // where the library says it lives
}

func (e ErrAlreadyHave) Error() string {
	return fmt.Sprintf("Tidal album %d already in library at %s", e.TidalID, e.Dir)
}

// Downloader fetches a release's lossless audio to local disk.
type Downloader interface {
	// Download fetches the given release. Implementations should be safe to
	// cancel via ctx.
	Download(ctx context.Context, r adm.Release) (Result, error)
}
