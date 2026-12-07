#!/bin/sh
set -e

# Nothing is enabled here: each user opts in with `shelley-tailnet enable`.
# On upgrade, restart the endpoint of every user who has. (Shelley itself
# restarts into a new binary on its own.)
[ -d /run/systemd/system ] || exit 0
for dir in /run/user/*/shelley-tailnet; do
    [ -d "$dir" ] || continue
    uid=$(basename "$(dirname "$dir")")
    user=$(id -nu "$uid")
    systemctl --user --machine="$user@" daemon-reload || true
    systemctl --user --machine="$user@" try-restart shelley-tailnet.service || true
done
