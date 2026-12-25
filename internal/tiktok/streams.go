package tiktok

import (
	"encoding/json"
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"
)

const (
	roomStatusLive     = 2
	roomStatusInactive = 3
	roomStatusEnded    = 4
	roomFinishedCode   = 30003
)

type pullData struct {
	Pull struct {
		Data string `json:"stream_data"`
	} `json:"pull_data"`
}
type user struct {
	RoomID   string `json:"roomId"`
	Username string `json:"uniqueId"`
	Nickname string `json:"nickname"`
	Avatar   string `json:"avatarLarger"`
}
type webResponse struct {
	Status  *int   `json:"statusCode"`
	Message string `json:"message"`
	Data    struct {
		User user `json:"user"`
		Room struct {
			Status *int     `json:"status"`
			Data   pullData `json:"streamData"`
			HEVC   pullData `json:"hevcStreamData"`
		} `json:"liveRoom"`
	} `json:"data"`
}

func (r webResponse) stream() (Stream, error) {
	if r.Message == "user_not_found" {
		return Stream{}, ErrNotFound
	}
	if r.Status == nil {
		return Stream{}, ErrBlocked
	}
	if *r.Status != 0 {
		return Stream{}, statusError(*r.Status)
	}
	s := Stream{RoomID: r.Data.User.RoomID, Name: r.Data.User.Nickname, Avatar: r.Data.User.Avatar}
	status := r.Data.Room.Status
	if status == nil {
		return s, ErrBlocked
	}
	if *status == roomStatusInactive || *status == roomStatusEnded {
		return s, nil
	}
	if *status != roomStatusLive {
		return s, fmt.Errorf("%w (room status %d)", ErrBlocked, *status)
	}
	s.Live = true
	s.Sources = append(parseSDK(r.Data.Room.Data.Pull.Data), parseSDK(r.Data.Room.HEVC.Pull.Data)...)
	s.Sources = ordered(s.Sources)
	if len(s.Sources) == 0 {
		return s, ErrUnavailable
	}
	return s, nil
}

type roomResponse struct {
	Status *int            `json:"status_code"`
	Data   json.RawMessage `json:"data"`
}

func (r roomResponse) stream() (Stream, error) {
	if r.Status == nil {
		return Stream{}, ErrBlocked
	}
	if *r.Status == roomFinishedCode {
		return Stream{}, nil
	}
	if *r.Status != 0 {
		return Stream{}, statusError(*r.Status)
	}
	var data struct {
		Status *int   `json:"status"`
		ID     string `json:"id_str"`
		Owner  struct {
			Name   string `json:"nickname"`
			Avatar struct {
				URLs []string `json:"url_list"`
			} `json:"avatar_thumb"`
		} `json:"owner"`
		Prompts json.RawMessage `json:"prompts"`
		URL     struct {
			SDK  pullData          `json:"live_core_sdk_data"`
			FLV  map[string]string `json:"flv_pull_url"`
			Pull string            `json:"rtmp_pull_url"`
		} `json:"stream_url"`
	}
	if json.Unmarshal(r.Data, &data) != nil {
		return Stream{}, ErrBlocked
	}
	s := Stream{RoomID: data.ID, Name: data.Owner.Name}
	if len(data.Owner.Avatar.URLs) > 0 {
		s.Avatar = data.Owner.Avatar.URLs[0]
	}
	if data.Status == nil {
		if len(data.Prompts) > 0 {
			return s, ErrAccess
		}
		// Webcast returns an empty object when it cannot find a room.
		// Missing, null, and unrecognized payloads remain inconclusive.
		var fields map[string]json.RawMessage
		if json.Unmarshal(r.Data, &fields) == nil && fields != nil && len(fields) == 0 {
			return s, ErrNotFound
		}
		return s, ErrBlocked
	}
	if *data.Status == roomStatusInactive || *data.Status == roomStatusEnded {
		return s, nil
	}
	if *data.Status != roomStatusLive {
		return s, fmt.Errorf("%w (room status %d)", ErrBlocked, *data.Status)
	}
	s.Live = true
	s.Sources = parseSDK(data.URL.SDK.Pull.Data)
	for quality, address := range data.URL.FLV {
		if validMediaURL(address) {
			s.Sources = append(s.Sources, Source{URL: address, Quality: strings.ToLower(quality)})
		}
	}
	if validMediaURL(data.URL.Pull) {
		s.Sources = append(s.Sources, Source{URL: data.URL.Pull, Quality: "origin"})
	}
	s.Sources = ordered(s.Sources)
	if len(s.Sources) == 0 {
		if len(data.Prompts) > 0 {
			return s, ErrAccess
		}
		return s, ErrUnavailable
	}
	return s, nil
}

func statusError(code int) error {
	switch code {
	case 19881007, 10202:
		return ErrNotFound
	case 4003110, 20003, 8:
		return ErrAccess
	default:
		return fmt.Errorf("%w (API code %d)", ErrBlocked, code)
	}
}

func validMediaURL(address string) bool {
	u, err := url.Parse(address)
	return err == nil && u.Scheme == "https" && u.Hostname() != "" && u.User == nil && strings.HasSuffix(strings.ToLower(u.Path), ".flv")
}

func parseSDK(raw string) []Source {
	var data struct {
		Data map[string]struct {
			Main struct {
				FLV    string `json:"flv"`
				Params string `json:"sdk_params"`
			} `json:"main"`
		} `json:"data"`
	}
	if json.Unmarshal([]byte(raw), &data) != nil {
		return nil
	}
	var sources []Source
	for quality, entry := range data.Data {
		if quality == "ao" || !validMediaURL(entry.Main.FLV) {
			continue
		}
		s := Source{URL: entry.Main.FLV, Quality: quality}
		var params struct {
			Codec      string `json:"VCodec"`
			LowerCodec string `json:"v_codec"`
			Resolution string `json:"resolution"`
			Bitrate    int    `json:"vbitrate"`
		}
		if json.Unmarshal([]byte(entry.Main.Params), &params) == nil {
			s.Codec, s.Bitrate = params.Codec, params.Bitrate
			if s.Codec == "" {
				s.Codec = params.LowerCodec
			}
			parts := strings.Split(strings.ToLower(params.Resolution), "x")
			if len(parts) == 2 {
				s.Width, _ = strconv.Atoi(parts[0])
				s.Height, _ = strconv.Atoi(parts[1])
			}
		}
		sources = append(sources, s)
	}
	return sources
}

func ordered(sources []Source) []Source {
	// Preserve the highest-quality offered source, including HEVC. Player
	// compatibility must not downgrade the captured video or rewrite its bytes.
	rank := func(s Source) int {
		switch strings.ToLower(s.Quality) {
		case "origin", "origion":
			return 100
		case "uhd_60":
			return 90
		case "uhd", "full_hd1":
			return 80
		case "hd_60":
			return 70
		case "hd", "hd1":
			return 60
		case "sd", "sd2":
			return 40
		case "ld", "sd1":
			return 20
		default:
			return 0
		}
	}
	slices.SortStableFunc(sources, func(a, b Source) int {
		if n := rank(b) - rank(a); n != 0 {
			return n
		}
		if n := b.Width*b.Height - a.Width*a.Height; n != 0 {
			return n
		}
		if n := b.Bitrate - a.Bitrate; n != 0 {
			return n
		}
		return strings.Compare(a.URL, b.URL)
	})
	seen := make(map[string]bool)
	return slices.DeleteFunc(sources, func(s Source) bool {
		if seen[s.URL] {
			return true
		}
		seen[s.URL] = true
		return false
	})
}
