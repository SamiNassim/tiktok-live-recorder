package app

import (
	"math"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"tiktok-live-recorder/internal/monitor"
	"tiktok-live-recorder/internal/state"
)

func (a *application) streamers(c *ui.Context) {
	t := c.Theme()
	header(c, a.tr("Streamers"), a.tr("%d streamers  ·  %d recording  ·  %d recording paused  ·  %d monitoring paused", len(a.snapshot.Rows), a.snapshot.Recording, a.snapshot.RecordingPaused, a.snapshot.MonitoringPaused), func() {
		if ui.PrimaryButton(c, a.tr("+  Add streamer")).Height(36).Clicked() {
			a.addOpen = true
		}
	})
	ui.Column(c).Grow(1).MinHeight(0).FillWidth().Background(t.Surface).Border(1, t.Border).Radius(8).Children(func() {
		ui.Row(c).Padding(16).Gap(10).Wrap().AlignItems(ui.Center).FillWidth().Children(func() {
			ui.SearchField(c, &a.query).Placeholder(a.tr("Search streamers…")).Label(a.tr("Search streamers")).Grow(1).MinWidth(140).Height(34)
			a.selectOption(c, &a.status, []string{"All statuses", "Recording", "Live", "Offline", "Reconnecting", "Recording paused", "Monitoring paused", "Live · access needed", "Not found", "Needs attention", "Waiting", "Finalizing"}).Width(160).Height(34).Label(a.tr("Filter status"))
			a.selectOption(c, &a.priority, []string{"All priorities", "Normal priority", "Low priority"}).Width(150).Height(34).Label(a.tr("Filter priority"))
			a.selectOption(c, &a.order, []string{"Last recorded", "Name", "Date added", "Status"}).Width(144).Height(34).Label(a.tr("Sort streamers"))
		})
		ui.Divider(c)
		rows := a.streamerRows()
		a.streamList.Key = func(i int) any { return rows[i].Streamer.ID }
		a.streamList.KeepOffset = true
		a.streamList.Selected = &a.streamSelected
		a.streamList.CellMenu = func(m *ui.Menu, row, _ int) { a.streamMenu(m, rows[row]) }
		if len(rows) == 0 {
			ui.Column(c).Grow(1).FillWidth().Center().Gap(12).Children(func() {
				title, subtitle := "No streamers yet", "Add a TikTok username or profile URL. An account in Settings is optional for public streams."
				if len(a.snapshot.Rows) > 0 {
					title = "No matching streamers"
					subtitle = "Try another search or filter."
				}
				ui.Text(c, a.tr(title)).FontSize(20).FontWeight(600)
				ui.Text(c, a.tr(subtitle)).TextColor(t.TextMuted)
			})
		} else {
			columns := []ui.TableColumn{{Title: a.tr("Streamer"), MinWidth: 160}, {Title: a.tr("Status"), Width: 160}, {Title: a.tr("Duration"), Width: 80}, {Title: a.tr("Last recorded"), Width: 140}, {Title: a.tr("Next check"), Width: 100}, {Title: a.tr("Priority"), Width: 80}, {Title: "", ID: "actions", Width: 52, Fixed: true}}
			// Native selection uses the monochrome accent as its background.
			// Explicit cell colors must follow that change as inherited text does.
			selectedTheme := palette(!t.Dark)
			first, last := a.streamList.Visible()
			if ui.Table(c, &a.streamList, columns, len(rows), func(row, col int) {
				r := rows[row]
				rowTheme := t
				if row == a.streamSelected {
					rowTheme = selectedTheme
				}
				switch col {
				case 0:
					ui.Row(c).Height(58).Gap(12).AlignItems(ui.Center).Children(func() {
						initial, _ := utf8.DecodeRuneInString(r.Streamer.DisplayName())
						if avatar := a.avatar(c, r.Streamer.Avatar); avatar != nil {
							ui.Image(c, avatar).Size(34, 34).Radius(17)
						} else {
							ui.Box(c).Size(34, 34).Radius(17).Background(rowTheme.Accent.Alpha(0.15)).Center().Children(func() { ui.Text(c, strings.ToUpper(string(initial))).FontWeight(600).TextColor(rowTheme.Accent) })
						}
						ui.Column(c).Grow(1).MinWidth(0).Gap(4).Children(func() {
							ui.Text(c, r.Streamer.DisplayName()).FontWeight(600).SingleLine()
							ui.Text(c, "@"+r.Streamer.ID).FontSize(11).TextColor(rowTheme.TextMuted).SingleLine()
						})
					})
				case 1:
					color := rowTheme.TextMuted
					switch r.Status {
					case "Recording":
						color = rowTheme.Danger
					case "Live":
						color = rowTheme.Success
					case "Monitoring paused":
						color = rowTheme.Warning
					case "Checking", "Starting", "Reconnecting":
						color = rowTheme.Accent
					case "Needs attention", "Live · access needed", "Not found":
						color = rowTheme.Warning
					}
					ui.Column(c).Gap(4).Children(func() {
						detail := a.errorText(r.Error)
						if !r.LiveCheckedAt.IsZero() {
							if detail != "" {
								detail += "\n"
							}
							detail += a.tr("Last verified: %s", a.timestamp(r.LiveCheckedAt))
						}
						label := a.tr(r.Status)
						ui.Text(c, "●  "+label).FontSize(12).TextColor(color).SingleLine().Tooltip(detail)
						if r.Error != "" {
							if ui.ButtonBase(c).Label(a.tr("View related logs for @%s", r.Streamer.ID)).Children(func() {
								ui.Text(c, a.tr("View logs")).FontSize(10).TextColor(rowTheme.Accent)
							}).Clicked() {
								a.viewStreamerLogs(r.Streamer.ID)
							}
						}
						if r.Streamer.RecordingPaused && !r.Streamer.Paused {
							ui.Text(c, a.tr("Recording paused")).FontSize(10).TextColor(rowTheme.Warning)
						}
					})
				case 2:
					label := "—"
					if !r.StartedAt.IsZero() {
						elapsed := c.Now().Sub(r.StartedAt)
						if row >= first && row <= last {
							refreshClock(c, elapsed, false)
						}
						label = a.duration(elapsed)
					}
					ui.Text(c, label).FontSize(12)
				case 3:
					ui.Text(c, a.timestamp(r.Streamer.LastRecordedAt)).FontSize(11).TextColor(rowTheme.TextMuted)
				case 4:
					label := "—"
					if a.snapshot.Polling && !r.NextCheck.IsZero() && r.Status != "Recording" && !r.Streamer.Paused {
						remaining := r.NextCheck.Sub(c.Now())
						if row >= first && row <= last {
							refreshClock(c, remaining, true)
						}
						label = a.tr("In %s", a.duration(remaining))
					}
					ui.Text(c, label).FontSize(11).TextColor(rowTheme.TextMuted)
				case 5:
					label := a.tr("Normal")
					if r.Streamer.LowPriority {
						label = a.tr("Low")
					}
					ui.Text(c, label).FontSize(11).TextColor(rowTheme.TextMuted)
				case 6:
					ui.ButtonBase(c).Label(a.tr("Actions for %s", r.Streamer.DisplayName())).Size(32, 30).Radius(5).Border(1, rowTheme.Border).Background(rowTheme.Surface).Children(func() {
						ui.Icon(c, dotsIcon).Size(18, 18).TextColor(rowTheme.Text)
					}).Menu(func(m *ui.Menu) { a.streamMenu(m, r) })
				}
			}).Grow(1).MinHeight(0).FillWidth().Submitted() && a.streamSelected >= 0 && a.streamSelected < len(rows) {
				a.viewStreamerLogs(rows[a.streamSelected].Streamer.ID)
			}
		}
		ui.Divider(c)
		ui.Row(c).Padding(14, 18).FillWidth().Children(func() {
			ui.Text(c, a.tr("%d of %d streamers", len(rows), len(a.snapshot.Rows))).FontSize(11).TextColor(t.TextMuted).Grow(1)
			ui.Text(c, a.tr("Sorted by %s", strings.ToLower(a.tr(a.order)))).FontSize(11).TextColor(t.TextMuted)
		})
	})
}

func (a *application) streamMenu(m *ui.Menu, r monitor.Row) {
	s := r.Streamer
	if m.Item(a.tr("View related logs")).Chosen() {
		a.viewStreamerLogs(s.ID)
	}
	if r.Error != "" {
		if m.Item(a.tr("Retry check")).Disabled(a.busy || !a.canRetryCheck(r)).Chosen() {
			a.retryCheck(s.ID)
		}
	}
	m.Separator()
	if m.Item(a.tr("Open TikTok page")).Chosen() {
		_ = mygo.Shell.OpenExternal("https://www.tiktok.com/@" + s.ID + "/live")
	}
	if m.Item(a.tr("Rename…")).Chosen() {
		a.renameID = s.ID
		a.renameName = s.CustomName
		a.renameOpen = true
	}
	pause := "Pause monitoring"
	if s.Paused {
		pause = "Resume monitoring"
	}
	recordingAction := "Pause recording"
	if s.RecordingPaused {
		recordingAction = "Resume recording"
	}
	if m.Item(a.tr(recordingAction)).Disabled(a.preview).Chosen() {
		a.work(func() error {
			if err := a.engine.SetRecordingPaused(s.ID, !s.RecordingPaused); err != nil {
				return err
			}
			message := "Recording paused; monitoring remains active"
			if s.RecordingPaused {
				message = "Recording enabled; checking stream"
			}
			if s.Paused {
				message = "Recording preference saved; monitoring is still paused"
			}
			a.update(func() { a.toasts = append(a.toasts, message) })
			return nil
		})
	}
	if m.Item(a.tr(pause)).Disabled(a.preview).Chosen() {
		a.work(func() error { return a.engine.SetMonitoringPaused(s.ID, !s.Paused) })
	}
	priority := "Set low priority"
	if s.LowPriority {
		priority = "Set normal priority"
	}
	if m.Item(a.tr(priority)).Disabled(a.preview).Chosen() {
		a.work(func() error { return a.engine.Edit(s.ID, func(v *state.Streamer) { v.LowPriority = !v.LowPriority }) })
	}
	if r.Status == "Recording" {
		m.Separator()
		if m.Item(a.tr("Show recording in folder")).Chosen() {
			a.reveal(r.Path)
		}
	}
	m.Separator()
	if m.Item(a.tr("Remove streamer…")).Disabled(a.preview).Chosen() {
		a.removeID = s.ID
		a.removeOpen = true
	}
}

func (a *application) logsPage(c *ui.Context) {
	t := c.Theme()
	header(c, a.tr("Logs"), a.tr("Monitoring, account, and recording events from this device."), func() {
		if ui.Button(c, a.tr("Open log folder")).Clicked() {
			a.openFolder(a.store.Directory())
		}
	})
	ui.Column(c).Grow(1).MinHeight(0).FillWidth().Background(t.Surface).Border(1, t.Border).Radius(8).Children(func() {
		if a.logStreamer != "" {
			ui.Row(c).Padding(12, 16).Gap(12).AlignItems(ui.Center).FillWidth().Children(func() {
				ui.Text(c, a.tr("Logs for @%s", a.logStreamer)).FontSize(12).FontWeight(600).Grow(1)
				if ui.Button(c, a.tr("Show all streamers")).Clicked() {
					a.logStreamer = ""
					a.logList.ScrollTo(0, ui.Start)
				}
			})
			a.streamerLogIssue(c)
			ui.Divider(c)
		}
		ui.Row(c).Padding(16).Gap(12).FillWidth().Children(func() {
			ui.SearchField(c, &a.logQuery).Placeholder(a.tr("Search logs…")).Label(a.tr("Search logs")).Grow(1).Height(34)
			a.selectOption(c, &a.level, []string{"All levels", "ERROR", "WARN", "INFO", "DEBUG"}).Label(a.tr("Log level")).Width(144).Height(34)
			if ui.Button(c, a.tr("Clear view")).Height(34).Clicked() {
				a.log.ClearView()
				a.logs = nil
			}
		})
		ui.Divider(c)
		entries := a.logRows()
		a.logList.Key = func(i int) any { return entries[i].Sequence }
		a.logList.KeepOffset = true
		services := c.Services()
		a.logList.CellMenu = func(m *ui.Menu, row, _ int) { a.logMenu(m, entries[row], services) }
		if len(entries) == 0 {
			ui.Column(c).Grow(1).FillWidth().Center().Gap(10).Children(func() {
				ui.Text(c, a.tr("No matching log entries")).FontSize(16).FontWeight(600)
				ui.Text(c, a.tr("Try another search or log level. Older entries may have been cleared or rotated.")).FontSize(12).TextColor(t.TextMuted).MaxWidth(460)
			})
		} else {
			ui.Table(c, &a.logList, []ui.TableColumn{{Title: a.tr("Time"), Width: 150}, {Title: a.tr("Level"), Width: 70}, {Title: a.tr("Streamer"), Width: 140}, {Title: a.tr("Message"), MinWidth: 200}}, len(entries), func(row, col int) {
				e := entries[row]
				switch col {
				case 0:
					ui.Text(c, a.timestamp(e.Time)).FontSize(11).TextColor(t.TextMuted)
				case 1:
					color := t.Accent
					if e.Level == "WARN" {
						color = t.Warning
					}
					if e.Level == "ERROR" {
						color = t.Danger
					}
					ui.Text(c, e.Level).FontSize(11).TextColor(color)
				case 2:
					ui.Text(c, e.Streamer).FontSize(11).TextColor(t.TextMuted).SingleLine()
				case 3:
					ui.Text(c, e.Message).FontSize(12).MaxLines(4).Padding(12, 0).Selectable().Tooltip(e.Message).ContextMenu(func(m *ui.Menu) { a.logMenu(m, e, services) })
				}
			}).Grow(1).MinHeight(0).FillWidth()
		}
		ui.Divider(c)
		ui.Text(c, a.tr("%d matching · %d retained · newest first · right-click for details · disk logs rotate at 15 MB total", len(entries), len(a.logs))).Padding(14, 18).FontSize(11).TextColor(t.TextMuted)
	})
}

func (a *application) recordings(c *ui.Context) {
	t := c.Theme()
	hasCompleted := slices.ContainsFunc(a.data.Recordings, func(r state.Recording) bool { return !r.EndedAt.IsZero() })
	header(c, a.tr("Recordings"), a.tr("Original FLV recordings and processed playback copies."), func() {
		if ui.Button(c, a.tr("Clear history…")).Disabled(a.busy || a.preview || !hasCompleted).Clicked() {
			a.clearHistoryOpen = true
		}
		if ui.PrimaryButton(c, a.tr("Open recordings folder")).Clicked() {
			a.openFolder(a.cfg.RecordingPath)
		}
	})
	recordings := a.recordingRows()
	a.recordList.Key = func(i int) any { return recordings[i].ID }
	a.recordList.KeepOffset = true
	services := c.Services()
	a.recordList.CellMenu = func(m *ui.Menu, row, _ int) { a.recordingMenu(m, recordings[row], services) }
	first, last := a.recordList.Visible()
	ui.Column(c).Grow(1).MinHeight(0).FillWidth().Background(t.Surface).Border(1, t.Border).Radius(8).Children(func() {
		ui.Table(c, &a.recordList, []ui.TableColumn{{Title: a.tr("Streamer"), Width: 150}, {Title: a.tr("Started"), Width: 150}, {Title: a.tr("Duration"), Width: 90}, {Title: a.tr("Size"), Width: 85}, {Title: a.tr("File"), MinWidth: 140}, {Title: "", ID: "open", Width: 75}}, len(recordings), func(row, col int) {
			r := recordings[row]
			switch col {
			case 0:
				ui.Text(c, r.Name).FontWeight(600).SingleLine()
			case 1:
				ui.Text(c, a.timestamp(r.StartedAt)).FontSize(11)
			case 2:
				d := c.Now().Sub(r.StartedAt)
				if !r.EndedAt.IsZero() {
					d = r.EndedAt.Sub(r.StartedAt)
				} else if row >= first && row <= last {
					refreshClock(c, d, false)
				}
				ui.Text(c, a.duration(d)).FontSize(11)
			case 3:
				label := bytesLabel(r.Bytes)
				if r.EndedAt.IsZero() {
					label = a.tr("Recording…")
				}
				ui.Text(c, label).FontSize(11)
			case 4:
				rawLabel := a.tr("Original FLV: %s", r.Path)
				if r.RawDeleted {
					rawLabel = a.tr("Original FLV (deleted after processing): %s", r.Path)
				}
				// Reserve the same two-line space throughout a conversion so
				// progress updates and completion never move neighboring rows.
				ui.Column(c).Grow(1).MinWidth(0).Height(44).Justify(ui.Center).Gap(3).Padding(7, 0).Children(func() {
					tooltip := rawLabel + "\n" + a.tr("Playback copy: %s", r.ProcessedPath) + "\n" + a.errorText(r.Error)
					if job, ok := a.snapshot.Processing[r.Path]; ok {
						tooltip += "\n" + a.conversionDetails(job, c.Now())
						if !job.StartedAt.IsZero() {
							if row >= first && row <= last {
								refreshClock(c, c.Now().Sub(job.StartedAt), false)
							}
						}
						label := "Creating MP4…"
						if job.Repair {
							label = "Repairing MP4…"
						}
						ui.Text(c, a.tr(label)).FontSize(12).SingleLine().Tooltip(tooltip)
						ui.Text(c, a.conversionStatus(job)).FontSize(11).TextColor(t.Warning).SingleLine().Tooltip(tooltip)
					} else {
						ui.Text(c, filepath.Base(recordingPlaybackPath(r))).FontSize(11).SingleLine().Tooltip(tooltip)
					}
				})
			case 5:
				if ui.Button(c, a.tr("Show")).Clicked() {
					a.reveal(recordingPlaybackPath(r))
				}
			}
		}).Grow(1).MinHeight(0).FillWidth()
		ui.Text(c, a.tr("%d recordings in history · clearing history never deletes files", len(recordings))).FontSize(11).TextColor(t.TextMuted).Padding(14, 18)
	})
}

func section(c *ui.Context, title, subtitle string, body func()) ui.Element {
	t := c.Theme()
	return ui.Column(c).FillWidth().Padding(20).Gap(15).Background(t.Surface).Border(1, t.Border).Radius(8).Children(func() {
		ui.Text(c, title).FontSize(16).FontWeight(600)
		if subtitle != "" {
			ui.Text(c, subtitle).TextColor(t.TextMuted).FontSize(12).MaxLines(3)
		}
		body()
	})
}
func toggle(c *ui.Context, label, detail string, value *bool) ui.Element {
	var control ui.Element
	ui.Row(c).FillWidth().Gap(20).AlignItems(ui.Center).Children(func() {
		ui.Column(c).Grow(1).Gap(4).Children(func() {
			ui.Text(c, label).FontWeight(500)
			if detail != "" {
				ui.Text(c, detail).TextColor(c.Theme().TextMuted).FontSize(11).MaxLines(3)
			}
		})
		control = ui.Switch(c, value).Label(label)
	})
	return control
}
func number(c *ui.Context, label string, value *float64, lo, hi float64) {
	ui.Column(c).Grow(1).Gap(8).Children(func() {
		ui.Text(c, label).FontSize(11).TextColor(c.Theme().TextMuted)
		ui.NumberInput(c, value, lo, hi, 1).FillWidth().Height(34).Label(label)
	})
}

func (a *application) pollingQueue(c *ui.Context) {
	inactive := !a.cfg.PollingEnabled
	ui.Column(c).FillWidth().Disabled(inactive).Children(func() {
		section(c, a.tr("Polling queue"), a.tr("Checks are serialized and spaced globally. Streamers being recorded are excluded from API checks."), func() {
			ui.Row(c).Gap(18).FillWidth().Children(func() {
				number(c, a.tr("Normal interval (seconds)"), &a.normalSeconds, 10, 1800)
				number(c, a.tr("Low-priority interval (seconds)"), &a.coldSeconds, 10, 7200)
				number(c, a.tr("Between requests (seconds)"), &a.delaySeconds, 1, 30)
			})
			eligible := a.snapshot.QueueTargets
			cfg := a.cfg
			cfg.PollSeconds = int(a.normalSeconds)
			cfg.ColdSeconds = int(a.coldSeconds)
			cfg.RequestDelaySeconds = int(a.delaySeconds)
			normal, cold := monitor.EffectiveIntervals(cfg, max(eligible, 0))
			ui.Text(c, a.tr("Queue calculator · %d eligible streamers\nEstimated cadence: normal %s  /  low priority %s\nQueue floor: %s. Network latency can increase these estimates.", eligible, a.duration(normal), a.duration(cold), a.duration(time.Duration(max(eligible, 0)*cfg.RequestDelaySeconds)*time.Second))).Padding(14).FillWidth().Radius(6).Background(c.Theme().Accent.Alpha(0.08)).FontSize(12)
			if inactive {
				ui.Text(c, a.tr("Monitoring is disabled. Existing recordings continue until paused or the stream ends.")).FontSize(11).TextColor(c.Theme().TextMuted)
			}
			toggle(c, a.tr("Promote low-priority streamers when live"), a.tr("Move a low-priority account to the normal queue after recording starts."), &a.cfg.AutoPromote)
		})
	})
}

func (a *application) settings(c *ui.Context) {
	t := c.Theme()
	header(c, a.tr("Settings"), a.tr("Your account, polling queue, and raw recording workflow."), func() {
		if a.unsavedSettings() {
			ui.Row(c).AlignItems(ui.Center).Gap(6).Shrink(0).TextColor(t.Warning).Children(func() {
				ui.Icon(c, warningIcon).Size(16, 16).Label(a.tr("Unsaved settings warning"))
				ui.Text(c, a.tr("Unsaved settings")).FontSize(12).FontWeight(500)
			})
		}
		if ui.PrimaryButton(c, a.tr("Save settings")).Disabled(a.busy || a.preview || a.ffmpegInstalling).Height(36).Clicked() {
			cfg := a.settingsConfig()
			a.work(func() error { return a.saveSettings(cfg) })
		}
	})
	if a.accountSettingsRequested {
		// Reveal from below so the native scroller aligns the section's start,
		// rather than only bringing its bottom into view. Layout sets the offset.
		a.settingsScroll.Y = math.MaxInt32
	}
	ui.Scroll(c).Label(a.tr("Settings sections")).TrackScroll(&a.settingsScroll).Grow(1).MinHeight(0).FillWidth().Gap(18).DrawOver(func(p *ui.Painter, r ui.Rect) {
		// A click may rebuild the view before layout; consume only after drawing.
		a.accountSettingsRequested = false
		drawScrollFades(p, r, &a.settingsScroll, t.Background)
	}).Children(func() {
		section(c, a.tr("Monitoring"), a.tr("One paced queue checks usernames directly. No running browser is needed."), func() {
			toggle(c, a.tr("Enable monitoring"), a.tr("Check for live streams automatically. Disabling checks does not interrupt an active recording."), &a.cfg.PollingEnabled)
		})
		accountSection := section(c, a.tr("TikTok account"), a.tr("Optional for public streams. A valid account may be needed for login-restricted streams."), func() {
			ui.Row(c).Gap(10).FillWidth().Children(func() {
				if ui.TextInput(c, &a.cfg.Cookie).Password().Placeholder(a.tr("Paste the sessionid cookie value")).Label(a.tr("TikTok sessionid")).Grow(1).Height(34).Changed() {
					a.cookieChanged()
				}
				if ui.Button(c, a.tr("Paste cookie")).Clicked() {
					a.paste(&a.cfg.Cookie)
					a.cookieChanged()
				}
				if ui.Button(c, a.tr("Validate account")).Disabled(a.validating).Clicked() {
					a.validateCookie()
				}
			})
			if a.account != nil {
				ui.Text(c, a.tr("Authenticated as %s · @%s", a.account.Name, a.account.Username)).TextColor(t.Success).Selectable()
			} else if a.accountMessage != "" {
				ui.Text(c, a.errorText(a.accountMessage)).TextColor(t.Warning).Selectable()
			}
			ui.Text(c, a.tr("1. Sign in at tiktok.com in your browser.\n2. Open Developer Tools → Application → Cookies → https://www.tiktok.com.\n3. Copy the Value of sessionid. Paste it above, validate, and save.")).FontSize(12).TextColor(t.TextMuted).Selectable()
			ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Start).TextColor(t.Danger).Children(func() {
				ui.Icon(c, warningIcon).Size(16, 16).Shrink(0).Label(a.tr("TikTok account warning"))
				ui.Text(c, a.tr("A new account dedicated to this app is strongly recommended. Your session grants account access. If it expires, copy a fresh sessionid value. The account must have permission to view the stream.")).Grow(1).MinWidth(0).FontSize(11)
			})
		})
		if a.accountSettingsRequested {
			accountSection.ScrollIntoView()
		}
		a.languageSettings(c)
		a.proxySettings(c)
		a.pollingQueue(c)
		section(c, a.trContext("settings", "Recording"), a.tr("The original stream is recorded byte for byte as FLV."), func() {
			ui.Row(c).FillWidth().Gap(10).Children(func() {
				ui.TextInput(c, &a.cfg.RecordingPath).Grow(1).Label(a.tr("Recording folder")).Height(34)
				if ui.Button(c, a.tr("Choose folder…")).Clicked() {
					a.choosePath(true, &a.cfg.RecordingPath)
				}
			})
			toggle(c, a.tr("Separate folder for each streamer"), a.tr("Folder names start with @username, followed by the display name."), &a.cfg.FolderPerStreamer)
			a.splitSettings(c)
			toggle(c, a.tr("Create a processed copy with FFmpeg"), a.tr("Creates a verified MP4 after recording ends. Copies compatible streams and automatically re-encodes when needed for continuous playback."), &a.cfg.PostProcess)
			if !a.cfg.PostProcess {
				a.cfg.DeleteRawAfterProcessing = false
			}
			ui.Column(c).FillWidth().Gap(10).Disabled(!a.cfg.PostProcess).Children(func() {
				toggle(c, a.tr("Delete original FLV after processing"), a.tr("Off by default. Permanently deletes the FLV only after the copy is verified and saved. Keep it if you need the untouched source, especially if the video is re-encoded."), &a.cfg.DeleteRawAfterProcessing)
				ui.TextInput(c, &a.cfg.FFmpegArgs).FillWidth().Height(36).Label(a.tr("Custom FFmpeg output options")).Placeholder(a.tr("Automatic"))
				ui.Text(c, a.tr("Leave blank for automatic processing. Custom options apply to the final MP4.")).FontSize(11).TextColor(t.TextMuted).MaxLines(3)
			})
			ui.Row(c).FillWidth().Gap(10).Children(func() {
				if ui.TextInput(c, &a.cfg.FFmpegPath).Placeholder(a.tr("ffmpeg (from PATH)")).Grow(1).Height(34).Label(a.tr("FFmpeg executable")).Disabled(a.ffmpegInstalling).Changed() {
					a.ffmpeg = false
				}
				if ui.Button(c, a.tr("Choose FFmpeg…")).Disabled(a.ffmpegInstalling || a.preview).Clicked() {
					a.choosePath(false, &a.cfg.FFmpegPath)
				}
			})
			ui.Text(c, a.tr("Leave blank to use FFmpeg from PATH or an automatically detected installation. Guided setup fills in its installed path.")).FontSize(11).TextColor(t.TextMuted).MaxLines(3)
			ui.Row(c).AlignItems(ui.Center).FillWidth().Gap(12).Children(func() {
				label := "FFmpeg is ready for optional processing"
				color := t.Success
				if !a.ffmpeg {
					label = "FFmpeg not found · raw FLV recording still works"
					color = t.Warning
				}
				if a.ffmpegChecking {
					label = "Checking FFmpeg…"
				}
				ui.Text(c, a.tr(label)).FontSize(12).TextColor(color).Grow(1)
				if !a.ffmpeg && ui.Button(c, a.tr("Install FFmpeg…")).Disabled(a.ffmpegChecking || a.preview).Clicked() {
					a.ffmpegOpen = true
				}
				if ui.Button(c, a.tr("Check again")).Disabled(a.ffmpegChecking || a.ffmpegInstalling || a.preview).Clicked() {
					a.checkFFmpeg(false)
				}
			})
		})
		section(c, a.tr("Application"), a.tr("Appearance, desktop notifications, and local files."), func() {
			ui.Row(c).FillWidth().AlignItems(ui.Center).Children(func() {
				ui.Text(c, a.tr("Appearance")).Grow(1)
				a.selectOption(c, &a.cfg.Theme, []string{"system", "dark", "light"}).Width(150).Label(a.tr("Appearance"))
			})
			toggle(c, a.tr("Notify when recording starts"), "", &a.cfg.Notifications)
			ui.Text(c, a.tr("Config, data, and circular logs: %s", a.store.Directory())).FontSize(11).TextColor(t.TextMuted).Selectable()
			ui.Row(c).Gap(10).Children(func() {
				if ui.Button(c, a.tr("Open configuration folder")).Clicked() {
					a.openFolder(a.store.Directory())
				}
				if ui.Button(c, a.tr("Open recordings")).Clicked() {
					a.openFolder(a.cfg.RecordingPath)
				}
			})
		})
	})
}

func (a *application) dialogs(c *ui.Context) {
	a.ffmpegDialog(c)
	a.recordingHistoryDialog(c)
	a.recordingConversionDialog(c)
	ui.Modal(c, &a.addOpen, func() {
		ui.Text(c, a.tr("Add a streamer")).FontSize(22).FontWeight(600)
		ui.Text(c, a.tr("Paste a TikTok profile/live URL, or enter a username.")).TextColor(c.Theme().TextMuted)
		ui.TextInput(c, &a.addID).Placeholder(a.tr("@username or https://www.tiktok.com/@username/live")).Label(a.tr("New streamer ID")).Width(400)
		ui.TextInput(c, &a.addName).Placeholder(a.tr("Custom name (optional)")).Label(a.tr("Custom name")).Width(400)
		ui.Row(c).Justify(ui.End).Gap(10).Children(func() {
			if ui.Button(c, a.tr("Cancel")).Clicked() {
				a.addOpen = false
			}
			if ui.PrimaryButton(c, a.tr("Add streamer")).Disabled(a.busy || a.preview).Clicked() {
				id, name := a.addID, a.addName
				a.work(func() error {
					err := a.engine.Add(id, name)
					if err == nil {
						a.update(func() { a.addOpen = false; a.addID = ""; a.addName = "" })
					}
					return err
				})
			}
		})
	})
	ui.Modal(c, &a.renameOpen, func() {
		ui.Text(c, a.tr("Rename streamer")).FontSize(22).FontWeight(600)
		ui.TextInput(c, &a.renameName).Placeholder(a.tr("Leave empty to use TikTok's name")).Label(a.tr("Streamer name")).Width(400)
		ui.Row(c).Justify(ui.End).Gap(10).Children(func() {
			if ui.Button(c, a.tr("Cancel")).Clicked() {
				a.renameOpen = false
			}
			if ui.PrimaryButton(c, a.tr("Rename")).Disabled(a.preview).Clicked() {
				id, name := a.renameID, strings.TrimSpace(a.renameName)
				a.work(func() error { return a.engine.Edit(id, func(s *state.Streamer) { s.CustomName = name }) })
				a.renameOpen = false
			}
		})
	})
	ui.Modal(c, &a.removeOpen, func() {
		ui.Text(c, a.tr("Remove this streamer?")).FontSize(22).FontWeight(600)
		ui.Text(c, a.tr("Monitoring stops and any active recording is finalized.\nExisting recording files are kept.")).Width(400)
		ui.Row(c).Justify(ui.End).Gap(10).Children(func() {
			if ui.Button(c, a.tr("Cancel")).Clicked() {
				a.removeOpen = false
			}
			if ui.PrimaryButton(c, a.tr("Remove streamer")).Clicked() {
				id := a.removeID
				a.work(func() error {
					if err := a.engine.Remove(id); err != nil {
						return err
					}
					a.update(func() { a.toasts = append(a.toasts, "Streamer removed") })
					return nil
				})
				a.removeOpen = false
			}
		})
	})
}
