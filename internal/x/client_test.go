package x

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
)

type transport func(*http.Request) (*http.Response, error)

func (f transport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestProfileLookupFallsBackAndResolvesLiveSpace(t *testing.T) {
	client := New(map[string]string{"auth_token": "test", "ct0": "csrf"})
	var calls []string
	client.HTTP.Transport = transport(func(req *http.Request) (*http.Response, error) {
		calls = append(calls, req.URL.Path)
		if req.Header.Get("x-csrf-token") != "csrf" || !strings.Contains(req.Header.Get("Cookie"), "auth_token=test") {
			t.Fatal("missing API credentials")
		}
		var code int
		var body string
		switch {
		case strings.HasSuffix(req.URL.Path, "/UserByScreenName"):
			code = http.StatusTooManyRequests
		case strings.HasSuffix(req.URL.Path, "/ProfileSpotlightsQuery"):
			if got := req.URL.Query().Get("variables"); got != `{"screen_name":"host"}` {
				t.Fatalf("lookup variables: %s", got)
			}
			code, body = http.StatusOK, `{"data":{"user_result_by_screen_name":{"result":{"rest_id":"74"}}}}`
		case strings.HasSuffix(req.URL.Path, "/avatar_content"):
			if got := req.URL.Query().Get("user_ids"); got != "74" {
				t.Fatalf("avatar lookup ID: %s", got)
			}
			code, body = http.StatusOK, `{"users":{"74":{"spaces":{"live_content":{"audiospace":{"broadcast_id":"space123"}}}}}}`
		default:
			t.Fatalf("unexpected HTTP request %s", req.URL)
		}
		return &http.Response{StatusCode: code, Request: req, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	userID, err := client.UserID(context.Background(), "host")
	if err != nil {
		t.Fatal(err)
	}
	spaceID, err := client.LiveSpaceID(context.Background(), userID)
	if err != nil || spaceID != "space123" || len(calls) != 3 {
		t.Fatalf("live Space = %q, %v, calls = %v", spaceID, err, calls)
	}
}
