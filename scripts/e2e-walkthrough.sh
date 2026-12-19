#!/usr/bin/env bash
# Self-capturing desktop UI walkthrough for Ottr on macOS.
#
# Drives a real `-tags e2e` Ottr window via `mygo-automation` while a separate
# `cmd/ottr-capture` process records the Ottr window (or full display) directly
# to MP4 using Ottr's own ScreenCaptureKit + H.264/MP4 pipeline (no ffmpeg).
#
# Usage:
#   scripts/e2e-walkthrough.sh [--mode window|display] [--out-dir <dir>] [--capture-bin <path>]
#
# Always runs in an isolated sandbox HOME; never touches ~/Library/Application Support/Ottr.

set -euo pipefail

MODE="window"
OUT_DIR=""
CAPTURE_BIN=""

while [ $# -gt 0 ]; do
	case "$1" in
	--mode)
		MODE="${2:-}"
		shift 2
		;;
	--out-dir)
		OUT_DIR="${2:-}"
		shift 2
		;;
	--capture-bin)
		CAPTURE_BIN="${2:-}"
		shift 2
		;;
	-h | --help)
		awk 'NR > 1 && /^#/ { sub(/^# ?/, ""); print; next } NR > 1 { exit }' "$0"
		exit 0
		;;
	*)
		printf 'unknown argument: %s\n' "$1" >&2
		exit 2
		;;
	esac
done

case "$MODE" in
window | display) ;;
*)
	printf 'invalid --mode %q (want window or display)\n' "$MODE" >&2
	exit 2
	;;
esac

[ "$(uname -s)" = Darwin ] || {
	printf 'FAIL: scripts/e2e-walkthrough.sh runs on macOS (use scripts/e2e-walkthrough.ps1 on Windows)\n' >&2
	exit 1
}

section() { printf '\n== %s\n' "$*"; }
fail() {
	printf 'FAIL: %s\n' "$*" >&2
	exit 1
}

REPO=$(cd "$(dirname "$0")/.." && pwd)
cd "$REPO"

if [ -n "$OUT_DIR" ]; then
	mkdir -p "$OUT_DIR"
	WORK=$(cd "$OUT_DIR" && pwd -P)
else
	WORK=$(mktemp -d "${TMPDIR:-/tmp}/ottr-walkthrough.XXXXXX")
fi

SANDBOX_HOME="$WORK/home"
SHOTS="$WORK/screenshots"
SOCK="$WORK/automation.sock"
STOP_FILE="$WORK/capture.stop"
READY_FILE="$WORK/capture.ready.json"
SUMMARY_FILE="$WORK/capture.summary.json"
CHAPTERS_FILE="$WORK/chapters.jsonl"
CHAPTERS_JSON="$WORK/chapters.json"
MP4_PATH="$WORK/walkthrough.mp4"

mkdir -p "$SANDBOX_HOME" "$SHOTS" "$WORK/app" "$WORK/bin"

APP_PID=""
CAP_PID=""
START_EPOCH=0

cleanup() {
	if [ -n "$CAP_PID" ] && kill -0 "$CAP_PID" 2>/dev/null; then
		touch "$STOP_FILE"
		for _ in $(seq 1 40); do
			kill -0 "$CAP_PID" 2>/dev/null || break
			sleep 0.25
		done
		kill -TERM "$CAP_PID" 2>/dev/null || true
		wait "$CAP_PID" 2>/dev/null || true
	fi
	if [ -n "$APP_PID" ] && kill -0 "$APP_PID" 2>/dev/null; then
		kill -TERM "$APP_PID" 2>/dev/null || true
		wait "$APP_PID" 2>/dev/null || true
	fi
}
trap cleanup EXIT

section "tools & build"
AUTOMATION=$(command -v mygo-automation || true)
if [ -z "$AUTOMATION" ]; then
	GOBIN="$WORK/bin" go install github.com/egoist/mygo/plugins/automation/cmd/mygo-automation 2>/dev/null ||
		GOBIN="$WORK/bin" go install "github.com/egoist/mygo/plugins/automation/cmd/mygo-automation@$(go list -m -f '{{.Version}}' github.com/egoist/mygo)"
	AUTOMATION="$WORK/bin/mygo-automation"
fi
printf 'automation cli: %s\n' "$AUTOMATION"

CGO_ENABLED=1 go build -tags e2e -o "$WORK/app/OttrE2E" ./cmd/studio
ln -sf "$REPO/resources" "$WORK/app/resources"

if [ -z "$CAPTURE_BIN" ]; then
	CGO_ENABLED=1 go build -o "$WORK/bin/ottr-capture" ./cmd/ottr-capture
	CAPTURE_BIN="$WORK/bin/ottr-capture"
fi
printf 'capture cli: %s (mode=%s)\n' "$CAPTURE_BIN" "$MODE"

A() { HOME="$SANDBOX_HOME" "$AUTOMATION" "$@"; }
snap() { A snapshot --full 2>/dev/null || true; }

has_text() {
	local out
	out=$(A snapshot 2>/dev/null || true)
	case "$out" in
	*"$1"*) return 0 ;;
	esac
	return 1
}

wait_text() {
	local text=$1 secs=${2:-15} i=0
	while [ "$i" -lt $((secs * 4)) ]; do
		if has_text "$text"; then return 0; fi
		i=$((i + 1))
		sleep 0.25
	done
	return 1
}

press_control() {
	local kind=$1 label=$2 i=0 id
	while [ "$i" -lt 25 ]; do
		id=$(snap | grep -F "[$kind] \"$label\"" | head -1 | sed -E 's/.* id=([0-9]+).*/\1/' || true)
		if [ -n "$id" ] && A press "id=$id" --settle >/dev/null 2>&1; then return 0; fi
		i=$((i + 1))
		sleep 0.2
	done
	return 1
}

record_chapter() {
	local slug=$1 title=$2 now elapsed
	now=$(date +%s)
	elapsed=$((now - START_EPOCH))
	if [ "$elapsed" -lt 0 ]; then elapsed=0; fi
	printf '{"slug":"%s","title":"%s","elapsed_sec":%d}\n' "$slug" "$title" "$elapsed" >>"$CHAPTERS_FILE"
	A screenshot "$SHOTS/$slug.png" >/dev/null 2>&1 || true
	printf '[%02d:%02d] %s\n' $((elapsed / 60)) $((elapsed % 60)) "$title"
}

section "launch OttrE2E in isolated sandbox"
HOME="$SANDBOX_HOME" MYGO_AUTOMATION="$SOCK" "$WORK/app/OttrE2E" >"$WORK/app.log" 2>&1 &
APP_PID=$!
for _ in $(seq 1 120); do
	[ -S "$SOCK" ] && break
	if ! kill -0 "$APP_PID" 2>/dev/null; then
		tail -30 "$WORK/app.log" >&2 || true
		fail "OttrE2E exited before opening its automation socket"
	fi
	sleep 0.25
done
[ -S "$SOCK" ] || fail "automation socket never appeared (see $WORK/app.log)"
A open --socket "$SOCK" >/dev/null

section "start self-capture ($MODE)"
CAP_ARGS=(--out "$MP4_PATH" --fps 30 --cursor --wait-timeout 20s --max-duration 5m --stop-file "$STOP_FILE" --ready-file "$READY_FILE" --summary-json "$SUMMARY_FILE")
if [ "$MODE" = "display" ]; then
	CAP_ARGS+=(--display)
else
	CAP_ARGS+=(--window "Ottr")
fi
"$CAPTURE_BIN" "${CAP_ARGS[@]}" >"$WORK/capture.log" 2>&1 &
CAP_PID=$!

for i in $(seq 1 80); do
	[ -f "$READY_FILE" ] && break
	if ! kill -0 "$CAP_PID" 2>/dev/null; then
		cat "$WORK/capture.log" >&2 || true
		fail "ottr-capture exited before capturing the first frame"
	fi
	if [ "$i" -eq 2 ] || [ "$i" -eq 8 ]; then
		osascript -e "tell application \"System Events\" to set frontmost of (first process whose unix id is $APP_PID) to true" >/dev/null 2>&1 || true
		A snapshot >/dev/null 2>&1 || true
	fi
	sleep 0.25
done
[ -f "$READY_FILE" ] || fail "ottr-capture did not capture a first frame in time (see $WORK/capture.log)"
START_EPOCH=$(date +%s)

section "drive walkthrough"
if has_text '[button] "Later"'; then
	record_chapter "01-onboarding" "Onboarding"
	press_control "button" "Later" || fail "could not dismiss onboarding via Later"
	sleep 0.6
fi

press_control "button" "Settings" || fail "could not open Settings"
wait_text "Performance & logs" 10 || fail "Settings did not render"
press_control "tab" "Performance & logs" || fail "could not open Performance & logs"
wait_text "Performance monitor" 10 || fail "Performance & logs did not render"
press_control "switch" "Show performance monitor" || fail "could not toggle Show performance monitor"
sleep 0.8
record_chapter "02-perf-monitor" "Enable Performance monitor"

press_control "button" "Close" || true
sleep 0.4
press_control "button" "All Media" || fail "could not navigate to All Media"
sleep 0.8
record_chapter "03-library" "Library"

press_control "button" "Record" || fail "could not navigate to Record"
wait_text "Start Recording" 15 || fail "Record page did not appear"
sleep 1.0
record_chapter "04-record" "Record"

press_control "button" "Voice Note" || fail "could not navigate to Voice Note"
sleep 0.8
record_chapter "05-voice-note" "Voice Note"

press_control "button" "Live Subtitles" || fail "could not navigate to Live Subtitles"
wait_text "Live Subtitles" 10 || fail "Live Subtitles page did not appear"
sleep 0.8
record_chapter "06-live-subtitles" "Live Subtitles"

press_control "button" "Practice" || fail "could not navigate to Practice"
sleep 0.8
record_chapter "07-practice" "Practice"

press_control "button" "Virtual Mic" || fail "could not navigate to Virtual Mic"
sleep 0.8
record_chapter "08-virtual-mic" "Virtual Mic"

press_control "button" "Settings" || fail "could not reopen Settings"
for tab in "General" "Speech" "TTS" "Translation & summary" "About" "Performance & logs"; do
	press_control "tab" "$tab" || fail "could not open Settings tab $tab"
	sleep 0.5
done
sleep 1.0
record_chapter "09-settings-perf-logs" "Settings & Performance logs"

section "stop capture & shut down cleanly"
touch "$STOP_FILE"
wait "$CAP_PID" || {
	cat "$WORK/capture.log" >&2 || true
	fail "ottr-capture exited with an error"
}
CAP_PID=""

kill -TERM "$APP_PID" 2>/dev/null || true
for _ in $(seq 1 40); do
	kill -0 "$APP_PID" 2>/dev/null || break
	sleep 0.25
done
if kill -0 "$APP_PID" 2>/dev/null; then
	kill -KILL "$APP_PID" 2>/dev/null || true
	fail "OttrE2E did not exit cleanly within 10s"
fi
wait "$APP_PID" 2>/dev/null || true
APP_PID=""

# Emit JSON array of chapters.
{
	printf '[\n'
	awk 'NR > 1 { printf ",\n" } { printf "  %s", $0 } END { printf "\n]\n" }' "$CHAPTERS_FILE"
} >"$CHAPTERS_JSON"

[ -s "$MP4_PATH" ] || fail "walkthrough MP4 was not written"
MP4_SIZE=$(wc -c <"$MP4_PATH" | tr -d ' ')
[ "$MP4_SIZE" -gt 1024 ] || fail "walkthrough MP4 is unexpectedly small (${MP4_SIZE} bytes)"

printf '\nPASS: self-captured walkthrough complete\n'
printf '  output dir: %s\n' "$WORK"
printf '  video:      %s (%s bytes)\n' "$MP4_PATH" "$MP4_SIZE"
printf '  chapters:   %s\n' "$CHAPTERS_JSON"
printf '  summary:    %s\n' "$SUMMARY_FILE"
