package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSavedMetadataAndPlaylistOverride(t *testing.T) {
	dir := t.TempDir()
	metadata := filepath.Join(dir, "cached.json")
	const data = `{"data":{"audioSpace":{"metadata":{"rest_id":"123","title":"A / B","state":"Ended","creator_results":{"result":{"rest_id":"74","legacy":{"name":"Host","screen_name":"host"}}}}}}}`
	if err := os.WriteFile(metadata, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	output := filepath.Join(dir, "%(creator_id)s", "%(title)s-%(id)s-%%")
	urls := filepath.Join(dir, "urls.txt")
	if err := os.WriteFile(urls, []byte("previous\n"), 0600); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	err := run(context.Background(), []string{
		"--input-metadata", metadata, "-smu", "-o" + output, "--write-url", urls,
		"--from-dynamic-url", "https://media.example/a%2Fb/audio-space/dynamic_playlist.m3u8?type=live",
	}, &stdout, &stderr)
	if err != nil {
		t.Fatalf("run: %v\n%s", err, &stderr)
	}
	const master = "https://media.example/a%2Fb/audio-space/master_playlist.m3u8\n"
	if stdout.String() != master {
		t.Fatalf("stdout = %q", stdout.String())
	}
	contents, err := os.ReadFile(urls)
	if err != nil || string(contents) != "previous\n"+master {
		t.Fatalf("URL file = %q, %v", contents, err)
	}
	contents, err = os.ReadFile(filepath.Join(dir, "74", "A _ B-123-%.json"))
	if err != nil || !bytes.Contains(contents, []byte(`"title": "A / B"`)) {
		t.Fatalf("metadata output = %q, %v", contents, err)
	}
}

func TestMetadataOnlyDoesNotRequireReplay(t *testing.T) {
	dir := t.TempDir()
	metadata := filepath.Join(dir, "cached.json")
	if err := os.WriteFile(metadata, []byte(`{"data":{"audioSpace":{"metadata":{"rest_id":"123","state":"NotStarted","scheduled_start":"1767873600000"}}}}`), 0600); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	output := filepath.Join(dir, "cached-copy")
	if err := run(context.Background(), []string{"-M", metadata, "--skip-download", "--write-metadata", "--output", output}, &stdout, &stderr); err != nil {
		t.Fatalf("metadata only: %v", err)
	}
	if _, err := os.Stat(output + ".json"); err != nil {
		t.Fatal(err)
	}
	if err := run(context.Background(), []string{"-M", metadata, "--url"}, &stdout, &stderr); err == nil || !strings.Contains(err.Error(), "scheduled") {
		t.Fatalf("scheduled stream error = %v", err)
	}
}
