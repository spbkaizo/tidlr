package config

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestLoadTrackDelay(t *testing.T) {
	path := filepath.Join(t.TempDir(), "c.toml")
	if err := os.WriteFile(path, []byte(`track_delay = "8s"`), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.TrackDelay != 8*time.Second {
		t.Fatalf("TrackDelay = %v, want 8s", cfg.TrackDelay)
	}
}
