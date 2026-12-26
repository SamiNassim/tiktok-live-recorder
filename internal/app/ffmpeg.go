package app

import (
	"context"
	"fmt"

	"github.com/egoist/mygo/ui"
	"tiktok-live-recorder/internal/ffmpeg"
)

func (a *application) checkFFmpeg(prompt bool) {
	if a.ffmpegChecking || a.ffmpegInstalling {
		return
	}
	a.ffmpegChecking = true
	quiet := a.starting && !a.cfg.PostProcess
	a.starting = false
	configured := a.cfg.FFmpegPath
	go func() {
		_, err := ffmpeg.Check(a.ctx, configured)
		a.update(func() {
			a.ffmpegChecking = false
			if a.cfg.FFmpegPath != configured {
				a.ffmpeg = false
				return
			}
			a.ffmpeg = err == nil
			if err != nil && prompt {
				a.ffmpegOpen = true
			}
			if err != nil && !prompt && !quiet {
				a.message = err.Error()
			}
			if err == nil && !prompt && !quiet {
				a.toasts = append(a.toasts, "FFmpeg is ready")
			}
		})
	}()
}

func (a *application) installFFmpeg() {
	if a.ffmpegInstalling {
		return
	}
	ctx, cancel := context.WithCancel(a.ctx)
	a.ffmpegCancel = cancel
	a.ffmpegInstalling = true
	a.ffmpegError = ""
	a.ffmpegProgress = ffmpeg.Progress{Stage: "Starting download…"}
	go func() {
		defer cancel()
		installed, err := ffmpeg.Install(ctx, func(p ffmpeg.Progress) {
			a.update(func() { a.ffmpegProgress = p })
		})
		if err == nil {
			// Show and persist the exact executable selected by the guided setup.
			cfg := a.store.Config()
			cfg.FFmpegPath = installed
			err = a.store.SaveConfig(cfg)
		}
		canceled := ctx.Err() != nil
		a.update(func() {
			a.ffmpegInstalling = false
			a.ffmpegCancel = nil
			a.ffmpegProgress = ffmpeg.Progress{}
			if canceled {
				a.ffmpegError = "Download canceled. You can retry whenever you’re ready."
				return
			}
			if err != nil {
				a.ffmpegError = err.Error()
				return
			}
			a.cfg.FFmpegPath = installed
			a.ffmpeg = true
			a.ffmpegOpen = false
			a.toasts = append(a.toasts, "FFmpeg installed. You’re ready to record.")
			a.log.Write("INFO", "setup", "FFmpeg installed in the per-user application directory")
		})
	}()
}

func (a *application) ffmpegDialog(c *ui.Context) {
	ui.Modal(c, &a.ffmpegOpen, func() {
		ui.Text(c, a.tr("Set up playback copies")).FontSize(22).FontWeight(600)
		ui.Text(c, a.tr("FFmpeg creates playback copies after recording ends. Install it for better player compatibility. Original FLVs are kept by default, and raw recording works without FFmpeg.")).Width(450).MaxLines(4)
		provider, sourceErr := ffmpeg.DownloadProvider()
		if sourceErr == nil {
			ui.Text(c, a.tr("Downloads a third-party FFmpeg build from %s and verifies its checksum. Installs only for your user account; no administrator access or PATH changes.", provider)).Width(450).FontSize(12).TextColor(c.Theme().TextMuted).MaxLines(5)
		} else {
			ui.Text(c, a.tr(sourceErr.Error())).Width(450).TextColor(c.Theme().Warning).MaxLines(4)
		}
		if p := a.ffmpegProgress; p.Stage != "" {
			text := a.tr(p.Stage)
			if p.Received > 0 {
				text += fmt.Sprintf(" %.1f MB", float64(p.Received)/(1<<20))
				if p.Total > 0 {
					text += fmt.Sprintf(" / %.1f MB", float64(p.Total)/(1<<20))
				}
			}
			ui.Text(c, text).TextColor(c.Theme().Accent)
		}
		if a.ffmpegError != "" {
			ui.Text(c, a.errorText(a.ffmpegError)).Width(450).TextColor(c.Theme().Danger).MaxLines(5)
		}
		ui.Row(c).FillWidth().Justify(ui.End).Gap(10).Children(func() {
			if a.ffmpegInstalling {
				if ui.Button(c, a.tr("Cancel download")).Clicked() && a.ffmpegCancel != nil {
					a.ffmpegCancel()
				}
				return
			}
			if ui.Button(c, a.tr("Later")).Clicked() {
				a.ffmpegOpen = false
			}
			if ui.PrimaryButton(c, a.tr("Download and install")).Disabled(sourceErr != nil || a.preview).Clicked() {
				a.installFFmpeg()
			}
		})
	})
}
