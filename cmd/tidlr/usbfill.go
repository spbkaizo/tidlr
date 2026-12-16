package main

import (
	"context"
	"log"
	"os"

	"github.com/simonb/tidlr/internal/config"
	"github.com/simonb/tidlr/internal/queue"
)

// mustUSBFill walks the stored all-time chart from the top and fills the
// folder dest (a mounted stick) with 192k MP3 copies, via the same fillUSB the
// "usb" command uses.
func mustUSBFill(ctx context.Context, cfg config.Config, q *queue.Queue, dest string, top int) {
	if info, err := os.Stat(dest); err != nil || !info.IsDir() {
		log.Fatalf("usbfill: %s is not a directory", dest)
	}
	chart, err := q.AllTime()
	if err != nil || len(chart) == 0 {
		log.Fatalf("usbfill: no chart loaded (run `tidlr alltime` first): %v", err)
	}
	if top > 0 && top < len(chart) {
		chart = chart[:top]
	}
	fillUSB(ctx, cfg, dest, chart)
}
