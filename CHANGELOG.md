# Changelog

All notable changes to `tidlr` are documented here. This project adheres to
[Semantic Versioning](https://semver.org).

## [Unreleased]

## [1.11.0] — 2026-12-17

### Added

- `tidlr -partial file DIR RELEASE` files an album that has tracks missing
  (ones Tidal lists but will not serve). Each file is matched to the release's
  track by disc and track number (from its tags, or its file name), and the
  log names the tracks that were not there.

## [1.10.0] — 2026-12-16

### Added

- **USB mode** (`tidlr -usb DIR [-since DATE] usb`). Fills a mounted stick
  with 192k MP3 copies of ADM releases (the "Just in" page, or everything
  added since a date), newest first: each album is downloaded, encoded off the
  stick, and copied across only if it fits, so a partial album never lands on
  it. Albums Tidal cannot match are skipped; an `INDEX.txt` on the stick lists
  what was added and a rerun resumes. FAT sticks on FreeBSD need
  `mount_msdosfs -L en_US.UTF-8` or names with curly quotes fail.
- **MusicBrainz tagging and filing** (`library_dir`). Each downloaded album
  is identified on MusicBrainz (barcode, then ISRCs, then name search, checked
  against the downloaded track list), given a genre from Last.fm the way the
  lastfmng Picard plugin does (`lastfm_api_key`; MusicBrainz genres
  otherwise), tagged via AtomicParsley with the tags Picard writes, and filed
  by `library_layout`: `artist` (`<Artist>/<Year> - <Album>/`, the default)
  or `genre` (`Archive Albums/<Genre>/<Artist> - <Year> - <Album>/`). Genre
  lists are built in (ID3 names, MusicBrainz's CC0 genre list, common moods);
  the lastfmng plugin's lists are used when installed. Albums that can't be
  identified, or are already in the library, are held in `review_dir` and
  listed by `tidlr status`.
- Albums already in the library under a slightly different name ("&" vs
  "and", a "(Deluxe)" or "[Explicit]" edition) are recognised: a queued
  album found there is skipped before downloading (unless `--force`), and
  one that is downloaded anyway is held for review instead of filed twice.
- MusicBrainz identification accepts a release with one track in eight a
  few seconds out (another master, a longer fade) when the album otherwise
  agrees closely, and retries a failed artist + title search by title alone.
- New `review` queue state, and **`tidlr file DIR RELEASE`** to file an
  album held for review as the MusicBrainz release you pick.
- `genre_merge` collapses near-duplicate genre folders (e.g. Punk Rock into
  Punk); `keep_artist_together` (default on) files an album with the
  artist's other albums rather than splitting an artist across folders.
- **`tidlr retag [DIR…]`** refreshes the genre of albums already in the
  library, from the album's tags via Last.fm, then MusicBrainz, and in the
  `genre` layout moves them to the right genre folder (by default it checks
  every `Archive */Unknown` folder); dry run unless `-apply`.
  When the target folder is a shell an earlier move left behind (rip logs,
  cover art, no audio), those files join the album rather than blocking it.
- With `library_dir` set, tidlr checks its tools before starting: it exits
  when AtomicParsley is missing or Last.fm rejects `lastfm_api_key`.
- tidlr exits before downloading when `library_dir` isn't mounted or
  writable, including a dropped share whose mount point is left behind as a
  local folder, and stops mid-run if the share disappears.
- **`min_free_gb`** (default 10): a run stops before starting another album
  once the output or work disk has less than this much free space. Albums not
  yet started stay queued for the next `tidlr run`. Set 0 to disable.
- The pipeline skips an album whose matched Tidal album id is already in the
  library, so an album fetched earlier with `--album` is not downloaded again.

### Changed

- `-album` waits out a MusicBrainz outage (up to about three hours) instead of
  stopping the batch.
- Queued albums are now worked in the order they were enqueued rather than by
  review id.
- Albums downloaded by `sync`/`run` are now also recorded by Tidal album id, so
  a later `--album` of the same album is skipped.

## [1.9.0] — 2026-09-18

### Added

- **`-v` as a shorthand for `-version`**, and a fuller version banner. Release
  builds report their tag as before; a development build now reports the
  release it is based on plus the commit it was built from:

  ```
  tidlr dev (based on v1.8.0)
    commit:  c8477c4 (2026-09-15)
    go:      go1.27.1 darwin/arm64
  ```

  The commit hash and date come from the VCS stamp the Go toolchain embeds
  automatically, so they need no build flags and cannot drift from the source.
  The date is the *commit* time rather than the build time, so rebuilding the
  same tree always reports the same version. A tree with uncommitted changes is
  marked `-dirty`.

  The base version is stamped via `-X main.baseVersion`; a new `Makefile`
  (`make build`) reads it from `git describe --tags --abbrev=0`. A plain
  `go build` still works and simply omits the "based on" clause.

- **`tidlr version` no longer requires a readable config file.** It is answered
  before the config and queue are opened, so it works on a fresh checkout.

- **The live per-track download display now covers `run` and `sync`**, not just
  `--album`. AnyDecentMusic downloads previously showed a single
  `downloading: <artist> — <album>` line with no indication of progress within
  the album; they now render the same per-track bars plus album-wide count:

  ```
  10:13:21 [3/24] downloading boygenius — the record ...
    Without You Without Them                 [####----------------]
    $20                                      [##########----------]
    album [######--------------] 7/12 tracks
  ```

  The `[3/24]` prefix counts albums against the queue depth at the start of
  the run.

### Fixed

- **`--album` now downloads every album given, not just the first.** Go's flag
  package binds only the value immediately after `-album`, so in
  `tidlr -album URL1 URL2 URL3` the second and subsequent URLs arrived as bare
  positional arguments and were silently discarded — the run reported `[1/1]`
  and fetched one album. Trailing arguments are now folded into the flag's
  values, so all three forms work and are equivalent:

  ```sh
  tidlr --album URL1 URL2 URL3          # list them
  tidlr --album URL1 --album URL2       # repeat the flag
  tidlr --album "URL1,URL2"             # comma-separate
  ```

  The same fix applies to `--track`. Duplicate ids on one command line are now
  fetched once.

### Added

- **`--album` skips albums it has already downloaded**, as the ADM queue
  already did, reporting what it is skipping and where that album lives:

  ```
  [1/8] skipping album 560221929: already have "Carly Rae Jepsen" — "Day and
  Night" at /Users/you/Music/tidlr/... (use -force to re-download)
  ```

  Pass `--force` to re-download and overwrite. Direct album downloads are
  recorded in a new `tidal_downloads` table keyed by Tidal album id, kept
  separate from the ADM `downloads` table (keyed by review id) because the two
  id spaces are unrelated and a shared primary key could collide. Albums
  downloaded before this release are not in the table, so the first fetch of
  each after upgrading will re-download once and then be skipped thereafter.

### Changed

- **`run`/`sync` download albums serially while the progress display is on.**
  The display owns a single terminal region and can only render one album, so
  `progress = true` (the new default) overrides `download_workers`. This is a
  deliberate throughput trade: per-album track concurrency (`download_threads`,
  default 8) is unchanged and conversion still overlaps with downloading, but
  fewer albums are in flight than the previous default of 3.

  Set `progress = false` to restore full `download_workers` concurrency with
  the old one-line-per-album logging. The display is also skipped automatically
  on a non-TTY, so cron jobs and redirected output keep full concurrency with
  no config change.

- **Log lines emitted during a download now print above the live display**
  rather than into it. Convert workers run concurrently with downloads and log
  as they finish; previously such a line would have landed inside the drawn
  region and been erased by the next redraw.

## [1.8.0] — 2026-09-15

### Security

- **Upgraded `golang.org/x/net` from v0.52.0 to v0.55.0**, picking up the fix
  for [GHSA-5cv4-jp36-h3mw](https://github.com/advisories/GHSA-5cv4-jp36-h3mw)
  — a denial of service in the HTML parser. The package is an indirect
  dependency, but a reachable one: the AnyDecentMusic scraper in
  `internal/adm` parses remote HTML through `goquery`, which sits on
  `golang.org/x/net/html`. No source changes were needed.

## [1.7.0] — 2026-09-15

### Changed

- **`cover.jpg` is now always delivered for album downloads**, no longer only
  when `keep_flac = true`. Embedded art isn't read reliably by every player —
  car head units and some streamers want artwork as a separate file — and that
  applies to ALAC just as much as FLAC, so gating it on `keep_flac` was
  arbitrary. `keep_flac` now controls only whether the source FLACs are
  delivered alongside the ALAC.

  Playlist and single-track downloads are unaffected: their tracks embed their
  own album's art and there is no sibling `cover.jpg` to copy, so nothing is
  written there. Delivery stays silent when no source cover exists.

## [1.6.1] — 2026-09-15

### Fixed

- **`keep_flac = true` now delivers FLACs to the output library.** The flag
  only guarded the `os.Remove` of each source file, so the FLACs were left in
  the scratch directory and never copied into the library — and the scratch
  directory is wiped right after conversion, so they were deleted anyway. The
  library received ALAC only, whatever the setting. Source `.flac` files are
  now copied into the output album directory alongside the transcoded `.m4a`.
- **`cover.jpg` is now delivered alongside the audio** when `keep_flac` is
  true. It was read as a transcode input for embedding art, then dropped by
  the `default` branch of the extension switch, so it never reached the
  library. Players and car head units that need artwork as a separate file
  now get it. Delivery happens outside the per-file loop, so the cover is
  never counted as a delivered track nor removed as a consumed source.
  (Thanks @starmanager01 — #4.)

## [1.6.0] — 2026-09-14

### Fixed

- **`--album` and `--track` now accept repeated flags.** Both were plain
  string flags, so `tidlr --album A --album B` silently kept only the last
  value and downloaded B alone. They now accumulate every occurrence; the
  collected values feed the existing multi-id parsers, which already split
  on spaces and commas, so `--album A --album B`, `--album "A B"` and
  `--album A,B` are all equivalent. Batch handling itself was already in
  place — each album is downloaded in turn, and one failure doesn't abort
  the rest.

## [1.5.0] — 2026-09-01

### Added

- **Multi-line per-track + album progress for `--album` downloads.** Live
  display now shows one row per concurrently-downloading track (title and
  segment progress bar, up to `Threads` rows) plus a trailing album-wide
  "N/M tracks" bar, redrawn in place via ANSI cursor movement. Falls back to
  a no-op on non-TTY output (redirected/CI logs), since there's no cursor to
  rewind there.
- `Downloader.OnAlbumStart(totalTracks int)`, called once the track list is
  fetched, so callers can size an album-wide progress display before any
  track starts downloading.

Playlist and `--track` downloads are unchanged (still the single shared
spinner) — there's no natural "album" grouping for those.

## [1.4.0] — 2026-08-28

### Added

- **Live progress bar for track downloads.** `Downloader` reports
  per-segment progress via a new `OnTrackStart` callback; the CLI renders it
  as a shared spinning progress bar across concurrent track downloads
  (`--album`, `--playlist`, `--track`).

### Changed

- `tidlr sync` now requeues failed items before scraping, matching `retry`'s
  existing behaviour — previously only `retry` did this.

## [1.3.0] — 2026-07-31

### Added

- **`skipped` queue state** for permanent, non-retryable outcomes. When no
  Tidal album matches an ADM title (typically because ADM's title is garbled),
  the item is now marked `skipped` rather than `failed`.

### Fixed

- `tidlr retry` no longer churns on unmatchable albums. The pipeline already
  recognised the no-match case and logged "retry won't help", but still
  recorded it as `failed` — so every `retry` requeued it, re-ran the download,
  and failed again. `RequeueFailed` targets `failed` only, so `skipped` items
  are now left alone permanently.
- `tidlr status` lists the new state. The displayed total is the sum of the
  listed states, so omitting it would have silently dropped skipped items from
  the count.

## [1.2.0] — 2026-07-31

### Added

- **`--track <url|id ...>`** — download individual tracks, the one thing
  `--album` and `--playlist` could not do. Accepts multiple space/comma-
  separated Tidal track URLs or bare ids (including the `/u` share-link
  suffix), and delivers ALAC into `<output_dir>/tracks/`.
- `Client.GetTrack` fetches a single track's metadata. Each track carries its
  own album, artist and cover, so standalone tracks are tagged and given
  embedded art individually — the playlist model rather than the album one.
- Tracks are named `<Artist> - <Title>`. A loose track has no album directory
  to sensibly live in, and filing it under `<Artist>/<Album>/` would leave
  album folders that look complete but aren't.
- One failed track is logged and skipped rather than aborting the batch,
  matching the existing `--album` behaviour.
- Unit tests for track and album URL/id parsing (`cmd/tidlr` had none).

## [1.1.0] — 2026-07-25

### Added

- **Rate-limit backoff.** Tidal throttles bursty API traffic with HTTP 429,
  which previously aborted the whole album mid-download (most often on
  `playbackinfopostpaywall` when several albums downloaded concurrently).
  Requests now retry up to 5 times, waiting a random 1–180s between attempts.
  The wait is randomised across the full window rather than escalating, so
  concurrent workers throttled at the same moment don't retry in lockstep and
  immediately re-trip the limit.
- A server-sent `Retry-After` header (delta-seconds or HTTP date) takes
  precedence over the random wait, clamped to 180s so an outsized value can't
  stall a run.
- Rate-limit waits are logged, so a multi-minute pause isn't mistaken for a
  hang, and remain cancellable — Ctrl-C returns promptly instead of blocking
  for the full backoff.

### Fixed

- Segment and cover downloads, which bypass the API client, now use the same
  backoff on a 429. Their existing retry waited only 1–4s — far too short to
  clear a rate limit — while keeping that short linear backoff for dropped
  connections.

## [1.0.0] — 2026-07-13

**Complete rewrite.** v1.0.0 is a ground-up reimplementation of `tidlr`. Nothing
is shared with the 0.9.x line — the codebase, architecture, and feature set are
entirely new. The pre-1.0 code is preserved on the [`legacy-0.9`] branch.

### Highlights

- **Fully native Go.** All Tidal integration — OAuth device-flow login, token
  refresh, the REST API, edition matching, and downloading — is implemented in
  Go. No Python, no bundled third-party downloader, no vendored token scraping.
  The only runtime dependency is `ffmpeg` (for the FLAC→ALAC conversion).
- **Lossless ALAC output.** Downloads FLAC from Tidal and converts to ALAC
  (`.m4a`) with embedded cover art and full metadata, filed under
  `<Artist>/<Album>/`.
- **Smart lossless-edition matching.** When resolving an album by name, `tidlr`
  searches Tidal and then scans the artist's catalogue to pick the best edition
  (lossless over Atmos, explicit original over clean, newest over oldest),
  surfacing lossless masters that Tidal's own search hides.
- **Stereo-first.** Requests the stereo stream explicitly, so albums that default
  to Dolby Atmos still download as lossless stereo where a master exists, rather
  than lossy 5.1.

### Added

- `tidlr login` — Tidal device-authorization flow (reuses an existing token if
  present).
- `tidlr --album <url|id ...>` — download one or more albums by URL/ID; a batch
  continues past individual failures.
- `tidlr --playlist <url|uuid>` — download a playlist into
  `playlist/<name>/`, preserving order and per-track album art.
- `tidlr sync` / `scrape` / `run` / `retry` / `status` — build and maintain a
  library from [AnyDecentMusic](http://www.anydecentmusic.com)'s release chart,
  with a persistent dedupe library and a resumable SQLite work-queue.
- `--since <DDMMYY>` to scrape releases back to a date; `--force` to re-download.
- Concurrent, resilient downloads with per-segment retries; interrupt and re-run
  to resume.
- Embedded cover art and title/artist/album/track/date tags on every track.
- README and a full [User Guide](docs/USER_GUIDE.md).

### Changed

- Distributed as a single Go binary via `go install ./cmd/tidlr` — no runtime
  besides `ffmpeg`.
- Default branch renamed `master` → `main`.

### Removed

- The entire 0.9.x implementation, including its vendored dependencies and the
  external token-scraping mechanism (Tidal auth is now handled natively).

---

## Pre-1.0 history (0.9.x)

The following predate the rewrite and describe the original utility, retained
here for continuity. See the [`legacy-0.9`] branch for that code.

### [0.9.4]

- Online update of access tokens.

### [0.9.3]

- Rotated access tokens after a Tidal change.

### [0.9.2] / [0.9.1]

- Early releases of the original Golang Tidal FLAC/MQA downloader.

[1.6.0]: https://github.com/spbkaizo/tidlr/releases/tag/v1.6.0
[1.5.0]: https://github.com/spbkaizo/tidlr/releases/tag/v1.5.0
[1.4.0]: https://github.com/spbkaizo/tidlr/releases/tag/v1.4.0
[1.3.0]: https://github.com/spbkaizo/tidlr/releases/tag/v1.3.0
[1.2.0]: https://github.com/spbkaizo/tidlr/releases/tag/v1.2.0
[1.1.0]: https://github.com/spbkaizo/tidlr/releases/tag/v1.1.0
[1.0.0]: https://github.com/spbkaizo/tidlr/releases/tag/v1.0.0
[0.9.4]: https://github.com/spbkaizo/tidlr/tree/legacy-0.9
[0.9.3]: https://github.com/spbkaizo/tidlr/releases/tag/v0.9.3
[0.9.2]: https://github.com/spbkaizo/tidlr/releases/tag/0.9.2
[0.9.1]: https://github.com/spbkaizo/tidlr/releases/tag/0.9.1
[`legacy-0.9`]: https://github.com/spbkaizo/tidlr/tree/legacy-0.9
