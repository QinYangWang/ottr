#!/usr/bin/env bash
# Regenerate every docs/assets demo screenshot, GIF, hero WebP, and the
# Practice/Virtual Mic video from fixed synthetic fixtures and a fixed clock.
# Outputs depend only on the UI, so rerunning after a UI change shows only that.
#
# Requires: Go (cgo), ffmpeg with libx264, and cwebp (brew install ffmpeg webp).
set -euo pipefail

root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$root"

for tool in ffmpeg cwebp; do
  if ! command -v "$tool" >/dev/null 2>&1; then
    echo "docs-assets: $tool is required (macOS: brew install ffmpeg webp)" >&2
    exit 1
  fi
done
if ! ffmpeg -hide_banner -encoders 2>/dev/null | grep -q ' libx264 '; then
  echo "docs-assets: ffmpeg must include the libx264 encoder" >&2
  exit 1
fi

work="$(mktemp -d "${TMPDIR:-/tmp}/ottr-docs.XXXXXX")"
trap 'rm -rf "$work"' EXIT

export TZ=UTC
export CGO_ENABLED="${CGO_ENABLED:-1}"

# 1. Still screenshots from the deterministic preview harness.
OTTR_PREVIEW="$work/preview" OTTR_PREVIEW_LIGHT=1 \
  go test ./internal/native -run '^TestPreview$' -count=1 >/dev/null

# 2. GIF/video frames and the two voice-page stills from fixed fixtures.
OTTR_DOCS_OUT="$work/docs" \
  go test ./internal/native -run '^TestDocsAssets$' -count=1 >/dev/null

mkdir -p docs/assets
cp "$work/preview/01-library.png" docs/assets/library.png
cp "$work/preview/04-recording.png" docs/assets/recording.png
cp "$work/preview/28-audio-notes.png" docs/assets/audio-notes.png
cp "$work/preview/24-live-subtitles.png" docs/assets/live-subtitles.png
cp "$work/preview/25-first-run.png" docs/assets/onboarding.png
cp "$work/preview/06-playback.png" docs/assets/playback.png
cp "$work/preview/08-summary.png" docs/assets/summary.png
cp "$work/docs/stills/practice.png" docs/assets/practice.png
cp "$work/docs/stills/virtual-mic.png" docs/assets/virtual-mic.png

# 3. Animated demos, 920x575 at 8 fps.
for name in onboarding library recording audio-notes live-subtitles playback; do
  ffmpeg -y -v error -framerate 8 -i "$work/docs/$name/frame-%03d.png" \
    -filter_complex "[0:v]scale=920:575:flags=lanczos,split[s0][s1];[s0]palettegen=max_colors=192:stats_mode=diff[p];[s1][p]paletteuse=dither=bayer:bayer_scale=3" \
    -loop 0 -fflags +bitexact -map_metadata -1 "docs/assets/$name.gif"
done

# 4. Practice & Virtual Mic demo video, 1280x800 at 12 fps.
ffmpeg -y -v error -framerate 12 -i "$work/docs/practice-demo/frame-%03d.png" \
  -c:v libx264 -pix_fmt yuv420p -crf 23 -preset slow -movflags +faststart -an \
  -fflags +bitexact -flags:v +bitexact -map_metadata -1 docs/assets/practice-demo.mp4

# 5. Hero WebP images from the playback screenshot.
cwebp -quiet -q 82 -resize 1280 800 docs/assets/playback.png -o docs/assets/playback-hero-small.webp
cwebp -quiet -q 84 -resize 2560 1600 docs/assets/playback.png -o docs/assets/playback-hero.webp

echo "docs-assets: regenerated docs/assets"
