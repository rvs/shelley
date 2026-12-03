#!/bin/sh
set -e

[ -d /run/systemd/system ] || exit 0
systemctl disable --now shelley-share.service >/dev/null 2>&1 || true
