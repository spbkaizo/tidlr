package queue

import (
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/simonb/tidlr/internal/adm"
)

func newTestQueue(t *testing.T) *Queue {
	t.Helper()
	q, err := Open(filepath.Join(t.TempDir(), "q.db"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { q.Close() })
	return q
}

var sample = []adm.Release{
	{ReviewID: 1, Artist: "A", Album: "One", ReviewURL: "u1"},
	{ReviewID: 2, Artist: "B", Album: "Two", ReviewURL: "u2"},
}

func TestEnqueueDedupe(t *testing.T) {
	q := newTestQueue(t)

	n, err := q.Enqueue(sample, false)
	if err != nil || n != 2 {
		t.Fatalf("first enqueue = %d, %v; want 2", n, err)
	}
	// Re-enqueuing the same items plus one new one adds only the new one.
	n, err = q.Enqueue(append(sample, adm.Release{ReviewID: 3, Artist: "C", Album: "Three", ReviewURL: "u3"}), false)
	if err != nil || n != 1 {
		t.Fatalf("second enqueue = %d, %v; want 1", n, err)
	}

	counts, _ := q.Counts()
	if counts[StatePending] != 3 {
		t.Fatalf("pending = %d, want 3", counts[StatePending])
	}
}

func TestClaimIsExclusiveAndOrdered(t *testing.T) {
	q := newTestQueue(t)
	if _, err := q.Enqueue(sample, false); err != nil {
		t.Fatal(err)
	}

	first, err := q.ClaimPending(StateDownloading)
	if err != nil || first == nil {
		t.Fatalf("claim1 = %v, %v", first, err)
	}
	if first.ReviewID != 1 { // oldest (created_at) first; id 1 inserted first
		t.Errorf("claimed id %d, want 1", first.ReviewID)
	}
	if first.State != StateDownloading || first.Attempts != 1 {
		t.Errorf("claimed state=%s attempts=%d", first.State, first.Attempts)
	}

	second, _ := q.ClaimPending(StateDownloading)
	if second == nil || second.ReviewID == first.ReviewID {
		t.Fatalf("second claim must be a different item, got %+v", second)
	}

	// No pending left.
	third, _ := q.ClaimPending(StateDownloading)
	if third != nil {
		t.Errorf("expected nil claim, got %+v", third)
	}
}

func TestLifecycle(t *testing.T) {
	q := newTestQueue(t)
	q.Enqueue(sample[:1], false)

	it, _ := q.ClaimPending(StateDownloading)
	if err := q.SetFLACDir(it.ReviewID, "/scratch/x"); err != nil {
		t.Fatal(err)
	}
	if err := q.SetState(it.ReviewID, StateConverting); err != nil {
		t.Fatal(err)
	}
	if err := q.SetState(it.ReviewID, StateDone); err != nil {
		t.Fatal(err)
	}
	counts, _ := q.Counts()
	if counts[StateDone] != 1 {
		t.Fatalf("done = %d, want 1", counts[StateDone])
	}
}

func TestFailRecordsError(t *testing.T) {
	q := newTestQueue(t)
	q.Enqueue(sample[:1], false)
	it, _ := q.ClaimPending(StateDownloading)
	if err := q.Fail(it.ReviewID, errTest); err != nil {
		t.Fatal(err)
	}
	counts, _ := q.Counts()
	if counts[StateFailed] != 1 {
		t.Fatalf("failed = %d, want 1", counts[StateFailed])
	}
}

func TestRequeueFailed(t *testing.T) {
	q := newTestQueue(t)
	q.Enqueue(sample, false)
	it, _ := q.ClaimPending(StateDownloading)
	q.Fail(it.ReviewID, errTest)

	n, err := q.RequeueFailed()
	if err != nil || n != 1 {
		t.Fatalf("RequeueFailed = %d, %v; want 1", n, err)
	}
	counts, _ := q.Counts()
	if counts[StateFailed] != 0 || counts[StatePending] != 2 {
		t.Fatalf("after requeue: pending=%d failed=%d, want 2/0",
			counts[StatePending], counts[StateFailed])
	}
}

func TestRequeueSkipped(t *testing.T) {
	q := newTestQueue(t)
	q.Enqueue(sample, false)

	failed, _ := q.ClaimPending(StateDownloading)
	q.Fail(failed.ReviewID, errTest)
	skipped, _ := q.ClaimPending(StateDownloading)
	q.Skip(skipped.ReviewID, errTest)

	n, err := q.RequeueSkipped()
	if err != nil || n != 1 {
		t.Fatalf("RequeueSkipped = %d, %v; want 1", n, err)
	}
	counts, _ := q.Counts()
	if counts[StateSkipped] != 0 || counts[StatePending] != 1 || counts[StateFailed] != 1 {
		t.Errorf("after requeue: %v, want 1 pending, 1 failed", counts)
	}
}

func TestSkipRecordsError(t *testing.T) {
	q := newTestQueue(t)
	q.Enqueue(sample[:1], false)
	it, _ := q.ClaimPending(StateDownloading)
	if err := q.Skip(it.ReviewID, errTest); err != nil {
		t.Fatal(err)
	}
	counts, _ := q.Counts()
	if counts[StateSkipped] != 1 {
		t.Fatalf("skipped = %d, want 1", counts[StateSkipped])
	}
	if counts[StateFailed] != 0 {
		t.Fatalf("failed = %d, want 0 (skip must not count as failed)", counts[StateFailed])
	}
}

// A skipped item is permanent: `retry` must leave it alone, or a genuinely
// unmatchable album churns on every run forever.
func TestRequeueFailedLeavesSkipped(t *testing.T) {
	q := newTestQueue(t)
	q.Enqueue(sample, false)

	failed, _ := q.ClaimPending(StateDownloading)
	q.Fail(failed.ReviewID, errTest)
	skipped, _ := q.ClaimPending(StateDownloading)
	q.Skip(skipped.ReviewID, errTest)

	n, err := q.RequeueFailed()
	if err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("RequeueFailed = %d, want 1 (the failed item only)", n)
	}

	counts, _ := q.Counts()
	if counts[StateSkipped] != 1 {
		t.Errorf("skipped = %d, want 1 (must survive requeue)", counts[StateSkipped])
	}
	if counts[StatePending] != 1 {
		t.Errorf("pending = %d, want 1", counts[StatePending])
	}

	// Repeated retries must never resurrect it.
	for i := 0; i < 3; i++ {
		q.RequeueFailed()
	}
	counts, _ = q.Counts()
	if counts[StateSkipped] != 1 {
		t.Errorf("after repeated retries: skipped = %d, want 1", counts[StateSkipped])
	}
}

func TestRequeueStale(t *testing.T) {
	q := newTestQueue(t)
	q.Enqueue(sample, false)
	// Simulate a crash: claim both, leave them mid-flight.
	q.ClaimPending(StateDownloading)
	it2, _ := q.ClaimPending(StateDownloading)
	q.SetState(it2.ReviewID, StateConverting)

	n, err := q.RequeueStale()
	if err != nil || n != 2 {
		t.Fatalf("RequeueStale = %d, %v; want 2", n, err)
	}
	counts, _ := q.Counts()
	if counts[StatePending] != 2 {
		t.Fatalf("after stale requeue pending=%d, want 2", counts[StatePending])
	}
}

func TestEnqueueSkipsDownloadedUnlessForce(t *testing.T) {
	q := newTestQueue(t)

	// Record id 1 as already downloaded.
	if err := q.MarkDownloaded(1, "A", "One", "/music/A/One"); err != nil {
		t.Fatal(err)
	}
	if have, _ := q.IsDownloaded(1); !have {
		t.Fatal("id 1 should be marked downloaded")
	}

	// Without force, id 1 is skipped; only id 2 enqueues.
	n, err := q.Enqueue(sample, false)
	if err != nil || n != 1 {
		t.Fatalf("enqueue non-force = %d, %v; want 1", n, err)
	}
	counts, _ := q.Counts()
	if counts[StatePending] != 1 {
		t.Fatalf("pending = %d, want 1 (id 1 skipped)", counts[StatePending])
	}

	// With force, both are (re)enqueued: id 1 newly forced in, id 2 reset.
	n, err = q.Enqueue(sample, true)
	if err != nil {
		t.Fatal(err)
	}
	if n != 2 {
		t.Fatalf("enqueue force added = %d, want 2", n)
	}
	counts, _ = q.Counts()
	if counts[StatePending] != 2 {
		t.Fatalf("pending after force = %d, want 2", counts[StatePending])
	}
}

func TestForceResetsCompletedItem(t *testing.T) {
	q := newTestQueue(t)
	q.Enqueue(sample[:1], false)
	it, _ := q.ClaimPending(StateDownloading)
	q.MarkDownloaded(it.ReviewID, "A", "One", "/music/A/One")
	q.SetState(it.ReviewID, StateDone)

	// Force re-enqueue should flip the done row back to pending.
	n, err := q.Enqueue(sample[:1], true)
	if err != nil || n != 1 {
		t.Fatalf("force re-enqueue = %d, %v; want 1", n, err)
	}
	counts, _ := q.Counts()
	if counts[StatePending] != 1 || counts[StateDone] != 0 {
		t.Fatalf("after force: pending=%d done=%d, want 1/0",
			counts[StatePending], counts[StateDone])
	}
}

var errTest = &testError{"boom"}

type testError struct{ s string }

func (e *testError) Error() string { return e.s }

// TestTidalDownloads covers the --album library record: an album is not
// "downloaded" until marked, lookups return what was stored, and marking is
// idempotent (a --force re-download refreshes rather than duplicating).
func TestTidalDownloads(t *testing.T) {
	q := newTestQueue(t)

	const albumID = 560221929
	if have, err := q.IsTidalDownloaded(albumID); err != nil || have {
		t.Fatalf("IsTidalDownloaded before mark = %v, %v; want false, nil", have, err)
	}
	if _, _, _, ok, err := q.TidalDownload(albumID); err != nil || ok {
		t.Fatalf("TidalDownload before mark = ok %v, err %v; want false, nil", ok, err)
	}

	if err := q.MarkTidalDownloaded(albumID, "Carly Rae Jepsen", "Day and Night", "/music/CRJ/Day and Night"); err != nil {
		t.Fatalf("MarkTidalDownloaded: %v", err)
	}
	have, err := q.IsTidalDownloaded(albumID)
	if err != nil || !have {
		t.Fatalf("IsTidalDownloaded after mark = %v, %v; want true, nil", have, err)
	}
	artist, album, dir, ok, err := q.TidalDownload(albumID)
	if err != nil || !ok {
		t.Fatalf("TidalDownload after mark = ok %v, err %v", ok, err)
	}
	if artist != "Carly Rae Jepsen" || album != "Day and Night" || dir != "/music/CRJ/Day and Night" {
		t.Errorf("TidalDownload = %q, %q, %q", artist, album, dir)
	}

	// Re-marking (the --force path) updates in place.
	if err := q.MarkTidalDownloaded(albumID, "Carly Rae Jepsen", "Day and Night", "/music/new"); err != nil {
		t.Fatalf("re-mark: %v", err)
	}
	if _, _, dir, _, _ := q.TidalDownload(albumID); dir != "/music/new" {
		t.Errorf("after re-mark dir = %q, want /music/new", dir)
	}

	// A different album id is unaffected.
	if have, _ := q.IsTidalDownloaded(535577394); have {
		t.Error("unrelated album id reported as downloaded")
	}
}

// TestTidalDownloadsSeparateFromADM guards the id-space split: an ADM review id
// and a Tidal album id that happen to be equal must not alias each other.
func TestTidalDownloadsSeparateFromADM(t *testing.T) {
	q := newTestQueue(t)

	const id = 14619
	if err := q.MarkDownloaded(id, "Aldous Harding", "Train On The Island", "/music/a"); err != nil {
		t.Fatalf("MarkDownloaded: %v", err)
	}
	// The same number as a Tidal album id must still be "not downloaded".
	if have, err := q.IsTidalDownloaded(id); err != nil || have {
		t.Errorf("ADM review id leaked into Tidal library: have=%v err=%v", have, err)
	}
}

func TestCache(t *testing.T) {
	q := newTestQueue(t)
	c := q.Cache("lastfm")
	if _, ok := c.Get("k"); ok {
		t.Fatal("empty cache returned a value")
	}
	c.Put("k", []byte("one"))
	c.Put("k", []byte("two"))
	if v, ok := c.Get("k"); !ok || string(v) != "two" {
		t.Errorf("Get = %q, %v; want two", v, ok)
	}
	if _, ok := q.Cache("other").Get("k"); ok {
		t.Error("namespaces are not separate")
	}
}

func TestActivitySince(t *testing.T) {
	q := newTestQueue(t)
	rel := []adm.Release{
		{ReviewID: 1, Artist: "A", Album: "Filed", ReviewURL: "u"},
		{ReviewID: 2, Artist: "B", Album: "Held", ReviewURL: "u"},
		{ReviewID: 3, Artist: "C", Album: "Missing", ReviewURL: "u"},
		{ReviewID: 4, Artist: "D", Album: "Waiting", ReviewURL: "u"},
	}
	if _, err := q.Enqueue(rel, false); err != nil {
		t.Fatal(err)
	}
	if err := q.MarkDownloaded(1, "A", "Filed", "/lib/Rock/A - 2020 - Filed"); err != nil {
		t.Fatal(err)
	}
	q.SetState(1, StateDone)
	q.Review(2, errors.New("held for review (no MusicBrainz release matches) at /review/B/Held"))
	q.Skip(3, errors.New("no confident Tidal match"))
	if err := q.MarkTidalDownloaded(99, "E", "Direct", "/lib/Pop/E - 2021 - Direct"); err != nil {
		t.Fatal(err)
	}

	got, err := q.ActivitySince(time.Now().Add(-time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]State{"Filed": StateDone, "Held": StateReview, "Missing": StateSkipped, "Direct": StateDone}
	if len(got) != len(want) {
		t.Fatalf("got %d activities, want %d: %+v", len(got), len(want), got)
	}
	for _, a := range got {
		if want[a.Album] != a.State {
			t.Errorf("%s: state %s, want %s", a.Album, a.State, want[a.Album])
		}
	}
	if later, _ := q.ActivitySince(time.Now().Add(time.Hour)); len(later) != 0 {
		t.Errorf("activity after now: %+v", later)
	}
}

func TestClaimPendingFollowsEnqueueOrder(t *testing.T) {
	q := newTestQueue(t)

	// Chart rank order, deliberately not review-id order.
	ranked := []adm.Release{
		{ReviewID: 7071, Artist: "A", Album: "First", ReviewURL: "u"},
		{ReviewID: 11368, Artist: "B", Album: "Second", ReviewURL: "u"},
		{ReviewID: 4717, Artist: "C", Album: "Third", ReviewURL: "u"},
	}
	if _, err := q.Enqueue(ranked, false); err != nil {
		t.Fatalf("Enqueue: %v", err)
	}
	for _, want := range ranked {
		it, err := q.ClaimPending(StateDownloading)
		if err != nil || it == nil {
			t.Fatalf("ClaimPending = %v, %v", it, err)
		}
		if it.ReviewID != want.ReviewID {
			t.Fatalf("claimed %d, want %d", it.ReviewID, want.ReviewID)
		}
	}
}

func TestSaveAllTime(t *testing.T) {
	q := newTestQueue(t)

	chart := []adm.Release{
		{ReviewID: 7071, Artist: "Kendrick Lamar", Album: "To Pimp A Butterfly", ReviewURL: "u", Score: 9.3},
		{ReviewID: 11368, Artist: "Fiona Apple", Album: "Fetch The Bolt Cutters", ReviewURL: "u", Score: 9.2},
		{ReviewID: 4717, Artist: "Frank Ocean", Album: "Channel Orange", ReviewURL: "u", Score: 8.9},
	}
	if err := q.SaveAllTime(chart, true); err != nil {
		t.Fatalf("SaveAllTime: %v", err)
	}
	if err := q.MarkDownloaded(11368, "Fiona Apple", "Fetch The Bolt Cutters", "/x"); err != nil {
		t.Fatalf("MarkDownloaded: %v", err)
	}
	if total, have, err := q.AllTimeStats(); err != nil || total != 3 || have != 1 {
		t.Fatalf("AllTimeStats = %d, %d, %v; want 3, 1", total, have, err)
	}

	// A partial scrape keeps rows it did not see.
	if err := q.SaveAllTime(chart[:1], false); err != nil {
		t.Fatalf("partial SaveAllTime: %v", err)
	}
	if total, _, _ := q.AllTimeStats(); total != 3 {
		t.Fatalf("after partial save total = %d, want 3", total)
	}

	// A complete scrape re-ranks and drops albums no longer on the chart.
	if err := q.SaveAllTime([]adm.Release{chart[2], chart[0]}, true); err != nil {
		t.Fatalf("complete SaveAllTime: %v", err)
	}
	if total, _, _ := q.AllTimeStats(); total != 2 {
		t.Fatalf("after complete save total = %d, want 2", total)
	}
	var rank int
	if err := q.db.QueryRow(`SELECT rank FROM alltime WHERE review_id = 4717`).Scan(&rank); err != nil || rank != 1 {
		t.Fatalf("Frank Ocean rank = %d, %v; want 1", rank, err)
	}
}

func TestOwnedSkipsEnqueueAndCountsAsHave(t *testing.T) {
	q := newTestQueue(t)

	if err := q.SaveAllTime(sample, true); err != nil {
		t.Fatalf("SaveAllTime: %v", err)
	}
	if err := q.SaveOwned([]Owned{{ReviewID: 1, Path: "/music/A - 2001 - One", Score: 1}}); err != nil {
		t.Fatalf("SaveOwned: %v", err)
	}
	// Downloaded and owned at once still counts once.
	if err := q.MarkDownloaded(1, "A", "One", "/x"); err != nil {
		t.Fatalf("MarkDownloaded: %v", err)
	}
	if total, have, err := q.AllTimeStats(); err != nil || total != 2 || have != 1 {
		t.Fatalf("AllTimeStats = %d, %d, %v; want 2, 1", total, have, err)
	}
	if err := q.SaveOwned([]Owned{{ReviewID: 2, Path: "/music/B - 2002 - Two", Score: 1}}); err != nil {
		t.Fatalf("SaveOwned: %v", err)
	}
	if _, have, _ := q.AllTimeStats(); have != 2 {
		t.Fatalf("have = %d, want 2", have)
	}

	// A fresh scan replaces the old one: only 2 is owned now, so 2 is skipped.
	n, err := q.Enqueue([]adm.Release{{ReviewID: 2, Artist: "B", Album: "Two", ReviewURL: "u2"}}, false)
	if err != nil || n != 0 {
		t.Fatalf("Enqueue owned = %d, %v; want 0", n, err)
	}
	if n, _ := q.Enqueue([]adm.Release{{ReviewID: 2, Artist: "B", Album: "Two", ReviewURL: "u2"}}, true); n != 1 {
		t.Fatalf("Enqueue owned with force = %d, want 1", n)
	}
}

func TestEnqueueFirstJumpsQueue(t *testing.T) {
	q := newTestQueue(t)
	if _, err := q.Enqueue([]adm.Release{{ReviewID: 1, Artist: "a", Album: "old", ReviewURL: "u"}}, false); err != nil {
		t.Fatal(err)
	}
	if _, err := q.EnqueueFirst([]adm.Release{{ReviewID: 2, Artist: "b", Album: "new", ReviewURL: "u"}}, false); err != nil {
		t.Fatal(err)
	}
	it, err := q.ClaimPending(StateDownloading)
	if err != nil || it == nil || it.ReviewID != 2 {
		t.Fatalf("claimed %+v, %v; want review 2 first", it, err)
	}
}
