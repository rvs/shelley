#!/bin/sh
set -e

[ -d /run/systemd/system ] || exit 0
systemctl daemon-reload || true
systemctl enable shelley-share.service >/dev/null 2>&1 || true
systemctl restart shelley-share.service || true
# First install: the service asks to be put on the tailnet; the link is in
# its log. See /usr/share/doc/shelley-share/sharing.md.
