# Convertr

Convert a single video to a streaming-ready MP4 on an Apple Silicon Mac. Convertr targets Apple 1080p60 Surround playback. It inspects the source with FFprobe, copies compatible streams and uses FFmpeg to create the MP4 in one pass.

## Build and run

Install Xcode Command Line Tools and Homebrew. From the repository root, run

```sh
brew install go ffmpeg
make build
./dist/convertr "/Movies/Example (2025).mkv"
```

This writes `/Movies/Example (2025).mp4`. For an MP4 input, the output is `Example (2025).converted.mp4`. Convertr refuses to overwrite an existing file. Progress goes to stderr, and the completed path goes to stdout.

Build with Go 1.24 or newer. At runtime, keep `ffmpeg` and `ffprobe` on your PATH. Homebrew’s [FFmpeg](https://formulae.brew.sh/formula/ffmpeg) provides both. Use FFmpeg 8 or newer with libx264. All processing runs locally.

## What goes into the MP4

**Video** — Convertr copies progressive 8-bit `yuv420p` H.264 in Baseline, Constrained Baseline, Main or High profile through level 4.2, up to 1920×1080 and 60 fps. It checks both reported frame rates and rejects passthrough above 62.5 Mbps when the bit rate is known. Copying keeps every pixel, including any black bars. Compatibility checks rely on the stream headers.

For other video, Convertr uses libx264 at medium speed, CRF 22, High profile and level 4.2. It samples up to three short sections for consistent centered black bars, deinterlaces flagged frames with BWDIF and scales down as needed while preserving aspect ratio. It keeps the source cadence up to 60 fps. Higher or unknown rates use a 60 fps filter. Tagged PQ and HLG video uses FFmpeg’s [perceptual tone mapping](https://ffmpeg.org/ffmpeg-filters.html#scale) to produce BT.709 SDR. Convertr rejects Dolby Vision profile 5. It does not apply Dolby Vision dynamic metadata.

**Audio** — All English tracks stay in source order. If no audio is tagged English, Convertr warns and uses all untagged tracks. It stops if neither is available. Language selection relies on tags.

- The first selection supplies default AAC stereo at 160 kbps plus Dolby Digital. Convertr copies compatible 48 kHz AC-3 up to 5.1 and 640 kbps. Otherwise it encodes AC-3 at 640 kbps for multichannel audio or 224 kbps for mono and stereo, without synthesizing surround channels.
- Additional tracks, including commentary, use AAC stereo. Convertr copies stereo AAC-LC at 44.1 or 48 kHz when possible. The default track must also be within 5% of 160 kbps to qualify. New AAC tracks use FFmpeg’s AAC encoder.

**Subtitles** — Embedded English text tracks stay selectable as `mov_text`. Convertr never burns them in. It warns when skipping unsupported tracks such as PGS and VobSub. MP4 can lose styling and some accessibility flags. FFmpeg may mark the first subtitle as default when none was marked in the source.

**Chapters and metadata** — Convertr maps source chapters at millisecond precision, track names, language tags, compatible cover art and MP4-supported metadata. Fast start places the playback index before the media data.

## Progress and file safety

Convertr reports the video decision, selected tracks, speed and elapsed time on stderr. Percentage and ETA depend on the duration reported by FFprobe. The final summary includes both file sizes. Only the completed path goes to stdout.

Allow space for one output file alongside the source. Convertr writes to a private temporary directory, then publishes the completed MP4 atomically with a hard link. The filesystem must support hard links. Existing files are never replaced, even if another process creates the destination during conversion. Failure or cancellation with Ctrl-C removes the temporary output.

## Verify and package

```sh
make check
make smoke
make package VERSION=0.1.0
```

`make check` runs Go tests, vet, formatting and shell checks. `make smoke` generates short multilingual videos and verifies stream checksums, audio offsets, subtitle cues, chapters, metadata, cover art, fast start, HDR conversion, cropping, deinterlacing and video limits. `make package` runs the smoke test and writes a macOS ARM64 archive, SHA-256 checksum and candidate Homebrew formula under `dist/`.

## GitHub builds and releases

With GitHub CLI authenticated as an account that can create and push code and workflows to `jdfwarrior/convertr`, start from a clean, committed `main` branch.

```sh
gh auth status
make publish                # Create the public repo if needed and push main
make release VERSION=0.1.0  # Push main and start a versioned release
```

Every branch or tag push starts the [Apple Silicon build](.github/workflows/test.yml) on macOS 15 ARM64. Pull requests run checks and smoke tests without uploading a package. You can also use **Run workflow**. Open the successful run in GitHub Actions and download **convertr-darwin-arm64** within seven days. Unzip the artifact, then run

```sh
shasum -a 256 -c SHA256SUMS
tar -xzf convertr-darwin-arm64.tar.gz
./convertr --version
```

The [release workflow](.github/workflows/release.yml) publishes a versioned archive and checksum to GitHub Releases and updates `Formula/convertr.rb`. Allow Actions to write releases and push to main. After a release succeeds, run `git pull --ff-only` to pick up the formula commit. Choose a higher version for the next release.

### Install from Homebrew after the first release

```sh
brew tap jdfwarrior/convertr https://github.com/jdfwarrior/convertr.git
brew install jdfwarrior/convertr/convertr
convertr "/Movies/Example (2025).mkv"
```

The tap targets macOS 15 or newer on Apple Silicon. Homebrew installs FFmpeg, including FFprobe.
