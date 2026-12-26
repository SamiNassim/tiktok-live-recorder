// Package state persists small application snapshots as atomic JSON files.
package state

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"tiktok-live-recorder/internal/network"
)

type Config struct {
	Window                   Window         `json:"window"`
	Language                 string         `json:"language,omitempty"`
	Theme                    string         `json:"theme"`
	RecordingPath            string         `json:"recording_path"`
	FFmpegPath               string         `json:"ffmpeg_path,omitempty"`
	Cookie                   string         `json:"tiktok_cookies,omitempty"`
	Proxy                    network.Config `json:"proxy,omitempty"`
	PollingEnabled           bool           `json:"polling_enabled"`
	PollSeconds              int            `json:"poll_seconds"`
	ColdSeconds              int            `json:"cold_seconds"`
	RequestDelaySeconds      int            `json:"request_delay_seconds"`
	AutoPromote              bool           `json:"auto_promote"`
	Notifications            bool           `json:"notifications"`
	FolderPerStreamer        bool           `json:"folder_per_streamer"`
	FolderPerSplitRecording  bool           `json:"folder_per_split_recording"`
	SplitMinutes             int            `json:"split_minutes,omitempty"`
	SplitBytes               int64          `json:"split_bytes,omitempty"`
	SplitSizeUnit            string         `json:"split_size_unit,omitempty"`
	PostProcess              bool           `json:"post_process"`
	DeleteRawAfterProcessing bool           `json:"delete_raw_after_processing"`
	FFmpegArgs               string         `json:"ffmpeg_args"`
}

const MaxSplitMinutes = (1<<31 - 1) / 60_000
const (
	BytesPerMB    int64 = 1_000_000
	BytesPerGB    int64 = 1_000_000_000
	MinSplitBytes       = BytesPerMB
	MaxSplitBytes       = 1000 * BytesPerGB
)

func (c Config) SplitEnabled() bool { return c.SplitMinutes > 0 || c.SplitBytes > 0 }

type Window struct {
	X          int  `json:"x"`
	Y          int  `json:"y"`
	Width      int  `json:"width"`
	Height     int  `json:"height"`
	Maximized  bool `json:"maximized,omitempty"`
	FullScreen bool `json:"fullScreen,omitempty"`
}

type Streamer struct {
	ID              string    `json:"id"`
	Name            string    `json:"name,omitempty"`
	CustomName      string    `json:"custom_name,omitempty"`
	Avatar          string    `json:"avatar,omitempty"`
	Paused          bool      `json:"paused"`
	RecordingPaused bool      `json:"recording_paused,omitempty"`
	LowPriority     bool      `json:"low_priority"`
	AddedAt         time.Time `json:"added_at"`
	LastRecordedAt  time.Time `json:"last_recorded_at,omitempty"`
}

func (s Streamer) DisplayName() string {
	if s.CustomName != "" {
		return s.CustomName
	}
	if s.Name != "" {
		return s.Name
	}
	return s.ID
}

type Recording struct {
	ID            string    `json:"id"`
	StreamerID    string    `json:"streamer_id"`
	Name          string    `json:"name"`
	Path          string    `json:"path"`
	StartedAt     time.Time `json:"started_at"`
	EndedAt       time.Time `json:"ended_at,omitempty"`
	Bytes         int64     `json:"bytes"`
	Error         string    `json:"error,omitempty"`
	ProcessedPath string    `json:"processed_path,omitempty"`
	RawDeleted    bool      `json:"raw_deleted,omitempty"`
}

type Data struct {
	Version    int         `json:"version"`
	Streamers  []Streamer  `json:"streamers"`
	Recordings []Recording `json:"recordings"`
}

func Defaults() Config {
	home, _ := os.UserHomeDir()
	return Config{Theme: "system", RecordingPath: filepath.Join(home, "Movies", "TikTok Live Recorder"), PollingEnabled: true,
		PollSeconds: 75, ColdSeconds: 300, RequestDelaySeconds: 2, AutoPromote: true, Notifications: true, FolderPerStreamer: true,
		PostProcess: true, FolderPerSplitRecording: true, SplitSizeUnit: "GB"}
}

func (c Config) Validate() error {
	if err := c.Proxy.Validate(); err != nil {
		return err
	}
	if c.SplitMinutes < 0 || c.SplitMinutes > MaxSplitMinutes {
		return fmt.Errorf("recording split interval must be between 0 and %d minutes", MaxSplitMinutes)
	}
	if c.SplitBytes != 0 && (c.SplitBytes < MinSplitBytes || c.SplitBytes > MaxSplitBytes) {
		return errors.New("recording split size must be between 1 MB and 1000 GB")
	}
	if c.SplitMinutes > 0 && c.SplitBytes > 0 {
		return errors.New("choose either duration or file size for recording splitting")
	}
	if c.SplitSizeUnit != "" && c.SplitSizeUnit != "MB" && c.SplitSizeUnit != "GB" {
		return errors.New("choose MB or GB for the recording split size")
	}

	if c.Language != "" && c.Language != "en" && c.Language != "zh" && c.Language != "zh-Hant" {
		return errors.New("choose English, Simplified Chinese, or Traditional Chinese for the interface language")
	}
	if c.Theme != "system" && c.Theme != "dark" && c.Theme != "light" {
		return errors.New("choose System, Dark, or Light appearance")
	}
	if strings.TrimSpace(c.RecordingPath) == "" {
		return errors.New("choose a recording folder")
	}
	if c.PollSeconds < 10 || c.PollSeconds > 1800 {
		return errors.New("normal interval must be between 10 and 1800 seconds")
	}
	if c.ColdSeconds < c.PollSeconds || c.ColdSeconds > 7200 {
		return errors.New("low-priority interval must be at least the normal interval and at most 7200 seconds")
	}
	if c.RequestDelaySeconds < 1 || c.RequestDelaySeconds > 30 {
		return errors.New("request delay must be between 1 and 30 seconds")
	}
	return nil
}

func DefaultDirectory() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "TikTok Live Recorder"), nil
}

type Store struct {
	mu           sync.RWMutex
	dir          string
	config       Config
	data         Data
	dataRevision uint64
}

func Open(dir string) (*Store, error) {
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	s := &Store{dir: dir, config: Defaults(), data: Data{Version: 1, Streamers: []Streamer{}, Recordings: []Recording{}}, dataRevision: 1}
	for _, file := range []struct {
		name  string
		value any
	}{{"config.json", &s.config}, {"data.json", &s.data}} {
		b, err := os.ReadFile(filepath.Join(dir, file.name))
		if errors.Is(err, os.ErrNotExist) {
			if err = writeJSON(filepath.Join(dir, file.name), file.value); err != nil {
				return nil, err
			}
			continue
		}
		if err != nil {
			return nil, err
		}
		if err = json.Unmarshal(b, file.value); err != nil {
			return nil, fmt.Errorf("read %s: %w (original file preserved)", file.name, err)
		}
	}
	if err := s.config.Validate(); err != nil {
		return nil, fmt.Errorf("config.json: %w", err)
	}
	if s.data.Version != 1 {
		return nil, fmt.Errorf("unsupported data.json version %d", s.data.Version)
	}
	if !s.config.PostProcess {
		s.config.DeleteRawAfterProcessing = false
	}
	if s.config.FFmpegArgs == "-map 0:v? -map 0:a? -c copy" {
		s.config.FFmpegArgs = "" // The previous default becomes automatic MP4 processing.
	}
	return s, nil
}

func (s *Store) Directory() string { return s.dir }

func (s *Store) Config() Config {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.config
}

func (s *Store) Data() Data {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return clone(s.data)
}

// DataRevision changes only when the in-memory data snapshot changes.
func (s *Store) DataRevision() uint64 {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.dataRevision
}

// DataSince copies the data only when it differs from the caller's revision.
// A zero revision requests the initial snapshot, including an empty one.
func (s *Store) DataSince(revision uint64) (Data, uint64) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if revision == s.dataRevision {
		return Data{}, revision
	}
	return clone(s.data), s.dataRevision
}
func clone(d Data) Data {
	d.Streamers = append([]Streamer(nil), d.Streamers...)
	d.Recordings = append([]Recording(nil), d.Recordings...)
	return d
}
func (s *Store) SaveConfig(c Config) error {
	if !c.PostProcess {
		c.DeleteRawAfterProcessing = false
	}
	if err := c.Validate(); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	c.Window = s.config.Window
	if err := writeJSON(filepath.Join(s.dir, "config.json"), c); err != nil {
		return err
	}
	s.config = c
	return nil
}

func (s *Store) SaveWindow(w Window) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	c := s.config
	c.Window = w
	if err := writeJSON(filepath.Join(s.dir, "config.json"), c); err != nil {
		return err
	}
	s.config = c
	return nil
}
func (s *Store) Update(fn func(*Data) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	next := clone(s.data)
	if err := fn(&next); err != nil {
		return err
	}
	if len(next.Recordings) > 2000 {
		next.Recordings = next.Recordings[len(next.Recordings)-2000:]
	}
	if err := writeJSON(filepath.Join(s.dir, "data.json"), next); err != nil {
		return err
	}
	s.data = next
	s.dataRevision++
	return nil
}

func writeJSON(name string, v any) error {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(name), ".snapshot-*.tmp")
	if err != nil {
		return err
	}
	temp := f.Name()
	defer os.Remove(temp)
	if err = f.Chmod(0600); err == nil {
		_, err = f.Write(append(b, '\n'))
	}
	if err == nil {
		err = f.Sync()
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	if err = os.Rename(temp, name); err != nil {
		return err
	}
	// Best-effort directory sync: unsupported on some Windows filesystems.
	if dir, e := os.Open(filepath.Dir(name)); e == nil {
		_ = dir.Sync()
		_ = dir.Close()
	}
	return nil
}
