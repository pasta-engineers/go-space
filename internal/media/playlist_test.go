package media

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
)

type transport func(*http.Request) (*http.Response, error)

func (f transport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestPortablePlaylistAndLiveHistory(t *testing.T) {
	payloads := map[string]string{
		"/master.m3u8":      "#EXTM3U\n#EXT-X-MEDIA:TYPE=AUDIO,GROUP-ID=\"host\",NAME=\"Default, Audio\",DEFAULT=YES,URI=\"parts/media.m3u8\"\n#EXT-X-STREAM-INF:BANDWIDTH=64000,AUDIO=\"host\"\nvideo.m3u8\n",
		"/parts/media.m3u8": "#EXTM3U\n#EXT-X-MAP:URI=\"/init.mp4\"\n#EXT-X-KEY:METHOD=AES-128,URI=\"../key?k=t\"\n#EXTINF:1,\n1.aac\n#EXTINF:1,\n2.aac\n#EXTINF:1,\n3.aac\n",
		"/live.m3u8":        "#EXTM3U\n#EXTINF:1,\nlive/2.aac?live=1\n#EXTINF:1,\nlive/3.aac\n",
	}
	client := &http.Client{Transport: transport(func(req *http.Request) (*http.Response, error) {
		body, found := payloads[req.URL.Path]
		if !found {
			t.Fatalf("unexpected HTTP request %s", req.URL)
		}
		return &http.Response{StatusCode: http.StatusOK, Request: req, Body: io.NopCloser(strings.NewReader(body))}, nil
	})}
	ctx := context.Background()
	archive, err := LoadPlaylist(ctx, client, "https://media.example/master.m3u8")
	if err != nil {
		t.Fatal(err)
	}
	live, err := LoadPlaylist(ctx, client, "https://media.example/live.m3u8")
	if err != nil {
		t.Fatal(err)
	}
	const expected = `#EXTM3U
#EXT-X-MAP:URI="https://media.example/init.mp4"
#EXT-X-KEY:METHOD=AES-128,URI="https://media.example/key?k=t"
#EXTINF:1,
https://media.example/parts/1.aac
#EXT-X-ENDLIST
`
	if got := archive.History(live).String(); got != expected {
		t.Fatalf("playlist:\n%s\nwant:\n%s", got, expected)
	}
}
