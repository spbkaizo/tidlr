package tidal

import (
	"context"
	"testing"
	"time"
)

func TestPaceSpacesTrackStarts(t *testing.T) {
	d := &Downloader{TrackDelay: 40 * time.Millisecond}
	ctx := context.Background()
	start := time.Now()
	for range 3 {
		if err := d.pace(ctx); err != nil {
			t.Fatal(err)
		}
	}
	// Two gaps of at least TrackDelay/2 each.
	if got := time.Since(start); got < 40*time.Millisecond {
		t.Fatalf("3 paced starts took %v, want >= 40ms", got)
	}
}

func TestPaceZeroDelayDoesNotWait(t *testing.T) {
	d := &Downloader{}
	start := time.Now()
	for range 100 {
		if err := d.pace(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	if got := time.Since(start); got > 10*time.Millisecond {
		t.Fatalf("unpaced starts took %v", got)
	}
}

func TestPaceHonoursCancel(t *testing.T) {
	d := &Downloader{TrackDelay: time.Hour}
	ctx, cancel := context.WithCancel(context.Background())
	_ = d.pace(ctx) // first slot is immediate
	cancel()
	if err := d.pace(ctx); err == nil {
		t.Fatal("pace after cancel: want error")
	}
}
