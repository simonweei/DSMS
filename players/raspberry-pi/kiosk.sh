#!/bin/sh
set -eu

if [ "$#" -ne 1 ]; then
    printf '%s\n' 'Usage: sh kiosk.sh https://signage.example.com/player/' >&2
    exit 2
fi

case "$1" in
    https://*/player/|http://localhost/player/|http://localhost:[0-9]*/player/) ;;
    *) printf '%s\n' 'Use the full HTTPS player URL ending in /player/.' >&2; exit 2 ;;
esac

browser=$(command -v chromium || command -v chromium-browser) || {
    printf '%s\n' 'Chromium is required.' >&2
    exit 1
}
state="${XDG_DATA_HOME:-$HOME/.local/share}/signage-player"
mkdir -p "$state"
exec 9>"$state/kiosk.lock"
flock -n 9 || exit 0

while true; do
    "$browser" --user-data-dir="$state/chromium" --kiosk --no-first-run \
        --hide-crash-restore-bubble "$1" 9>&- || :
    sleep 5
done
