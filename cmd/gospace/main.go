package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"gospace/internal/cookies"
	"gospace/internal/media"
	"gospace/internal/space"
	"gospace/internal/x"
)

type options struct {
	input, profile, cookieFile, metadataFile                               string
	dynamic, master, output, writeURL                                      string
	verbose, skip, keep, logFile, writeMetadata, playlist, printURL, cover bool
}

type usageError struct{ error }

func parseOptions(args []string, stdout, stderr io.Writer) (options, error) {
	var o options
	fs := flag.NewFlagSet("gospace", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	var descriptions [][2]string
	describe := func(short, name, value, help string) {
		label := "--" + name + value
		if short != "" {
			label = "-" + short + ", " + label
		}
		descriptions = append(descriptions, [2]string{label, help})
	}
	stringFlag := func(short, name string, target *string, value, help string) {
		if short != "" {
			fs.StringVar(target, short, value, help)
		}
		fs.StringVar(target, name, value, help)
		describe(short, name, " VALUE", help)
	}
	boolFlag := func(short, name string, target *bool, help string) {
		fs.BoolVar(target, short, false, help)
		fs.BoolVar(target, name, false, help)
		describe(short, name, "", help)
	}
	describe("h", "help", "", "show this help message")
	stringFlag("i", "input-url", &o.input, "", "Space URL")
	stringFlag("U", "user-url", &o.profile, "", "profile URL for a user's live Space")
	stringFlag("c", "input-cookie-file", &o.cookieFile, "", "Netscape cookie file for X API requests")
	stringFlag("M", "input-metadata", &o.metadataFile, "", "saved Space metadata JSON")
	stringFlag("d", "from-dynamic-url", &o.dynamic, "", "override the dynamic playlist URL")
	stringFlag("f", "from-master-url", &o.master, "", "override the master playlist URL")
	stringFlag("o", "output", &o.output, space.DefaultOutput, "output template (default "+space.DefaultOutput+")")
	stringFlag("", "write-url", &o.writeURL, "", "append the archive playlist URL to a file")
	boolFlag("v", "verbose", &o.verbose, "show detailed diagnostics")
	boolFlag("s", "skip-download", &o.skip, "skip audio download")
	boolFlag("k", "keep-files", &o.keep, "keep intermediate recording files")
	boolFlag("l", "log", &o.logFile, "create a log file")
	boolFlag("m", "write-metadata", &o.writeMetadata, "save Space metadata JSON")
	boolFlag("p", "write-playlist", &o.playlist, "save a portable media playlist in the current directory")
	boolFlag("u", "url", &o.printURL, "print the archive playlist URL")
	boolFlag("e", "embed-cover", &o.cover, "embed the creator's profile image as cover art")
	usage := func(w io.Writer) {
		fmt.Fprintln(w, "Download and record audio from X Spaces.\n\nUsage: gospace [options]\n\nOptions:")
		for _, description := range descriptions {
			fmt.Fprintf(w, "  %-32s %s\n", description[0], description[1])
		}
	}
	if len(args) == 0 {
		usage(stderr)
	}
	if err := fs.Parse(expandShortArgs(fs, args)); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			usage(stdout)
			return o, err
		}
		return o, usageError{err}
	}
	if fs.NArg() != 0 {
		return o, usageError{fmt.Errorf("unexpected argument %q", fs.Arg(0))}
	}
	if o.input == "" && o.profile == "" && o.metadataFile == "" && o.dynamic == "" && o.master == "" {
		return o, usageError{errors.New("provide a Space URL, profile URL, metadata file, or playlist URL")}
	}
	if o.input != "" && o.profile != "" {
		return o, usageError{errors.New("--input-url and --user-url are mutually exclusive")}
	}
	if o.output == "" {
		o.output = space.DefaultOutput
	}
	return o, nil
}

func expandShortArgs(fs *flag.FlagSet, args []string) []string {
	result := make([]string, 0, len(args))
	for i := 0; i < len(args); i++ {
		arg := args[i]
		name, _, equal := strings.Cut(strings.TrimPrefix(arg, "-"), "=")
		flagName := strings.TrimPrefix(name, "-")
		if option := fs.Lookup(flagName); strings.HasPrefix(arg, "-") && option != nil {
			result = append(result, arg)
			if _, boolean := option.Value.(interface{ IsBoolFlag() bool }); !boolean && !equal && i+1 < len(args) {
				i++
				result = append(result, args[i])
			}
			continue
		}
		if arg == "--" {
			return append(result, args[i:]...)
		}
		if len(arg) <= 2 || !strings.HasPrefix(arg, "-") || strings.HasPrefix(arg, "--") {
			result = append(result, arg)
			continue
		}
		start := len(result)
		for j := 1; j < len(arg); j++ {
			short := arg[j : j+1]
			if short == "h" {
				result = append(result, "-h")
				break
			}
			option := fs.Lookup(short)
			if option == nil {
				result = append(result[:start], arg)
				break
			}
			if _, boolean := option.Value.(interface{ IsBoolFlag() bool }); boolean {
				result = append(result, "-"+short)
				continue
			}
			if j+1 < len(arg) {
				result = append(result, "-"+short+"="+arg[j+1:])
			} else {
				result = append(result, "-"+short)
				if i+1 < len(args) {
					i++
					result = append(result, args[i])
				}
			}
			break
		}
	}
	return result
}

func run(ctx context.Context, args []string, stdout, stderr io.Writer) (runErr error) {
	o, err := parseOptions(args, stdout, stderr)
	if errors.Is(err, flag.ErrHelp) {
		return nil
	}
	if err != nil {
		return err
	}
	if o.logFile {
		name := time.Now().Format(".twspace-dl.2006-01-02_15-04-05.000000.log")
		f, err := os.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if err != nil {
			return fmt.Errorf("create log: %w", err)
		}
		defer f.Close()
		stderr = io.MultiWriter(stderr, f)
		defer func() {
			if runErr != nil {
				fmt.Fprintln(f, "gospace:", runErr)
			}
		}()
	}
	return execute(ctx, o, stdout, stderr)
}

func execute(ctx context.Context, o options, stdout, stderr io.Writer) error {
	logger := log.New(stderr, "", 0)
	if o.verbose {
		logger.SetFlags(log.LstdFlags)
	}
	var api *x.Client
	if o.cookieFile != "" {
		f, err := os.Open(o.cookieFile)
		if err != nil {
			return err
		}
		creds, err := cookies.Parse(f)
		f.Close()
		if err != nil {
			return err
		}
		api = x.New(creds)
	}
	raw, meta, err := loadMetadata(ctx, o, api)
	if err != nil {
		return err
	}
	output, err := meta.Filename(o.output)
	if err != nil {
		return usageError{err}
	}
	if o.verbose && meta.ID != "" {
		logger.Printf("Loaded Space %s (%s)", meta.ID, meta.State)
	}
	if o.verbose && o.input == "" && o.profile == "" && o.metadataFile == "" {
		logger.Print("Using a playlist URL without Space metadata")
	}
	if o.writeMetadata {
		var formatted bytes.Buffer
		if err := json.Indent(&formatted, raw, "", "    "); err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(output), 0755); err != nil {
			return err
		}
		if err := os.WriteFile(output+".json", append(formatted.Bytes(), '\n'), 0644); err != nil {
			return err
		}
	}
	if o.skip && !o.playlist && !o.printURL && o.writeURL == "" && o.master == "" && o.dynamic == "" {
		return nil
	}

	archive, dynamic, err := streamURLs(ctx, o, meta, api)
	if err != nil {
		return err
	}
	if o.printURL {
		if _, err := fmt.Fprintln(stdout, archive); err != nil {
			return err
		}
	}
	if o.writeURL != "" {
		f, err := os.OpenFile(o.writeURL, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0644)
		if err != nil {
			return err
		}
		_, err = fmt.Fprintln(f, archive)
		if err := errors.Join(err, f.Close()); err != nil {
			return err
		}
	}

	client := &http.Client{Timeout: 20 * time.Second}
	var playlist media.Playlist
	if o.playlist {
		playlist, err = media.LoadPlaylist(ctx, client, archive)
		if err != nil {
			return err
		}
		file := filepath.Base(output) + ".m3u8"
		if err := os.WriteFile(file, []byte(playlist.History(media.Playlist{}).String()), 0644); err != nil {
			return err
		}
		if o.verbose {
			logger.Printf("Wrote playlist %s", file)
		}
	}
	if o.skip {
		return nil
	}
	if !strings.EqualFold(meta.State, "Running") {
		dynamic = ""
	}
	var cover string
	if o.cover {
		cover = meta.CoverURL
		if cover == "" {
			logger.Print("No creator profile image is available for cover art")
		}
	}
	recording := media.Recording{
		Output: output, Master: archive, Dynamic: dynamic, CoverURL: cover,
		Title: meta.Title, Artist: meta.CreatorName, EpisodeID: meta.ID,
		KeepFiles: o.keep, Verbose: o.verbose, Playlist: playlist,
	}
	return recording.Save(ctx, client, logger, stderr)
}

func loadMetadata(ctx context.Context, o options, api *x.Client) ([]byte, space.Metadata, error) {
	var raw []byte
	var err error
	var profileName, profileID string
	var id string
	switch {
	case o.profile != "":
		if api == nil {
			return nil, space.Metadata{}, usageError{errors.New("--input-cookie-file is required for a profile URL")}
		}
		profileName, err = space.ProfileName(o.profile)
		if err == nil {
			profileID, err = api.UserID(ctx, profileName)
		}
		if err == nil {
			id, err = api.LiveSpaceID(ctx, profileID)
		}
	case o.metadataFile != "":
		raw, err = os.ReadFile(o.metadataFile)
	case o.input != "":
		if api == nil {
			return nil, space.Metadata{}, usageError{errors.New("--input-cookie-file is required for a Space URL")}
		}
		id, err = space.SpaceID(o.input)
	default:
		raw = []byte("{}")
	}
	if err != nil {
		return nil, space.Metadata{}, err
	}
	if id != "" {
		raw, err = api.Space(ctx, id)
		if err != nil {
			return nil, space.Metadata{}, err
		}
	}
	meta, err := space.Parse(raw)
	if err != nil {
		return nil, space.Metadata{}, err
	}
	if id != "" && meta.ID == "" && meta.MediaKey == "" && meta.Scheduled.IsZero() {
		return nil, space.Metadata{}, errors.New("X returned no metadata for this Space")
	}
	if meta.CreatorID == "" && meta.CreatorScreenName != "" && strings.Contains(strings.ReplaceAll(o.output, "%%", ""), "%(creator_id)s") {
		switch {
		case strings.EqualFold(meta.CreatorScreenName, profileName):
			meta.CreatorID = profileID
		case api != nil:
			meta.CreatorID, err = api.UserID(ctx, meta.CreatorScreenName)
			if err != nil {
				return nil, space.Metadata{}, err
			}
		}
	}
	return raw, meta, nil
}

func streamURLs(ctx context.Context, o options, meta space.Metadata, api *x.Client) (master, dynamic string, err error) {
	master, dynamic = o.master, o.dynamic
	if master == "" && dynamic == "" {
		switch {
		case !meta.Scheduled.IsZero():
			return "", "", fmt.Errorf("Space is scheduled for %s", meta.Scheduled.Format(time.DateTime))
		case strings.EqualFold(meta.State, "Ended") && !meta.ReplayAvailable:
			return "", "", errors.New("Space has ended without a replay, provide --from-master-url or --from-dynamic-url if available")
		case meta.MediaKey == "":
			return "", "", errors.New("Space media key is unavailable")
		case api == nil:
			return "", "", usageError{errors.New("--input-cookie-file is required to resolve the Space stream")}
		}
		dynamic, err = api.Dynamic(ctx, meta.MediaKey)
		if err != nil {
			return "", "", fmt.Errorf("resolve Space stream: %w", err)
		}
	} else if dynamic == "" && !o.skip && strings.EqualFold(meta.State, "Running") && api != nil && meta.MediaKey != "" {
		dynamic, err = api.Dynamic(ctx, meta.MediaKey)
		if err != nil {
			return "", "", fmt.Errorf("resolve live playlist, or provide --from-dynamic-url: %w", err)
		}
	}
	if master == "" {
		if !strings.EqualFold(meta.State, "Running") {
			// A derived master can point to a transcoded variant whose segment URLs fail.
			if replay, parseErr := media.WebURL(dynamic); parseErr == nil && replay.Query().Get("type") == "replay" {
				return dynamic, "", nil
			}
		}
		master, err = media.MasterURL(dynamic)
		if err != nil {
			return "", "", err
		}
	} else if _, err := media.WebURL(master); err != nil {
		return "", "", fmt.Errorf("master playlist: %w", err)
	}
	if dynamic != "" && !o.skip && strings.EqualFold(meta.State, "Running") {
		if _, err := media.WebURL(dynamic); err != nil {
			return "", "", fmt.Errorf("dynamic playlist: %w", err)
		}
	}
	return master, dynamic, nil
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, os.Args[1:], os.Stdout, os.Stderr); err != nil {
		fmt.Fprintln(os.Stderr, "gospace:", err)
		var usage usageError
		switch {
		case errors.Is(err, context.Canceled):
			os.Exit(130)
		case errors.As(err, &usage):
			os.Exit(2)
		default:
			os.Exit(1)
		}
	}
}
