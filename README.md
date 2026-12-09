# Google Photos Import from Exports

## What it does
- Extracts photos/videos from supported archives (.zip, .tar.gz, .tgz, .tar)
- Skips duplicates using MD5 hash check
- Moves processed archives to a `done` folder
- Logs progress to `photo_processor.log`
- Prints summary of the ALL_PHOTOS folder

## Build
- Run `go build -o photo_im_ex_orter` in this directory
- Produces a binary: `photo_im_ex_orter`

## Usage
- Run the binary: `./photo_im_ex_orter [flags]`
- Main flags:
  - `--photos-dir` (default: ALL_PHOTOS) — Directory to store all photos
  - `--archive-dir` (default: .) — Directory to search for archives
  - `--archive-path` — Comma-separated list of archive file paths (overrides archive-dir)

## Example
- `./photo_im_ex_orter --archive-dir /path/to/archives`
- `./photo_im_ex_orter --archive-path /path/a.zip,/path/b.tar.gz`



CGO_ENABLED=0 go build -ldflags -extldflags -static

## Workflow (inbox)

Drop takeout archives into `inbox/` and run:

    ./photo_im_ex_orter

- Scans only the top level of `inbox/` (processed archives in `done/` are never re-scanned).
- Extracts each archive into its own private temp directory, so identical
  relative paths in different archives cannot overwrite each other.
- Copies only files whose MD5 is not already present in `ALL_PHOTOS`.
- Moves each processed archive to `done/`.
