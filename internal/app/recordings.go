package app

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"tiktok-live-recorder/internal/monitor"
	"tiktok-live-recorder/internal/state"
)

func recordingPlaybackPath(r state.Recording) string {
	if r.ProcessedPath != "" {
		return r.ProcessedPath
	}
	return r.Path
}

func (a *application) recordingProcessing(r state.Recording) bool {
	_, ok := a.snapshot.Processing[r.Path]
	return ok
}

func (a *application) conversionStatus(job monitor.ProcessingState) string {
	if job.Queued {
		return a.tr("Queued…")
	}
	phase := "Converting"
	if job.Repair {
		phase = "Repairing"
	}
	switch job.Progress.Phase {
	case "Preparing conversion", "Preparing repair":
		phase = "Preparing"
	case "Analyzing FLV", "Preparing recovery", "Applying options":
		phase = job.Progress.Phase
	case "Encoding MP4":
		phase = "Encoding"
	case "Repairing MP4":
		phase = "Repairing"
	case "Verifying MP4":
		phase = "Validating"
	case "Saving MP4":
		phase = "Saving"
	case "Finishing conversion":
		phase = "Finishing"
	case "Canceling conversion":
		return a.tr("Canceling…")
	}
	if job.Overall >= 0 {
		return a.tr("%s %d%%", a.tr(phase), job.Overall)
	}
	return a.tr(phase) + "…"
}

func (a *application) conversionDetails(job monitor.ProcessingState, now time.Time) string {
	parts := []string{a.conversionStatus(job)}
	if job.Progress.MediaTime > 0 {
		parts = append(parts, a.tr("Processed this pass: %s", a.duration(job.Progress.MediaTime)))
	}
	if job.Progress.Speed > 0 {
		parts = append(parts, a.tr("Speed: %.1f×", job.Progress.Speed))
	}
	if !job.StartedAt.IsZero() {
		parts = append(parts, a.tr("Elapsed: %s", a.duration(now.Sub(job.StartedAt))))
	}
	if !job.Queued {
		parts = append(parts, a.tr("Overall estimates media work across all passes, not time remaining. Recovery can add passes and revise the estimate."))
	}
	return strings.Join(parts, "\n")
}

func (a *application) canConvert(r state.Recording) bool {
	return !a.busy && !a.preview && a.engine != nil && !a.recordingProcessing(r) &&
		!r.RawDeleted && r.Path != "" && !r.EndedAt.IsZero()
}

// RawDeleted only tracks app cleanup. Check the original when the action is
// chosen so external moves, deletions and restores take effect immediately.
func (a *application) withOriginalFLV(path string, action func(string)) {
	check := func() {
		info, err := os.Stat(path)
		a.update(func() {
			switch {
			case errors.Is(err, os.ErrNotExist):
				a.message = "Original FLV not found. It may have been moved or deleted."
			case err != nil || !info.Mode().IsRegular():
				a.message = "Cannot access the original FLV. Check the recording drive and file permissions."
			default:
				action(path)
			}
		})
	}
	// A disconnected recording drive can be slow. Only the window can
	// dispatch the result back to its UI thread.
	if a.window == nil {
		check()
		return
	}
	go check()
}

func (a *application) recordingMenu(m *ui.Menu, r state.Recording, services ui.Services) {
	path := recordingPlaybackPath(r)
	if m.Item(a.tr("Open recording")).Disabled(a.busy || path == "" || r.EndedAt.IsZero()).Chosen() {
		a.work(func() error { return mygo.Shell.OpenPath(path) })
	}
	if m.Item(a.tr("Show in folder")).Disabled(path == "").Chosen() {
		a.reveal(path)
	}
	if m.Item(a.tr("Copy file path")).Disabled(path == "").Chosen() {
		services.WriteClipboard(path)
	}
	if r.ProcessedPath != "" {
		m.Separator()
		if m.Item(a.tr("Open original FLV")).Disabled(a.busy || r.RawDeleted || r.Path == "" || r.EndedAt.IsZero()).Chosen() {
			a.withOriginalFLV(r.Path, func(path string) {
				a.work(func() error { return mygo.Shell.OpenPath(path) })
			})
		}
		if m.Item(a.tr("Show original FLV in folder")).Disabled(r.RawDeleted || r.Path == "").Chosen() {
			a.withOriginalFLV(r.Path, a.reveal)
		}
		if m.Item(a.tr("Copy original FLV path")).Disabled(r.RawDeleted || r.Path == "").Chosen() {
			a.withOriginalFLV(r.Path, services.WriteClipboard)
		}
	}
	m.Separator()
	if m.Item(a.tr("Convert to MP4")).Disabled(!a.canConvert(r)).Chosen() {
		a.conversionTarget, a.conversionOpen, a.forceRepair = r, true, false
	}
	if job, ok := a.snapshot.Processing[r.Path]; ok {
		cancelLabel := "Cancel conversion"
		if job.Repair {
			cancelLabel = "Cancel repair"
		}
		if m.Item(a.tr(cancelLabel)).Disabled(a.busy || a.preview || a.engine == nil || !job.Cancelable).Chosen() {
			a.work(func() error { return a.engine.CancelProcessing(r.ID) })
		}
	}
	m.Separator()
	if m.Item(a.tr("Remove from history")).Disabled(a.busy || a.preview || r.EndedAt.IsZero()).Chosen() {
		a.work(func() error {
			if err := a.store.RemoveRecording(r.ID); err != nil {
				return err
			}
			a.update(func() { a.toasts = append(a.toasts, "Recording removed from history. Files kept.") })
			return nil
		})
	}
}

func (a *application) recordingConversionDialog(c *ui.Context) {
	ui.Modal(c, &a.conversionOpen, func() {
		r := a.conversionTarget
		const width = 440
		muted := c.Theme().TextMuted
		ui.Text(c, a.tr("Convert recording")).FontSize(22).FontWeight(600)
		ui.Text(c, filepath.Base(r.Path)).FontSize(12).TextColor(muted).Width(width).SingleLine().Tooltip(r.Path)
		ui.RadioGroup(c, func() {
			ui.Radio(c, &a.forceRepair, false, a.tr("Automatic (recommended)"))
			ui.Text(c, a.tr("Analyze the FLV and choose how to convert it. If damaged media prevents conversion, try repair automatically.")).FontSize(13).TextColor(muted).Width(width).Padding(0, 0, 6, 24)
			ui.Radio(c, &a.forceRepair, true, a.tr("Force repair"))
			ui.Text(c, a.tr("Skip normal conversion and re-encode with more tolerant settings. Damaged video or audio may be skipped or reconstructed.")).FontSize(13).TextColor(muted).Width(width).Padding(0, 0, 0, 24)
		}).Label(a.tr("Conversion method"))

		cfg := a.store.Config()
		if a.forceRepair {
			ui.Text(c, a.tr("Repair may leave visual glitches, gaps or audio sync issues. The original FLV and existing copies are always kept.")).Width(width)
			if strings.TrimSpace(cfg.FFmpegArgs) != "" {
				ui.Text(c, a.tr("Repair ignores custom FFmpeg output options.")).FontSize(12).TextColor(muted).Width(width)
			}
		} else if cfg.PostProcess && cfg.DeleteRawAfterProcessing {
			ui.Text(c, a.tr("Your cleanup setting may delete the original FLV after verification. Recovery and repair always keep it.")).Width(width)
		} else {
			ui.Text(c, a.tr("The original FLV and existing copies are kept.")).Width(width)
		}
		ui.Row(c).Justify(ui.End).Gap(10).Children(func() {
			if ui.Button(c, a.tr("Cancel")).Clicked() {
				a.conversionOpen = false
			}
			if ui.PrimaryButton(c, a.tr("Convert")).Disabled(!a.canConvert(r)).Clicked() {
				queue := a.engine.RetryProcessing
				message := "MP4 conversion queued. The original FLV is kept until processing completes."
				if a.forceRepair {
					queue = a.engine.RepairRecording
					message = "Recording repair queued. The original FLV and existing MP4 copies will be kept."
				}
				a.work(func() error {
					if err := queue(r.ID); err != nil {
						return err
					}
					a.update(func() { a.toasts = append(a.toasts, message) })
					return nil
				})
				a.conversionOpen = false
			}
		})
	})
	if !a.conversionOpen {
		a.conversionTarget = state.Recording{}
		a.forceRepair = false
	}
}

func (a *application) recordingHistoryDialog(c *ui.Context) {
	ui.Modal(c, &a.clearHistoryOpen, func() {
		ui.Text(c, a.tr("Clear recording history?")).FontSize(22).FontWeight(600)
		ui.Text(c, a.tr("Remove all completed recordings from this list?\nFiles stay on disk. Active recordings stay in the list.")).Width(400)
		ui.Row(c).Justify(ui.End).Gap(10).Children(func() {
			if ui.Button(c, a.tr("Cancel")).Clicked() {
				a.clearHistoryOpen = false
			}
			if ui.PrimaryButton(c, a.tr("Clear history")).Disabled(a.busy || a.preview).Clicked() {
				a.work(func() error {
					n, err := a.store.ClearRecordingHistory()
					if err != nil {
						return err
					}
					a.update(func() {
						message := a.tr("%d recordings removed from history. Files kept.", n)
						if n == 1 {
							message = a.tr("1 recording removed from history. File kept.")
						}
						a.toasts = append(a.toasts, message)
					})
					return nil
				})
				a.clearHistoryOpen = false
			}
		})
	})
}
