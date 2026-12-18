#!/usr/bin/env bash
# Desktop end-to-end check for Ottr on macOS. Opt-in, never run in CI: it needs
# a window server, TextEdit, and Screen Recording permission for the terminal
# that runs it (System Settings › Privacy & Security › Screen Recording).
#
# It drives the real app through the MyGo automation plugin (built with
# -tags e2e), the check that used to be done by hand:
#   1. opens a scratch TextEdit document to have a closable window to record;
#   2. opens the New Recording page, picks that window as the source, starts
#      recording;
#   3. opens Settings while recording and checks Settings takes the pane;
#   4. closes the recorded window and checks the recording ends by itself,
#      saves an mp4 with its poster, and gets a media row.
# The app and the automation CLI run with HOME pointed at a temp directory, so
# the real ~/Library/Application Support/Ottr is never touched.
#
#   scripts/e2e-macos.sh            run and remove the temp folder
#   scripts/e2e-macos.sh --keep     keep the folder: app log, snapshots, recording
#
# No model downloads are needed: live captions are left off.

set -euo pipefail

usage() {
	awk 'NR > 1 && /^#/ { sub(/^# ?/, ""); print; next } NR > 1 { exit }' "$0"
}

KEEP=0
for arg in "$@"; do
	case "$arg" in
	--keep) KEEP=1 ;;
	-h | --help)
		usage
		exit 0
		;;
	*)
		printf 'unknown argument: %s\n' "$arg" >&2
		usage >&2
		exit 2
		;;
	esac
done

section() { printf '\n== %s\n' "$*"; }
fail() {
	printf 'FAIL: %s\n' "$*" >&2
	exit 1
}

[ "$(uname -s)" = Darwin ] || fail "this script drives macOS TextEdit and osascript; it only runs on macOS"

REPO=$(cd "$(dirname "$0")/.." && pwd)
cd "$REPO"

WORK=$(mktemp -d "${TMPDIR:-/tmp}/ottr-e2e.XXXXXX")
# On macOS $TMPDIR is /var/... which is a symlink to /private/var/...; the
# TextEdit document path comes back resolved, so match either spelling.
WORK_REAL=$(cd "$WORK" && pwd -P)
SANDBOX_HOME="$WORK/home"
SOCK="$WORK/automation.sock"
mkdir -p "$SANDBOX_HOME"
APP_PID=""
TE_STARTED=0
AUTOMATION=""
DOC=""
DOCNAME=""

# close_scratch_window closes only the TextEdit document this script opened
# (its path is under $WORK); a document the user already had open is left alone.
close_scratch_window() {
	[ -n "$DOC" ] || return 0
	osascript >/dev/null 2>&1 <<APPLESCRIPT || true
tell application "TextEdit"
	repeat with d in (every document)
		try
			set p to (path of d as text)
			if p starts with "$WORK_REAL" or p starts with "$WORK" then close d saving no
		end try
	end repeat
end tell
APPLESCRIPT
}

cleanup() {
	local rc=$?
	if [ -n "$APP_PID" ] && kill -0 "$APP_PID" 2>/dev/null; then
		kill "$APP_PID" 2>/dev/null || true
		wait "$APP_PID" 2>/dev/null || true
	fi
	close_scratch_window
	if [ "$TE_STARTED" = 1 ]; then
		# Only quit TextEdit if this script started it and no documents remain.
		osascript >/dev/null 2>&1 <<'APPLESCRIPT' || true
tell application "TextEdit"
	if (count of documents) is 0 then quit
end tell
APPLESCRIPT
	fi
	if [ "$rc" -ne 0 ] || [ "$KEEP" = 1 ]; then
		printf '\nkept: %s\n' "$WORK"
	else
		rm -rf "$WORK"
	fi
}
trap cleanup EXIT

section "tools"
AUTOMATION=$(command -v mygo-automation || true)
if [ -z "$AUTOMATION" ]; then
	GOBIN="$WORK/bin" go install github.com/egoist/mygo/plugins/automation/cmd/mygo-automation 2>/dev/null ||
		GOBIN="$WORK/bin" go install "github.com/egoist/mygo/plugins/automation/cmd/mygo-automation@$(go list -m -f '{{.Version}}' github.com/egoist/mygo)"
	AUTOMATION="$WORK/bin/mygo-automation"
fi
printf 'automation cli: %s\n' "$AUTOMATION"

# The CLI stores its session files in the user's cache directory; HOME keeps
# them in the sandbox, as it does for the app.
A() { HOME="$SANDBOX_HOME" "$AUTOMATION" "$@"; }
snap() { A snapshot --full 2>/dev/null || true; }

# has_text reads the window's element snapshot and reports whether it says text.
# It captures the snapshot whole and matches with a shell case: a pipeline into
# grep -q would let grep exit early, and under pipefail the writer's SIGPIPE
# would then report the pipeline as failed even though the text matched.
has_text() {
	local out
	out=$(A snapshot 2>/dev/null || true)
	case "$out" in
	*"$1"*) return 0 ;;
	esac
	return 1
}

wait_text() {
	local text=$1 secs=${2:-20} i=0
	while [ "$i" -lt $((secs * 4)) ]; do
		if has_text "$text"; then return 0; fi
		i=$((i + 1))
		sleep 0.25
	done
	return 1
}

id_of_label() {
	snap | grep -F "[button] \"$1\"" | head -1 | sed -E 's/.* id=([0-9]+).*/\1/'
}

# press_label presses the first button labelled label from a fresh snapshot.
# The window redraws while a preview arrives, which can make a ref stale
# between one command and the next, so each try reads the tree again.
press_label() {
	local label=$1 i=0 id
	while [ "$i" -lt 25 ]; do
		id=$(id_of_label "$label")
		if [ -n "$id" ] && A press "id=$id" --settle >/dev/null 2>&1; then return 0; fi
		i=$((i + 1))
		sleep 0.2
	done
	return 1
}

section "build (tag e2e)"
mkdir -p "$WORK/app"
CGO_ENABLED=1 go build -tags e2e -o "$WORK/app/OttrE2E" ./cmd/studio
ln -s "$REPO/resources" "$WORK/app/resources"
printf 'built %s\n' "$WORK/app/OttrE2E"

section "scratch window"
DOC="$WORK/ottr-e2e-$$.txt"
DOCNAME=$(basename "$DOC")
printf 'Ottr E2E scratch document\n' >"$DOC"
if ! pgrep -x TextEdit >/dev/null 2>&1; then TE_STARTED=1; fi
open -a TextEdit "$DOC"

section "launch app in a sandbox HOME"
HOME="$SANDBOX_HOME" MYGO_AUTOMATION="$SOCK" "$WORK/app/OttrE2E" >"$WORK/app.log" 2>&1 &
APP_PID=$!
for _ in $(seq 1 120); do
	[ -S "$SOCK" ] && break
	if ! kill -0 "$APP_PID" 2>/dev/null; then
		tail -20 "$WORK/app.log" >&2 || true
		fail "the app exited before opening its automation socket"
	fi
	sleep 0.25
done
[ -S "$SOCK" ] || fail "the automation socket never appeared (see $WORK/app.log)"
A open --socket "$SOCK" >/dev/null

section "drive: New Recording → Window source → Start Recording"
if has_text '[button] "Later"'; then
	press_label "Later" || fail "the first-run guide did not go away"
	sleep 0.5
fi
press_label "Record" || fail "no Record button in the window"
wait_text "Start Recording" 20 || fail "the New Recording page did not appear"
press_label "Window" || fail "no Window source button"

CARD_KEY=""
for _ in $(seq 1 80); do
	CARD_KEY=$(snap | grep -F 'key=src-card-window:' | grep -F -- "$DOCNAME" | head -1 |
		sed -E 's/.*key=(src-card-window:[0-9]+).*/\1/' || true)
	[ -n "$CARD_KEY" ] && break
	sleep 0.25
done
[ -n "$CARD_KEY" ] || fail "the source picker never listed $DOCNAME"
A press "key=$CARD_KEY" --settle >/dev/null 2>&1 || fail "picking the window card failed"
wait_text "$DOCNAME" 20 || fail "the record page does not name $DOCNAME after picking it"
press_label "Start Recording" || fail "no Start Recording button"
wait_text "Stop Recording" 20 || fail "recording did not start"
sleep 2

section "drive: Settings takes the pane while recording"
press_label "Settings" || fail "no Settings button while recording"
wait_text "Theme" 20 || fail "the Settings page did not appear while recording"
if has_text "Stop Recording"; then
	fail "the recording page stayed beside Settings while recording"
fi
press_label "Close" || fail "no Close button in Settings"
wait_text "Stop Recording" 20 || fail "closing Settings did not return to the recording page"

section "close the recorded window: the recording must end and save"
CLOSE_AT=$(date +%s)
close_scratch_window
STOPPED=0
for _ in $(seq 1 60); do
	if ! has_text "Stop Recording"; then
		STOPPED=1
		break
	fi
	sleep 0.25
done
[ "$STOPPED" = 1 ] || fail "the recording did not stop within 15 s of closing the recorded window"
STOP_SECS=$(($(date +%s) - CLOSE_AT))
[ "$STOP_SECS" -le 10 ] || fail "stopping took ${STOP_SECS}s after the recorded window closed"
A snapshot >"$WORK/snapshot-after.txt" 2>/dev/null || true

MOVIES="$SANDBOX_HOME/Movies/Ottr"
MP4=$(find "$MOVIES" -maxdepth 1 -name '*.mp4' -size +1k -print -quit 2>/dev/null || true)
[ -n "$MP4" ] || fail "no recording video saved in $MOVIES: $(ls -la "$MOVIES" 2>/dev/null || true)"
[ -n "$(find "$MOVIES" -maxdepth 1 -name '*.jpg' -print -quit 2>/dev/null || true)" ] ||
	fail "no poster written beside $MP4"
if command -v ffprobe >/dev/null 2>&1; then
	DUR=$(ffprobe -v error -show_entries format=duration -of default=nw=1:nk=1 "$MP4" 2>/dev/null || true)
	HAS_VIDEO=$(ffprobe -v error -select_streams v:0 -show_entries stream=codec_name -of default=nw=1:nk=1 "$MP4" 2>/dev/null || true)
	[ -n "$HAS_VIDEO" ] || fail "ffprobe found no video stream in $MP4"
	awk -v d="${DUR:-0}" 'BEGIN { exit !(d + 0 >= 0.5) }' || fail "ffprobe says $MP4 is only ${DUR:-0}s long"
fi
if command -v sqlite3 >/dev/null 2>&1; then
	DB="$SANDBOX_HOME/Library/Application Support/Ottr/ottr.db"
	N=$(sqlite3 "file:$DB?mode=ro" "SELECT COUNT(*) FROM media WHERE source = 'recording';" 2>/dev/null || echo 0)
	[ "$N" -ge 1 ] || fail "the library has no media row for the rejected recording in $DB"
fi

section "check app log for UI/rebuild errors"
# MyGo's inspector warns when the root Dynamic is remade repeatedly. Treat any
# such warning and any app/runtime error as a test failure. The macOS
# InputMethodKit line about IMKCFRunLoopWakeUpReliable is a harmless system log
# emitted for unbundled apps, so it is the one filtered line.
if grep -nE 'mygo: A (Dynamic|DynamicOn)|made its elements anew|panic:|fatal error:|runtime error:' "$WORK/app.log" >&2; then
	fail "the app log contains MyGo rebuild warnings or runtime errors"
fi
if grep -nE '(^|[^[:alnum:]])error[ :]' "$WORK/app.log" | grep -vF 'error messaging the mach port for IMKCFRunLoopWakeUpReliable' >&2; then
	fail "the app log contains an unexpected error"
fi
printf 'app log clean (ignored macOS IMK mach-port informational line)\n'

printf '\nPASS: recording stopped %ds after the recorded window closed; saved %s\n' "$STOP_SECS" "$(basename "$MP4")"
