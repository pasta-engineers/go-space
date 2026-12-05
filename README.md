# gospace

Download X Spaces replays and record live Spaces from the terminal.

## Table of contents

- [Quick start](#quick-start)
- [Installation](#installation)
- [Installing FFmpeg](#installing-ffmpeg)
- [Extracting cookies](#extracting-cookies)
- [Usage](#usage)
  - [Download a replay with metadata and cover art](#download-a-replay-with-metadata-and-cover-art)
  - [Record a profile's live Space](#record-a-profiles-live-space)
  - [Export links and a playlist without downloading audio](#export-links-and-a-playlist-without-downloading-audio)
  - [Download from a saved playlist URL](#download-from-a-saved-playlist-url)

## Quick start

1. **Get the binary.** Download and extract the asset for your operating system and CPU from [GitHub Releases](https://github.com/pasta-engineers/go-space/releases).

2. **[Install FFmpeg](#installing-ffmpeg).** Skip this step if `ffmpeg -version` already works in your terminal.
3. **Export your X cookies** to `cookies.txt` using the steps [below](#extracting-cookies).
4. **Download a Space.** Replace `SPACE_ID` with the ID from your Space link.

   ```sh
   ./gospace -c cookies.txt -i 'https://x.com/i/spaces/SPACE_ID'
   ```

   On Windows, use `.\gospace.exe` in PowerShell.

## Installation

Published releases include Linux and Windows binaries for x86-64 systems.

To build from source with Go 1.21 or later, run:

```sh
git clone https://github.com/pasta-engineers/go-space.git
cd go-space
go build -o gospace ./cmd/gospace
```

## Installing FFmpeg

Audio downloads require `ffmpeg` on your `PATH`.

- **Windows (PowerShell)** — If you have [WinGet](https://learn.microsoft.com/en-us/windows/package-manager/winget/), run `winget install --id Gyan.FFmpeg -e`. For a manual install, get a Windows build from the [FFmpeg download page](https://ffmpeg.org/download.html), extract it, and add the `bin` folder containing `ffmpeg.exe` to your user `Path`.
- **macOS** — With [Homebrew](https://formulae.brew.sh/formula/ffmpeg) installed, run `brew install ffmpeg`.
- **Ubuntu or Debian** — Run `sudo apt update` followed by `sudo apt install ffmpeg`. For other distributions, see the [Linux packages on the FFmpeg download page](https://ffmpeg.org/download.html#packages).

Open a new terminal and run `ffmpeg -version`. If it prints version information, gospace can find FFmpeg.

## Extracting cookies

For Space and profile lookups, gospace needs two cookies from your signed-in X session. You can create the Netscape-format file directly in Chrome or Edge.

In chrome, install [get cookies](https://chromewebstore.google.com/detail/cclelndahbckbenkjhflpdbgdldlbecc?utm_source=item-share-cb) extension, open [x.com](x.com) page and sign in, open the extension and export the cookies.

For exporting cookies manually:

1. Sign in to [X](https://x.com/) in your browser.
2. Open DevTools and select **Application → Storage → Cookies → https://x.com**. See the [Chrome DevTools cookie guide](https://developer.chrome.com/docs/devtools/application/cookies).
3. Find the `auth_token` and `ct0` rows for `x.com`. Copy each **Value** into the matching row below and save it as plain text named `cookies.txt`. Use one literal tab between fields.

   ```text
   # Netscape HTTP Cookie File
   .x.com	TRUE	/	TRUE	0	auth_token	REPLACE_WITH_AUTH_TOKEN
   .x.com	TRUE	/	TRUE	0	ct0	REPLACE_WITH_CT0
   ```

Keep `cookies.txt` private because it contains active session credentials. If your X session expires, sign in again and replace both values.

## Usage

### Download a replay with metadata and cover art

```sh
./gospace -c cookies.txt -i 'https://x.com/i/spaces/SPACE_ID' -m -e \
  -o 'recordings/[%(creator_screen_name)s] %(title)s-%(id)s'
```

`-m` saves the metadata JSON alongside the audio, and `-e` embeds the creator's profile image when available. The default output stem is `(%(creator_name)s)%(title)s-%(id)s`. Other template fields include `%(start_date)s`, `%(creator_id)s`, and `%(url)s`. Use `%%` for a literal percent sign.

### Record a profile's live Space

```sh
./gospace -c cookies.txt -U 'https://x.com/USERNAME' -m --write-url master-urls.txt
```

`-U` looks up a Space the account is currently hosting. `--write-url` appends the master playlist URL to the file. Press Ctrl+C during a live recording to save the audio captured so far.

### Export links and a playlist without downloading audio

```sh
./gospace -c cookies.txt -i 'https://x.com/i/spaces/SPACE_ID' -s -u -p -o replay
```

`-s` skips the audio download, `-u` prints the archive playlist URL, and `-p` saves a portable `replay.m3u8` in the current directory. For ended Spaces, gospace uses the replay playlist from X when available. Use `-s -m` when you only need the metadata JSON.

### Download from a saved playlist URL

```sh
./gospace -M saved.json -f 'https://example.com/master_playlist.m3u8' -o 'replays/%(title)s'
```

A direct URL works without cookies. Use `-f` for a master URL or `-d` for an X dynamic playlist URL. `-M` supplies saved metadata for naming and tags. If you only have the URL, omit `-M` and use a literal output stem such as `-o replay`.

For diagnostics, combine `-v -l` to show detailed output and save it to a log. Add `-k` to keep intermediate recording files. Run `./gospace --help` for all options.

## License

This project is licensed under the [MIT License](LICENSE).

## Acknowledgements

HoloArchivists [https://github.com/HoloArchivists/twspace-dl](https://github.com/HoloArchivists/twspace-dl)
