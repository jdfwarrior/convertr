# Convertr

Convert a single video to a streaming-ready MP4 on an Apple Silicon Mac. Convertr uses HandBrake’s [Apple 1080p60 Surround preset](https://handbrake.fr/docs/en/latest/technical/official-presets.html) and leaves the original file alone.

## Build and run

Install Xcode Command Line Tools and Homebrew. From the repository root, run

```sh
brew install go handbrake ffmpeg
make build
./dist/convertr "/Movies/Example (2025).mkv"
```

This writes `/Movies/Example (2025).mp4`. For an MP4 input, the output is `Example (2025).converted.mp4`. Convertr refuses to overwrite an existing file. Progress goes to stderr, and the completed path goes to stdout.

The build needs Go 1.24 or newer. At runtime, keep [HandBrakeCLI](https://formulae.brew.sh/formula/handbrake) and FFmpeg 8 or newer on your PATH. Both run locally. You can put `dist/convertr` anywhere on your PATH.

## What goes into the MP4

- **Video** uses H.264 up to 1080p and 60 fps. Fast start puts the playback index before the media data so streaming can begin before the entire file downloads.
- **Audio** keeps all tracks tagged English. If none are tagged English, Convertr keeps untagged audio and prints a warning. If neither is present, it stops. It uses language tags, so it cannot verify what language is spoken.
- **Surround sound** pairs AAC stereo with Dolby Digital for the first selected source, passing through AC-3 when possible. Additional tracks use AAC stereo. If Apple’s AAC encoder fails to initialize, Convertr uses lossless temporary audio and encodes AAC with FFmpeg.
- **Subtitles** keep embedded English text tracks selectable. MP4 cannot store PGS or VobSub as selectable tracks. Convertr warns when skipping English bitmap subtitles. Captions already burned into the video remain visible.
- **Chapters and metadata** come from the source. FFmpeg copies the encoded video without re-encoding it, restores chapter names and timing, track names, compatible cover art and MP4-supported tags, and enables fast start. Container-specific tags and subtitle formatting can be lost.

Allow space for the HandBrake file and final MP4 together. Convertr creates temporary files beside the input and uses a hard link to publish the completed file without overwriting another file. The destination filesystem must support hard links.

## Verify and package

```sh
make check
make smoke
make package VERSION=0.1.0
```

`make check` runs Go tests, vet, formatting and shell checks. `make smoke` generates short multilingual videos and verifies the actual MP4s with FFprobe. `make package` runs the smoke test and writes a macOS ARM64 archive, SHA-256 checksum and candidate Homebrew formula under `dist/`.

## GitHub builds and releases

With GitHub CLI authenticated as an account that can create and push code and workflows to `jdfwarrior/convertr`, start from a clean, committed `main` branch.

```sh
gh auth status
make publish                # Create the public repo if needed and push main
make release VERSION=0.1.0  # Push main and start a versioned release
```

Every branch or tag push starts the [Apple Silicon build](.github/workflows/test.yml) on macOS 15 ARM64. Pull requests run checks only. You can also use **Run workflow**. Open the successful run in GitHub Actions and download **convertr-darwin-arm64** within seven days. Unzip the artifact, then run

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

The tap targets macOS 15 or newer on Apple Silicon. Homebrew installs HandBrakeCLI and FFmpeg as dependencies.
