# gospace

Download X Spaces replays and record live Spaces from the terminal. Build with Go 1.21 or later. Audio downloads require `ffmpeg` on `PATH`.

```sh
go build -o gospace ./cmd/gospace
./gospace --help
```

Use a Netscape-format X cookie export containing `auth_token` and `ct0` for requests to X.

```sh
./gospace -c cookies.txt -i 'https://x.com/i/spaces/SPACE_ID' -m
./gospace -c cookies.txt -U 'https://x.com/USERNAME' -e
```

If you already have a playlist URL, pass it directly with `-f` for a master URL or `-d` for a dynamic URL. Add `-M` with a saved metadata JSON file to recover the original title and creator. These inputs can be used without cookies.

```sh
./gospace -M saved.json -f 'https://example.com/master.m3u8' -o 'recordings/[%(creator_screen_name)s] %(title)s'
./gospace -f 'https://example.com/master.m3u8' -o replay -s -p -u
```

The default filename is `(%(creator_name)s)%(title)s-%(id)s`. Templates also support `%(creator_id)s`, `%(creator_screen_name)s`, `%(start_date)s`, and `%(url)s`. Use `%%` for a literal percent sign.

`-m` saves metadata alongside the audio. `-p` writes a portable `.m3u8` in the working directory. `-k` keeps the recording's intermediate files, and `-l` writes a timestamped log. `--write-url FILE` appends the master URL to a file.

Press Ctrl+C during a live Space recording to save the audio captured so far.
