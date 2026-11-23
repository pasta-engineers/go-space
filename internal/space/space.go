// Package space interprets Space metadata and legacy CLI input and output names.
package space

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
)

const DefaultOutput = "(%(creator_name)s)%(title)s-%(id)s"

var handle = regexp.MustCompile(`^[A-Za-z0-9_]+$`)
var spaceID = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

type Metadata struct {
	ID, Title, State, MediaKey, StartDate               string
	CreatorID, CreatorName, CreatorScreenName, CoverURL string
	ReplayAvailable                                     bool
	Scheduled                                           time.Time
}

func Parse(raw []byte) (Metadata, error) {
	var response struct {
		Data struct {
			AudioSpace struct {
				Metadata struct {
					ID        string          `json:"rest_id"`
					Title     string          `json:"title"`
					State     string          `json:"state"`
					MediaKey  string          `json:"media_key"`
					Replay    bool            `json:"is_space_available_for_replay"`
					Started   json.RawMessage `json:"started_at"`
					Scheduled json.RawMessage `json:"scheduled_start"`
					Creator   struct {
						Result struct {
							ID     string `json:"rest_id"`
							Legacy struct {
								ID         string `json:"id_str"`
								Name       string `json:"name"`
								ScreenName string `json:"screen_name"`
								Image      string `json:"profile_image_url_https"`
							} `json:"legacy"`
							Core struct {
								Name       string `json:"name"`
								ScreenName string `json:"screen_name"`
							} `json:"core"`
							Avatar struct {
								Image string `json:"image_url"`
							} `json:"avatar"`
						} `json:"result"`
					} `json:"creator_results"`
				} `json:"metadata"`
			} `json:"audioSpace"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &response); err != nil {
		return Metadata{}, fmt.Errorf("decode Space metadata: %w", err)
	}
	m := response.Data.AudioSpace.Metadata
	user := m.Creator.Result
	result := Metadata{
		ID: m.ID, Title: m.Title, State: m.State, MediaKey: m.MediaKey, ReplayAvailable: m.Replay,
		CreatorID: first(user.ID, user.Legacy.ID), CreatorName: first(user.Legacy.Name, user.Core.Name),
		CreatorScreenName: first(user.Legacy.ScreenName, user.Core.ScreenName),
		CoverURL:          strings.Replace(first(user.Legacy.Image, user.Avatar.Image), "_normal.", ".", 1),
	}
	if started := timestamp(m.Started); !started.IsZero() {
		result.StartDate = started.Format("2006-01-02")
	} else {
		result.Scheduled = timestamp(m.Scheduled)
	}
	return result, nil
}

func timestamp(raw json.RawMessage) time.Time {
	ms, err := strconv.ParseInt(strings.Trim(string(raw), `"`), 10, 64)
	if err != nil || ms <= 0 {
		return time.Time{}
	}
	return time.UnixMilli(ms).Local()
}

func first(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

func SpaceID(address string) (string, error) {
	u, err := url.Parse(address)
	if err == nil {
		parts := strings.Split(strings.Trim(u.Path, "/"), "/")
		for i, part := range parts[:len(parts)-1] {
			if part == "spaces" && spaceID.MatchString(parts[i+1]) {
				return parts[i+1], nil
			}
		}
	}
	return "", errors.New("invalid Space URL, expected https://x.com/i/spaces/<id>")
}

func ProfileName(address string) (string, error) {
	if !strings.Contains(address, "://") {
		address = "https://" + address
	}
	u, err := url.Parse(address)
	if err == nil && (u.Scheme == "https" || u.Scheme == "http") {
		switch strings.ToLower(u.Hostname()) {
		case "x.com", "www.x.com", "twitter.com", "www.twitter.com":
			name := strings.Trim(u.Path, "/")
			if u.User == nil && handle.MatchString(name) {
				return name, nil
			}
		}
	}
	return "", errors.New("invalid profile URL, expected https://x.com/<username>")
}

func (m Metadata) Filename(pattern string) (string, error) {
	address := ""
	if m.ID != "" {
		address = "https://x.com/i/spaces/" + m.ID
	}
	replay := ""
	if m.ID != "" || m.MediaKey != "" {
		replay = "False"
		if m.ReplayAvailable {
			replay = "True"
		}
	}
	fields := map[string]string{
		"id": m.ID, "url": address, "title": m.Title, "start_date": m.StartDate,
		"creator_name": m.CreatorName, "creator_id": m.CreatorID, "creator_screen_name": m.CreatorScreenName,
		"creator_profile_image_url": m.CoverURL, "state": m.State,
		"available_for_replay": replay, "media_key": m.MediaKey,
	}
	dir, basename := filepath.Split(pattern)
	dir, err := expand(dir, fields, true)
	if err != nil {
		return "", err
	}
	basename, err = expand(basename, fields, false)
	if err != nil {
		return "", err
	}
	if basename == "" {
		return "", errors.New("output template produced an empty filename")
	}
	return filepath.Join(dir, cleanComponent(basename)), nil
}

func expand(pattern string, fields map[string]string, directory bool) (string, error) {
	var result strings.Builder
	for {
		before, rest, found := strings.Cut(pattern, "%")
		result.WriteString(before)
		if !found {
			return result.String(), nil
		}
		if strings.HasPrefix(rest, "%") {
			result.WriteByte('%')
			pattern = rest[1:]
			continue
		}
		if strings.HasPrefix(rest, "(") {
			key, suffix, valid := strings.Cut(rest[1:], ")s")
			if valid {
				value, ok := fields[key]
				if !ok {
					return "", fmt.Errorf("unknown output template field %q", key)
				}
				if directory && value != "" {
					value = cleanComponent(value)
				}
				result.WriteString(value)
				pattern = suffix
				continue
			}
		}
		return "", errors.New("invalid output template, use %(field)s or %% for a literal percent sign")
	}
}

func cleanComponent(value string) string {
	value = strings.Map(func(r rune) rune {
		switch {
		case r == 0:
			return -1
		case strings.ContainsRune(`\/:*?"<>|`, r), unicode.IsControl(r):
			return '_'
		default:
			return r
		}
	}, value)
	value = strings.TrimRight(strings.TrimSpace(value), ". ")
	if value == "" || strings.HasPrefix(value, ".") {
		return "_" + value
	}
	stem, _, _ := strings.Cut(strings.ToUpper(value), ".")
	switch strings.TrimSpace(stem) {
	case "CON", "PRN", "AUX", "NUL", "COM1", "COM2", "COM3", "COM4", "COM5", "COM6", "COM7", "COM8", "COM9", "LPT1", "LPT2", "LPT3", "LPT4", "LPT5", "LPT6", "LPT7", "LPT8", "LPT9":
		return "_" + value
	}
	return value
}
