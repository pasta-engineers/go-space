package media

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"time"

	"gospace/internal/httpget"
)

const networkProtocols = "http,https,tcp,tls,httpproxy,crypto"

type Recording struct {
	Output, Master, Dynamic, CoverURL string
	Title, Artist, EpisodeID          string
	KeepFiles, Verbose                bool
	Playlist                          Playlist
}

func (r Recording) Save(ctx context.Context, client *http.Client, logger *log.Logger, stderr io.Writer) error {
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		return errors.New("ffmpeg is required to download audio and was not found on PATH")
	}
	output, err := filepath.Abs(r.Output + ".m4a")
	if err != nil {
		return err
	}
	dir := filepath.Dir(output)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}
	work, err := os.MkdirTemp(dir, ".gospace-")
	if err != nil {
		return err
	}
	if r.KeepFiles {
		logger.Printf("Keeping intermediate files in %s", work)
	} else {
		defer os.RemoveAll(work)
	}

	history := r.Playlist
	if len(history.lines) == 0 && (r.Dynamic != "" || r.KeepFiles) {
		history, err = LoadPlaylist(ctx, client, r.Master)
		if err != nil {
			return err
		}
	}
	historyInput := hlsInput(r.Master, false)
	var liveFile string
	if r.Dynamic != "" {
		live, err := LoadPlaylist(ctx, client, r.Dynamic)
		if err != nil {
			return fmt.Errorf("load live window: %w", err)
		}
		history = history.History(live)
	} else {
		history = history.History(Playlist{})
	}
	if len(history.lines) != 0 {
		name := filepath.Join(work, "history.m3u8")
		if err := os.WriteFile(name, []byte(history.String()), 0600); err != nil {
			return err
		}
		historyInput = hlsInput(name, true)
	}
	if r.Dynamic != "" {
		liveFile = filepath.Join(work, "live.m4a")
		logger.Print("Recording live audio")
		if err := r.transcode(ctx, ffmpeg, stderr, hlsInput(r.Dynamic, false), "", liveFile, true); err != nil {
			info, statErr := os.Stat(liveFile)
			if !errors.Is(err, context.Canceled) || statErr != nil || info.Size() == 0 {
				return fmt.Errorf("record live audio: %w", err)
			}
			logger.Print("Saving audio recorded before interruption")
			finishCtx, finish := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Minute)
			defer finish()
			ctx = finishCtx
		}
	}

	cover, err := r.saveCover(ctx, client, work)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		logger.Printf("Skipping cover art: %v", err)
	}
	result := filepath.Join(work, "result.m4a")
	switch {
	case liveFile == "":
		logger.Print("Downloading audio")
		if err := r.transcode(ctx, ffmpeg, stderr, historyInput, cover, result, false); err != nil {
			return fmt.Errorf("download audio: %w", err)
		}
	case len(history.lines) == 0:
		if err := r.transcode(ctx, ffmpeg, stderr, []string{"-i", liveFile}, cover, result, false); err != nil {
			return fmt.Errorf("finalize recording: %w", err)
		}
	default:
		logger.Print("Downloading earlier audio")
		if err := r.transcode(ctx, ffmpeg, stderr, historyInput, "", filepath.Join(work, "history.m4a"), false); err != nil {
			return fmt.Errorf("download earlier audio: %w", err)
		}
		list := filepath.Join(work, "concat.txt")
		if err := os.WriteFile(list, []byte("file history.m4a\nfile live.m4a\n"), 0600); err != nil {
			return err
		}
		logger.Print("Joining earlier and live audio")
		if err := r.transcode(ctx, ffmpeg, stderr, []string{"-xerror", "-f", "concat", "-i", list}, cover, result, false); err != nil {
			return fmt.Errorf("join recordings: %w", err)
		}
	}
	if err := os.Rename(result, output); err != nil {
		return fmt.Errorf("publish recording: %w", err)
	}
	logger.Printf("Saved %s", output)
	return nil
}

func hlsInput(address string, local bool) []string {
	protocols := networkProtocols
	if local {
		protocols = "file," + protocols
	}
	return []string{"-protocol_whitelist", protocols, "-rw_timeout", "20000000", "-live_start_index", "0", "-f", "hls", "-i", address}
}

func (r Recording) transcode(ctx context.Context, ffmpeg string, stderr io.Writer, input []string, cover, output string, live bool) error {
	level := "warning"
	if r.Verbose {
		level = "info"
	}
	args := []string{"-hide_banner", "-y", "-stats", "-loglevel", level, "-abort_on", "empty_output"}
	if live {
		// Probe enough to identify the audio without waiting for future HLS segments.
		args = append(args, "-analyzeduration", "1000000", "-probesize", "65536")
	} else {
		args = append(args, "-nostdin")
	}
	args = append(args, input...)
	if cover != "" {
		args = append(args, "-i", cover)
	}
	args = append(args, "-map", "0:a:0", "-c:a", "copy")
	if cover != "" {
		args = append(args, "-map", "1:v:0", "-c:v", "copy", "-disposition:v:0", "attached_pic")
	}
	args = append(args, "-metadata", "title="+r.Title, "-metadata", "artist="+r.Artist, "-metadata", "episode_id="+r.EpisodeID)
	if live {
		// A fragmented intermediate remains readable if a stalled HLS input has to be killed.
		args = append(args, "-bsf:a", "aac_adtstoasc", "-movflags", "+delay_moov+default_base_moof",
			"-frag_duration", "1000000", "-flush_packets", "1")
	}
	args = append(args, output)
	cmd := exec.CommandContext(ctx, ffmpeg, args...)
	if live {
		stdin, err := cmd.StdinPipe()
		if err != nil {
			return err
		}
		defer stdin.Close()
		cmd.Cancel = func() error {
			if err := cmd.Process.Signal(os.Interrupt); err == nil {
				// FFmpeg needs a second signal to break a blocked input after initialization.
				return cmd.Process.Signal(syscall.SIGTERM)
			} else if errors.Is(err, os.ErrProcessDone) {
				return err
			}
			_, err := io.WriteString(stdin, "q\n")
			return err
		}
		cmd.WaitDelay = 4 * time.Second
	}
	cmd.Stderr = stderr
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return fmt.Errorf("ffmpeg: %w", err)
	}
	return nil
}

func (r Recording) saveCover(ctx context.Context, client *http.Client, work string) (string, error) {
	if r.CoverURL == "" {
		return "", nil
	}
	if _, err := WebURL(r.CoverURL); err != nil {
		return "", fmt.Errorf("profile cover: %w", err)
	}
	data, _, err := httpget.Get(ctx, client, r.CoverURL, 10<<20)
	if err != nil {
		return "", fmt.Errorf("fetch profile cover: %w", err)
	}
	_, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return "", fmt.Errorf("profile cover is not a readable JPEG or PNG image: %w", err)
	}
	file := filepath.Join(work, "cover."+format)
	if err := os.WriteFile(file, data, 0600); err != nil {
		return "", err
	}
	return file, nil
}
