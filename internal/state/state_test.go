package state

import (
	"os"
	"path/filepath"
	"sync"
	"testing"
)

func TestDefaultsAndRoundTrip(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if !s.Config().PollingEnabled {
		t.Fatal("queued polling must be enabled by default")
	}
	c := s.Config()
	if !c.PostProcess || c.FFmpegArgs != "" {
		t.Fatal("new installations must create automatic MP4 playback copies")
	}
	if c.DeleteRawAfterProcessing {
		t.Fatal("new installations must keep original FLV files")
	}
	c.Cookie = "temporary-cookie"
	if err = s.SaveConfig(c); err != nil {
		t.Fatal(err)
	}
	if err = s.Update(func(d *Data) error { d.Streamers = append(d.Streamers, Streamer{ID: "test-creator"}); return nil }); err != nil {
		t.Fatal(err)
	}
	r, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if r.Config().Cookie != c.Cookie || len(r.Data().Streamers) != 1 {
		t.Fatal("snapshot lost")
	}
	d := r.Data()
	d.Streamers[0].ID = "test-mutated"
	if r.Data().Streamers[0].ID != "test-creator" {
		t.Fatal("snapshot aliases state")
	}
}

func TestDisablingProcessingClearsRawCleanup(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	cfg := s.Config()
	cfg.DeleteRawAfterProcessing = true
	if err := s.SaveConfig(cfg); err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(s.Directory())
	if err != nil || !reopened.Config().DeleteRawAfterProcessing {
		t.Fatal("explicit cleanup preference was not saved", err)
	}
	cfg.PostProcess = false
	if err := reopened.SaveConfig(cfg); err != nil {
		t.Fatal(err)
	}
	reopened, err = Open(s.Directory())
	if err != nil || reopened.Config().PostProcess || reopened.Config().DeleteRawAfterProcessing {
		t.Fatal("cleanup remained enabled without processing", err)
	}
}

func TestSavedProcessingPreferencesSurviveNewDefaults(t *testing.T) {
	for _, enabled := range []bool{false, true} {
		name := "disabled"
		if enabled {
			name = "custom format"
		}
		t.Run(name, func(t *testing.T) {
			s, err := Open(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			cfg := s.Config()
			cfg.PostProcess = enabled
			cfg.FFmpegArgs = "-c copy -movflags +faststart"
			if err := s.SaveConfig(cfg); err != nil {
				t.Fatal(err)
			}
			reopened, err := Open(s.Directory())
			if err != nil {
				t.Fatal(err)
			}
			got := reopened.Config()
			if got.PostProcess != enabled || got.FFmpegArgs != cfg.FFmpegArgs {
				t.Fatal("saved processing preferences were replaced by defaults")
			}
		})
	}
}

func TestLegacyDefaultProcessingUsesAutomaticMP4(t *testing.T) {
	dir := t.TempDir()
	const legacy = `{"output_extension":"mkv","ffmpeg_args":"-map 0:v? -map 0:a? -c copy","post_process":true}`
	if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte(legacy), 0600); err != nil {
		t.Fatal(err)
	}
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got := s.Config(); !got.PostProcess || got.FFmpegArgs != "" {
		t.Fatal("old default did not migrate to automatic processing")
	}
}

func TestMalformedFileIsPreserved(t *testing.T) {
	dir := t.TempDir()
	name := filepath.Join(dir, "config.json")
	raw := []byte("{broken")
	if err := os.WriteFile(name, raw, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(dir); err == nil {
		t.Fatal("accepted corrupt config")
	}
	b, _ := os.ReadFile(name)
	if string(b) != string(raw) {
		t.Fatal("overwrote corrupt config")
	}
}
func TestConcurrentAtomicUpdates(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for range 20 {
		wg.Go(func() {
			if err := s.Update(func(d *Data) error { d.Streamers = append(d.Streamers, Streamer{ID: "test-x"}); return nil }); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if len(s.Data().Streamers) != 20 {
		t.Fatal("lost concurrent updates")
	}
	if _, err = Open(s.Directory()); err != nil {
		t.Fatal(err)
	}
}

func TestWindowStateDoesNotOverwritePreferences(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	draft := s.Config()
	w := Window{X: 40, Y: 60, Width: 1300, Height: 850}
	if err = s.SaveWindow(w); err != nil {
		t.Fatal(err)
	}
	draft.Theme = "dark"
	if err = s.SaveConfig(draft); err != nil {
		t.Fatal(err)
	}
	r, err := Open(s.Directory())
	if err != nil {
		t.Fatal(err)
	}
	if r.Config().Theme != "dark" || r.Config().Window != w {
		t.Fatalf("lost window or preference: %+v", r.Config())
	}
}

func TestLanguagePreference(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte(`{"theme":"dark"}`), 0600); err != nil {
		t.Fatal(err)
	}
	s, err := Open(dir)
	if err != nil || s.Config().Language != "" {
		t.Fatal("existing settings must allow first-launch language detection", err)
	}
	for _, language := range []string{"en", "zh", "zh-Hant"} {
		cfg := s.Config()
		cfg.Language = language
		if err := s.SaveConfig(cfg); err != nil {
			t.Fatal(err)
		}
		s, err = Open(dir)
		if err != nil || s.Config() != cfg {
			t.Fatal("could not restore language", language, err)
		}
	}
	saved := s.Config()
	cfg := saved
	cfg.Language = "unknown"
	if err := s.SaveConfig(cfg); err == nil || s.Config() != saved {
		t.Fatal("unsupported language accepted")
	}
}
