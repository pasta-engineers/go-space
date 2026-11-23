// Package httpget reads bounded API and HLS responses with transient retries.
package httpget

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"
)

type StatusError struct {
	Code int
}

func (e *StatusError) Error() string {
	return fmt.Sprintf("HTTP %d %s", e.Code, http.StatusText(e.Code))
}

func Read(client *http.Client, req *http.Request, limit int64) ([]byte, *url.URL, error) {
	for attempt := 0; ; attempt++ {
		data, resolved, retry, err := readOnce(client, req, limit)
		if !retry || attempt == 2 {
			return data, resolved, err
		}
		timer := time.NewTimer(200 * time.Millisecond << attempt)
		select {
		case <-req.Context().Done():
			timer.Stop()
			return nil, nil, req.Context().Err()
		case <-timer.C:
		}
	}
}

func readOnce(client *http.Client, req *http.Request, limit int64) ([]byte, *url.URL, bool, error) {
	resp, err := client.Do(req)
	if err != nil {
		return nil, nil, req.Context().Err() == nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		switch resp.StatusCode {
		case 500, 502, 503, 504:
			// Drain small error bodies so a retry can reuse the connection.
			_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
			return nil, nil, true, &StatusError{resp.StatusCode}
		default:
			return nil, nil, false, &StatusError{resp.StatusCode}
		}
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, nil, req.Context().Err() == nil, err
	}
	if int64(len(data)) > limit {
		return nil, nil, false, fmt.Errorf("response exceeds %d bytes", limit)
	}
	return data, resp.Request.URL, false, nil
}

func Get(ctx context.Context, client *http.Client, address string, limit int64) ([]byte, *url.URL, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, nil, err
	}
	return Read(client, req, limit)
}
