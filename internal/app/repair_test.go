package app

import (
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"tiktok-live-recorder/internal/monitor"
	"tiktok-live-recorder/internal/recording"
	"tiktok-live-recorder/internal/state"
)

func TestConversionDialogDefaultsToAutomaticAndExplainsRepair(t *testing.T) {
	for _, theme := range []string{"light", "dark"} {
		for _, width := range []int{1050, 1400} {
			t.Run(fmt.Sprintf("%s-%d", theme, width), func(t *testing.T) {
				a := accountFixture(t)
				a.preview, a.page, a.cfg.Theme = false, "recordings", theme
				a.cfg.FFmpegArgs = "-c copy"
				a.cfg.DeleteRawAfterProcessing = true
				if err := a.store.SaveConfig(a.cfg); err != nil {
					t.Fatal(err)
				}
				// Opening and canceling the modal must never call this engine.
				a.engine = &monitor.Engine{}
				now := time.Now()
				r := state.Recording{ID: "completed", Name: "Synthetic recording", Path: "@demo-creator_2026-01-01_12-00-00_01234567.flv", ProcessedPath: "previous.mp4", StartedAt: now.Add(-time.Minute), EndedAt: now}
				a.data.Recordings = []state.Recording{r}
				tt := ui.NewTester(a.view, width, 650)
				row, ok := tt.Find(r.Name)
				if !ok {
					t.Fatal("recording row is missing")
				}
				tt.RightClickAt(row.X, row.Y+row.H/2)
				if slices.Contains(tt.Menu(), "Repair recording…") {
					t.Fatal("repair still has a separate menu item")
				}
				if err := tt.ChooseMenuItem("Convert again…"); err != nil {
					t.Fatal(err)
				}
				tt.Advance(300 * time.Millisecond)
				if !a.conversionOpen || a.conversionTarget.ID != r.ID || a.forceRepair || a.engine.IsProcessing(r.Path) {
					t.Fatal("conversion did not wait for confirmation with automatic selected")
				}
				if !tt.HasText("Your cleanup setting may delete the original FLV after verification. Recovery and repair always keep it.") {
					t.Fatal("automatic conversion did not explain raw cleanup", tt.Texts())
				}
				if err := tt.Click("Force repair"); err != nil {
					t.Fatal(err)
				}
				tt.Advance(300 * time.Millisecond)
				if !a.forceRepair || a.engine.IsProcessing(r.Path) {
					t.Fatal("selecting repair should only change the conversion method")
				}
				for _, want := range []string{
					"Convert recording", r.Path, "Automatic (recommended)", "try repair automatically",
					"Force repair", "skipped or reconstructed", "visual glitches", "audio sync issues",
					"always kept", "Repair ignores custom FFmpeg output options.", "Convert",
				} {
					found := false
					for _, text := range tt.Texts() {
						if !strings.Contains(text, want) {
							continue
						}
						found = true
						if rect, ok := tt.Find(text); !ok || rect.X < 0 || rect.Y < 0 || rect.X+rect.W > float32(width) || rect.Y+rect.H > 650 {
							t.Fatal("repair confirmation is clipped", text, rect)
						}
					}
					if !found {
						t.Fatal("repair explanation is missing", want)
					}
				}
				if dir := os.Getenv("TIKTOK_UI_SNAPSHOTS"); dir != "" {
					if err := os.MkdirAll(dir, 0755); err != nil {
						t.Fatal(err)
					}
					f, err := os.Create(filepath.Join(dir, fmt.Sprintf("repair-modal-%s-%d.png", theme, width)))
					if err != nil {
						t.Fatal(err)
					}
					err = png.Encode(f, tt.Image())
					if closeErr := f.Close(); err != nil || closeErr != nil {
						t.Fatal(err, closeErr)
					}
				}
				a.busy = true
				tt.Frame()
				if err := tt.Click("Convert"); err != nil {
					t.Fatal(err)
				}
				if !a.conversionOpen || a.engine.IsProcessing(r.Path) {
					t.Fatal("a disabled confirmation queued repair")
				}
				a.busy = false
				tt.Frame()
				if err := tt.Click("Cancel"); err != nil {
					t.Fatal(err)
				}
				if a.conversionOpen || a.conversionTarget.ID != "" || a.forceRepair || a.engine.IsProcessing(r.Path) {
					t.Fatal("cancel retained the repair target or started a repair")
				}
				tt.RightClickAt(row.X, row.Y+row.H/2)
				if err := tt.ChooseMenuItem("Convert again…"); err != nil {
					t.Fatal(err)
				}
				if !a.conversionOpen || a.forceRepair {
					t.Fatal("force repair carried over to a new conversion")
				}
				for _, option := range []string{"Force repair", "Automatic (recommended)"} {
					if err := tt.Click(option); err != nil {
						t.Fatal(err)
					}
					if a.forceRepair != (option == "Force repair") {
						t.Fatal("radio button did not select", option)
					}
				}
			})
		}
	}
}

func TestRepairRowsShowModeCancellationAndFailureToast(t *testing.T) {
	a := accountFixture(t)
	a.preview, a.page = false, "recordings"
	a.engine = &monitor.Engine{}
	now := time.Now()
	r := state.Recording{ID: "completed", Name: "Synthetic recording", Path: "source.flv", ProcessedPath: "previous.mp4", StartedAt: now.Add(-time.Minute), EndedAt: now}
	a.data.Recordings = []state.Recording{r}
	a.snapshot.Processing = map[string]monitor.ProcessingState{r.Path: {
		Repair: true, Cancelable: true, Overall: 25,
		Progress: recording.Progress{Phase: "Repairing MP4", MediaTime: time.Second},
	}}
	tt := ui.NewTester(a.view, 1050, 650)
	if !tt.HasText("Repairing MP4…") || !tt.HasText("Repairing 25%") {
		t.Fatal("repair progress is missing its mode or percentage")
	}
	row, _ := tt.Find(r.Name)
	tt.RightClickAt(row.X, row.Y+row.H/2)
	if !slices.Contains(tt.Menu(), "Cancel repair") {
		t.Fatal("repair has no cancellation action", tt.Menu())
	}
	if err := tt.ChooseMenuItem("Converting to MP4…"); err == nil {
		t.Fatal("a second repair can be started during processing")
	}
	tt.CloseMenu()
	a.snapshot.Processing = nil
	a.processingFailures = []monitor.ProcessingFailure{{StreamerID: "demo-creator", Path: r.Path, Message: "The recording contains damaged or incomplete media data; raw FLV kept", Repair: true}}
	tt.Frame()
	if !tt.HasText("Recording repair failed") || !tt.HasText("previous.mp4") || !tt.HasText("View logs") {
		t.Fatal("repair failure hid the previous copy or its feedback")
	}
	if err := tt.Click("View logs"); err != nil {
		t.Fatal(err)
	}
	if a.page != "logs" || a.logStreamer != "demo-creator" {
		t.Fatal("repair failure did not open the relevant logs")
	}
}
