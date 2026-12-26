<h1 align="center">
  <a href="https://github.com/SamiNassim/tiktok-live-recorder/releases">
    <picture>
      <source media="(prefers-color-scheme: dark)" srcset="internal/assets/AppIcon.icon/Assets/Dark.png">
      <img src="internal/assets/AppIcon.icon/Assets/Light.png" alt="TikTok Live Recorder icon" width="128" height="128">
    </picture>
  </a>
  <br>
  TikTok Live Recorder
</h1>

<p align="center">
  <a href="https://awesomemygo.dev/apps/tiktok-live-recorder"><img src="https://awesomemygo.dev/badge.svg" alt="Listed on Awesome MyGo"></a>
</p>

A native desktop app for automatically recording TikTok livestreams on macOS,
Windows, and Linux. Written in Go with mygo NativeUI: no web frontend, emulator,
or running browser is needed for monitoring and recording.

![TikTok Live Recorder interface with demo data](assets/screenshot.webp)

## Download and open

Download the app from [Releases](https://github.com/SamiNassim/tiktok-live-recorder/releases).
The macOS app supports both Apple silicon and Intel Macs; Windows and Linux
downloads are for x64. You do not need Go to run the app.

Releases do not use verified Apple or Windows publisher certificates, and macOS
builds are not notarized by Apple. Your computer may warn you on first launch.
Only continue if you trust the source of the download.

### macOS

1. Open the downloaded `.dmg` and drag **TikTok Live Recorder** to **Applications**.
   If you downloaded a `.zip` instead, extract it and move the app to **Applications**.
2. Try opening the app once. If macOS says the developer cannot be verified or
   Apple cannot check it, dismiss the warning.
3. Open **System Settings → Privacy & Security**, scroll to **Security**, and click
   **Open Anyway** beside the message about TikTok Live Recorder. Confirm **Open**
   and authenticate if asked.

This makes an exception for this app; do not disable Gatekeeper system-wide.
See [Apple's instructions](https://support.apple.com/en-us/102445).

### Windows

Download and run the portable `.exe`. No installation is needed. If Windows displays
**Windows protected your PC**, choose **More info → Run anyway**, if available.
An unsigned release may show **Unknown publisher**.

Some Windows security settings or work/school policies block unsigned apps
entirely. Do not turn off system-wide protections to work around that restriction.
See [Microsoft's explanation](https://learn.microsoft.com/en-us/windows/apps/package-and-deploy/smartscreen-reputation).

### Linux

On Debian/Ubuntu, install the `.deb` with your package manager. Alternatively,
extract the `.tar.gz`, open a terminal in the extracted folder, and run:

```sh
chmod +x tiktok-live-recorder
./tiktok-live-recorder
```

## Getting started

1. Open the app and choose your recording folder in **Settings**.
   If FFmpeg is missing, accept the guided setup to create MP4 playback copies.
   Click **Save settings** after making changes.
2. Click **Add streamer** and enter a username, `@username`, or a profile/live URL
   such as `https://www.tiktok.com/@tiktok/live` for TikTok’s official account.
3. Leave monitoring enabled and keep the app running. The app checks the queue
   and starts recording when it finds a playable live stream.

Public streams can work without an account. If TikTok requires login or limits
access, add a signed-in browser session as described below. Authentication does
not grant access to streams that your account is not permitted to watch.

## Interface language

On the first launch without a saved language, the app selects the first supported
language in your system’s preferred-language list. It saves that choice and
uses English if none of your preferred languages are supported.

For Chinese, an explicit script preference takes priority. `zh-Hans` selects
Simplified Chinese and `zh-Hant` selects Traditional Chinese. Without an explicit
script, `zh-TW`, `zh-HK`, and `zh-MO` select Traditional Chinese. A general `zh`
preference selects Simplified Chinese.

To switch languages, open **Settings → Language / 语言**, choose **English**,
**简体中文**, or **繁體中文**, then click **Save settings**. The change takes
effect immediately. In Chinese, use **设置 → 语言 / Language → 保存设置** or
**設定 → 語言 / Language → 儲存設定**.

## Account setup

**We strongly recommend creating a brand-new TikTok account dedicated to this
app rather than using your personal account.**

1. Sign in at [tiktok.com](https://www.tiktok.com/) in your browser.
2. Open Developer Tools → **Application → Cookies → https://www.tiktok.com**.
3. Find **sessionid** and copy its **Value**.
4. In the app, open **Settings → TikTok account**, click **Paste cookie**, then
   **Validate account** and **Save settings**.

Successful validation displays your account's name and username. If the session
expires, sign in again and copy a fresh sessionid value. Clear the field and save
to return to anonymous requests. Click the account indicator in the lower-left
corner to jump back to these settings.

Cookies grant account access. They are stored locally in `config.json`, not sent
to external signing services or written to application logs. Do not share your
configuration file or paste your cookies into issue reports.

## Proxy settings

**Settings → Proxy** optionally routes TikTok account validation, discovery,
thumbnails, and recordings through an HTTP, HTTPS, or SOCKS5 proxy. Enter the
proxy URL with its port, then use the separate username and password fields if
required. Save settings to apply it. Credentials are stored locally in the
configuration file. Disabling this setting preserves Go's environment proxy
behavior.

Use a fixed exit IP that works with your TikTok session and region. A proxy can
change routing; TikTok may still block that IP, restrict playback, or require a
fresh session. Account cookies are sent only to TikTok API hosts, never media
hosts. Failed proxy connections do not fall back to a direct connection.
Saving a proxy change stops active recordings safely; the monitoring queue
checks again and starts new files through the saved route when enabled.

## Recordings

Every recording starts with the **original HTTP-FLV byte stream**, saved directly
to a `.flv` file. The app does not remux it, re-encode it, repair it, or rewrite
its timestamps. This preserves the source even when another container would lose
information or expose artifacts. The app also creates a separate MP4 playback
copy by default.

- The highest-quality offered source is preferred, including HEVC. Origin
  renditions take priority; playback compatibility never causes an automatic
  downgrade to a lower-quality H.264 rendition. Raw recording never re-encodes
  the stream; custom processing options affect only the separate playback copy.
- Filenames start with `@username`. Streamer folders start with `@username`,
  followed by the display name. Separate streamer folders can be disabled in
  Settings. Existing files and folders are not renamed.
- Raw recording does **not** require FFmpeg.
- Files are synchronized to disk periodically and kept after interruptions.
  This reduces data loss; it cannot guarantee recovery from disk failure, power
  loss, or defects already present in the source stream.
- If the CDN connection ends, the app checks the streamer again. A reconnection
  creates a new raw file instead of concatenating or modifying FLV headers.
- The **Recordings** page shows local history and can reveal files in your file
  manager. Finalized entries disappear when both the raw file and any processed
  copy are deleted outside the app and the recording drive is available.
- Right-click a recording to open it, copy its path, or **Remove from history**.
  **Clear history…** removes all completed entries. These actions keep the files
  on disk and leave active recordings in the list.
- Removing a streamer never deletes existing recordings.

### Split recordings

In **Settings → Recording → Split recordings**, choose **Off**, **By duration**,
or **By file size**. Duration offers **30 minutes**, **1 hour**, or a custom
whole number of minutes. File size accepts **MB** or **GB** in decimal units,
from 1 MB to 1000 GB. These settings apply to new recordings.

Video cuts at the next keyframe, so a clip can exceed the requested duration or
size. Audio-only streams cut between audio packets. The same HTTP connection
continues across clips; splitting does not check the streamer again. Source
tags and timestamps stay unchanged. Each new FLV repeats the original stream
header and the latest metadata and codec headers to initialize playback.

Clips use numbered names ending in `_part001.flv`, `_part002.flv`, and so on.
**Group split clips in a separate folder** creates a folder for each recording
session. Disable it to save clips directly in the recording folder, or the
streamer's folder if **Separate folder for each streamer** is enabled. The two
folder preferences are independent. Reconnection starts a new recording session.

Completed clips enter **Recordings** and can be processed while the stream
continues. Optional processing and raw cleanup apply separately to each
completed clip, with the same verification and retention rules as other files.

### Playback copies and FFmpeg

**Settings → Recording → Create a processed copy with FFmpeg** is enabled by
default. After the recording ends, the app creates a separate
`.processed.mp4` file in the background and decodes it from start to finish
before making it available for playback.

Automatic conversion first scans the FLV packet headers without decoding the
recording. If it detects a switch between HEVC and H.264, timestamps that move
backward, duplicate video decode times, or a partial final packet, it skips
the stream copy and starts recovery. Otherwise, it copies compatible streams
without re-encoding by default. Some timing problems only become apparent
during conversion or verification and can still trigger recovery.

Recovery creates a continuous H.264 MP4 with AAC audio when audio is present.
It keeps every decoded picture and corrects backward or duplicate picture
times in the processed copy. Recovery omits incomplete final packets from
its temporary inputs and keeps the original FLV. Re-encoding takes longer
and can change picture quality. FFmpeg needs an H.264 encoder such as
libx264 for this step.
HEVC stream copies still require a player that supports HEVC. Existing MKV and
TS copies remain accessible from recording history.

If normal conversion and its recovery cannot process damaged media, the app
automatically tries a tolerant repair. This re-encodes with the app's repair
settings, ignores custom output options, and always keeps the original FLV.
The status changes to repair and Logs explain why it was needed. The repaired
MP4 must still pass the same complete decoding check. Disk, permissions,
settings, and cancellation failures do not trigger repair.

**The original FLV is kept by default.** If you enable **Delete original FLV
after processing**, the app verifies the copy, flushes it to disk, and saves
its history entry before removing the FLV. It keeps the original if automatic
re-encoding was needed, if processing fails or is canceled, or if cleanup
cannot safely complete. Turning processing off also turns cleanup off.
Custom output options can discard tracks or change quality.

When a copy is ready, the **Recordings** page shows it and uses it for **Open
recording**, **Show in folder**, and **Copy file path**. The right-click menu also
provides separate actions for the original FLV while it is retained. A recording
stays in history after automatic FLV cleanup. Until a copy is ready, or if
processing is disabled or fails, the raw file remains available.

To process a saved FLV, right-click its completed row in **Recordings** and
choose **Convert to MP4**. Use the same command to retry a failed conversion
or create another copy.
Select a method and click **Convert**. Each new MP4 gets a separate filename.
History switches to the new copy only after verification. Previous copies
are never overwritten.

- **Automatic (recommended)** uses the same analysis, saved output options,
  recovery and repair fallback as a newly completed recording. It is selected
  each time the dialog opens. Processing after recording always uses this
  method without opening a dialog.
- **Force repair** skips analysis and normal conversion. It re-encodes with
  tolerant decoding and ignores custom output options. Use it if a verified
  copy still has playback issues. It can skip or reconstruct damaged media,
  leaving glitches, gaps, audio sync issues or reduced quality. Repair always
  keeps the original FLV, even when automatic cleanup is enabled. The app
  verifies the separate `.repaired.mp4` before using it for playback.

The status shows the current stage and one estimated overall percentage across
conversion and verification. Recovery or repair can add work and revise the
estimate, which measures media work. Hover over the status for
processed media time, conversion speed and elapsed time. **Cancel conversion**
or **Cancel repair** stops one job independently of monitoring and recording.
Conversion has no fixed time limit. Quitting the app cancels it and keeps the
raw FLV. Failures appear in a notification and in Logs with FFmpeg diagnostics.

Leave **Custom FFmpeg output options** blank for automatic processing.
The field accepts output options only. The app supplies the input and output
paths. For example, `-map 0:v? -map 0:a? -c copy -movflags +faststart` copies
all video and audio streams into the MP4. Options that add inputs, extra
outputs, scripts, or file attachments are rejected.

FFmpeg is discovered from PATH, a previous per-user installation, or an explicit
path chosen in Settings. Guided installation downloads a third-party build,
verifies its checksum, and installs it for your user account without administrator
access or changing PATH. It is optional for raw recording and is not bundled.

## Monitoring and priorities

Monitoring uses one globally paced polling queue. There is no native TikTok
live-start listener in this version, and the app does not automatically follow
accounts or change their notification settings.

The defaults are a 75-second normal interval, a 5-minute low-priority interval,
and at least 2 seconds between API requests. Actual detection times depend on
the queue and how quickly TikTok responds.

Most checks use one request. If TikTok's web endpoint returns HTTP 403 and the
webcast endpoint confirms the streamer is offline or provides a playable stream,
the app checks webcast first for everyone in the queue. It switches back when
the web endpoint succeeds as a fallback. Both endpoints share the same request
delay and rate-limit backoff.

If web returns HTTP 403 and webcast reports **Not found**, the app tries
webcast first for that username alone. A **Not found** result from the first
endpoint ends the check after one request. Once the account is found live or
offline, the streamer returns to the queue's usual endpoint order.

After a media connection ends, the app briefly checks for a resumed stream about
every 5 seconds, for up to 2 minutes. The row shows **Reconnecting** during this
window. If the stream returns, recording starts in a new raw FLV; otherwise,
the configured polling interval resumes. These checks share the normal queue,
respect pauses and rate-limit backoff, and stop while a recording is active.

The **Polling queue** calculator estimates how your intervals and number of
eligible streamers affect the queue. Recorded streamers are excluded. Low-priority
streamers can be promoted automatically after recording starts. TikTok rate limits
cause a shared backoff rather than aggressive retries.

Use the row's **…** menu:

- **Pause recording:** stop/finalize the current raw file and keep checking live
  status. **Resume recording** schedules another check without deleting/re-adding
  the streamer.
- **Pause monitoring:** stop checks and any current recording for that streamer.
  **Resume monitoring** restores checks; the separate recording-pause preference
  is preserved.
- Rename the streamer or change its priority.
- **View related logs:** open Logs filtered to that streamer. You can also
  double-click a row or click **View logs** below an attention status. Use
  **Show all streamers** in Logs to remove this filter.
- **Retry check:** queue another check after addressing a warning. This uses
  the normal request queue and respects monitoring pauses and rate-limit backoff.

You can also right-click anywhere on a streamer row. The list defaults to
**Last recorded**; search, filters, and sorting stay in place when switching tabs.

Disabling monitoring globally stops new checks, but does not interrupt current
recordings. Changes in Settings take effect after **Save settings**.

An access error is not treated as proof that a streamer is offline. The app shows
an attention/access status and records the reason in Logs. These are unofficial
TikTok endpoints: access rules, response formats, regions, and CDN availability
can change. An account is not a guarantee that every stream will be recordable.
The streamer's filtered Logs view also shows the current issue, even if its
original log entry was cleared or rotated. Viewing logs, retrying, or changing
priority does not dismiss an unresolved warning. Discovery warnings clear after
a successful check; disk and folder failures remain until a recording can start
successfully.

## Settings and local data

Settings include language, appearance, the recordings folder, polling intervals, account
cookies, proxy routing, recording splits, optional FFmpeg processing, and desktop
recording-start notifications.
Notifications can be disabled and may also require OS notification permission.
An **Unsaved settings** warning remains visible until you save or restore the
previous values. Successful saves display a temporary confirmation.

The configuration directory contains:

- `config.json`: preferences, optional account cookies, and proxy credentials.
- `data.json`: streamers and recording history; no database is used.
- `tiktok-live-recorder.log`, `.log.1`, `.log.2`: rotating logs, up to approximately
  15 MB total. The UI retains up to 5,000 entries and filters before displaying
  the virtualized table, newest first. Search or filter by level, then scroll
  to see older matching entries.

**Clear view** clears the visible log history without deleting the log files.

Open this directory from Settings or Logs. Its default location is the OS user
configuration directory under `TikTok Live Recorder`:

- macOS: `~/Library/Application Support/TikTok Live Recorder`
- Windows: `%APPDATA%\TikTok Live Recorder`
- Linux: `$XDG_CONFIG_HOME/TikTok Live Recorder`, or
  `~/.config/TikTok Live Recorder` when that variable is unset.

Configuration updates are written atomically. Corrupt files are not silently
overwritten. To use another directory, pass `-config-dir /path/to/config`.

## Troubleshooting

- **Not found** means TikTok could not find the account or its live room.
  Check the spelling and whether the creator changed their username. An account
  that has never gone live can also produce this result. After three consecutive
  **Not found** results, automatic checks for that streamer run every 15 minutes
  or at the configured interval if it is longer. Any other result resets the
  count. Use **Retry check** to check sooner through the shared queue.
- **Live on TikTok, but no recording:** check the row status and **Logs**. For
  login-restricted streams, validate a fresh sessionid and save it. Your account
  must be able to watch the live; a valid session cannot bypass access rules.
- **Reconnecting:** the video connection closed and the app is checking for a
  resumed stream. This alone does not mean the broadcaster ended the live.
  Received FLV data is kept, and a resumed connection starts a new file.
- **Audio plays but video is missing, or seeking looks wrong:** try the
  processed copy instead of the raw FLV. Keep processing enabled for future
  recordings. Previously created copies are not automatically rebuilt on update.
- **Processing failed:** the raw FLV is kept. Check FFmpeg availability, disk
  space, and custom output options. A copy must pass a complete decoding check
  before it becomes available.
- **Need more error details:** right-click a log row and choose **Copy diagnostic
  details**, or open the configuration folder to inspect the rotating log files.
  Review logs before sharing them; never include account cookies or `config.json`.

## Building from source

Requires Go 1.27.2 or later. There is no JavaScript toolchain or frontend build.

```sh
go run .
go test -race ./...
go vet ./...
go tool mygo build
```

Cross-platform packages:

```sh
go tool mygo build -platform darwin/arm64,windows/amd64,linux/amd64
```

`go run . -preview` shows synthetic sample data with monitoring and recording
disabled. Build artifacts are placed under `build/` and are not source files.

App artwork lives in `internal/assets/AppIcon.icon/Assets/`. The app and README
select separate light and dark artwork so the symbol stays visible against both
backgrounds. macOS builds made with Xcode 26 or later include the Icon Composer
document for native Dock appearances and system backgrounds. Other builds use
`Light.png` as the packaged icon.

## Notice

Always obtain the streamer's consent before recording, and their permission
before sharing or publishing a recording. Respect their privacy, applicable
laws, and TikTok's terms of service.

TikTok Live Recorder is an independent project developed for educational purposes.
It is not affiliated with, sponsored by, or endorsed by TikTok or ByteDance.
Its educational purpose does not grant permission to record or redistribute
someone else's content.

## Donate

- **ETH:** `0x1739eF0cB6aF1E8188A727B73EDeA9B4aa12187f`
- **SOL:** `G13EVpg5dK4vKBDth8iC7K1xd2xY9qTVAREbh57JdvaE`

## Credits

- [The Go Programming Language](https://go.dev/) — [License](https://go.dev/LICENSE)
- [mygo](https://github.com/egoist/mygo) — [EGOIST](https://github.com/egoist) and contributors — [License](https://github.com/egoist/mygo/blob/v0.6.3/LICENSE)
- [ffmpeg](https://ffmpeg.org/) — [Licensing](https://ffmpeg.org/legal.html)

See [CREDITS.md](CREDITS.md) for the included notices.

## License

[MIT](LICENSE).
