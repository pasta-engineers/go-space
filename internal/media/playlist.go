// Package media resolves HLS playlists and records them with FFmpeg.
package media

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"strings"

	"gospace/internal/httpget"
)

const playlistLimit = 8 << 20

var attribute = regexp.MustCompile(`([A-Z0-9-]+)=("[^"]*"|[^,]*)`)
var uriAttribute = regexp.MustCompile(`(^|,)[ ]*URI=("[^"]*"|[^,]*)`)

func WebURL(address string) (*url.URL, error) {
	u, err := url.Parse(address)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" {
		return nil, errors.New("expected an HTTP or HTTPS URL")
	}
	return u, nil
}

func MasterURL(dynamic string) (string, error) {
	u, err := WebURL(dynamic)
	if err != nil {
		return "", fmt.Errorf("dynamic playlist: %w", err)
	}
	prefix, _, ok := strings.Cut(u.EscapedPath(), "/audio-space/")
	if !ok {
		return "", errors.New("dynamic playlist URL must contain /audio-space/")
	}
	u.RawPath = prefix + "/audio-space/master_playlist.m3u8"
	u.Path, _ = url.PathUnescape(u.RawPath)
	u.RawQuery, u.Fragment, u.ForceQuery = "", "", false
	return u.String(), nil
}

type Playlist struct {
	lines []string
}

func LoadPlaylist(ctx context.Context, client *http.Client, address string) (Playlist, error) {
	for depth := 0; depth < 4; depth++ {
		body, base, err := httpget.Get(ctx, client, address, playlistLimit)
		if err != nil {
			return Playlist{}, fmt.Errorf("fetch playlist: %w", err)
		}
		lines := strings.Split(strings.TrimSpace(strings.TrimPrefix(string(body), "\uFEFF")), "\n")
		for i, line := range lines {
			lines[i] = strings.TrimSpace(line)
		}
		if lines[0] != "#EXTM3U" {
			return Playlist{}, errors.New("response is not an HLS playlist")
		}
		if variant := selectVariant(lines); variant != "" {
			address, err = resolve(base, variant)
			if err != nil {
				return Playlist{}, err
			}
			continue
		}
		var hasSegments bool
		for i, line := range lines {
			switch {
			case line == "":
			case !strings.HasPrefix(line, "#"):
				lines[i], err = resolve(base, line)
				hasSegments = true
			case strings.HasPrefix(line, "#EXT-X-"):
				if tag, attrs, ok := strings.Cut(line, ":"); ok {
					lines[i] = tag + ":" + uriAttribute.ReplaceAllStringFunc(attrs, func(match string) string {
						sub := uriAttribute.FindStringSubmatch(match)
						target, resolveErr := resolve(base, strings.Trim(strings.TrimSpace(sub[2]), `"`))
						if resolveErr != nil {
							err = resolveErr
							return match
						}
						return sub[1] + `URI="` + target + `"`
					})
				}
			}
			if err != nil {
				return Playlist{}, err
			}
		}
		if !hasSegments {
			return Playlist{}, errors.New("HLS playlist contains no media segments")
		}
		return Playlist{lines: lines}, nil
	}
	return Playlist{}, errors.New("too many nested HLS playlists")
}

func selectVariant(lines []string) string {
	var variant, audioGroup string
	for i, line := range lines {
		attrs, found := strings.CutPrefix(line, "#EXT-X-STREAM-INF:")
		if !found {
			continue
		}
		for _, next := range lines[i+1:] {
			if next != "" && !strings.HasPrefix(next, "#") {
				variant = next
				break
			}
		}
		audioGroup = attributes(attrs)["AUDIO"]
		break
	}
	if audioGroup != "" {
		var fallback string
		for _, line := range lines {
			attrs, found := strings.CutPrefix(line, "#EXT-X-MEDIA:")
			if !found {
				continue
			}
			fields := attributes(attrs)
			if fields["TYPE"] != "AUDIO" || fields["GROUP-ID"] != audioGroup || fields["URI"] == "" {
				continue
			}
			if fields["DEFAULT"] == "YES" {
				return fields["URI"]
			}
			if fallback == "" {
				fallback = fields["URI"]
			}
		}
		if fallback != "" {
			return fallback
		}
	}
	return variant
}

func attributes(raw string) map[string]string {
	fields := make(map[string]string)
	for _, match := range attribute.FindAllStringSubmatch(raw, -1) {
		fields[match[1]] = strings.Trim(match[2], `"`)
	}
	return fields
}

func resolve(base *url.URL, ref string) (string, error) {
	u, err := url.Parse(ref)
	if err != nil || ref == "" {
		return "", errors.New("invalid URL in HLS playlist")
	}
	u = base.ResolveReference(u)
	if (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || strings.ContainsRune(u.String(), '"') {
		return "", errors.New("HLS playlist references a resource outside HTTP or HTTPS")
	}
	return u.String(), nil
}

func (p Playlist) String() string {
	return strings.Join(p.lines, "\n") + "\n"
}

// History freezes the replay playlist and excludes the tail present in the live window.
func (p Playlist) History(live Playlist) Playlist {
	window := make(map[string]struct{})
	for _, line := range live.lines {
		if line != "" && !strings.HasPrefix(line, "#") {
			window[segmentName(line)] = struct{}{}
		}
	}
	last := -1
	for i, line := range p.lines {
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if _, overlap := window[segmentName(line)]; overlap {
			break
		}
		last = i
	}
	if last < 0 {
		return Playlist{}
	}
	lines := append([]string(nil), p.lines[:last+1]...)
	return Playlist{lines: append(lines, "#EXT-X-ENDLIST")}
}

func segmentName(address string) string {
	u, _ := url.Parse(address) // Playlist references have already been resolved.
	return path.Base(u.Path)
}
