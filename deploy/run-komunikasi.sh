#!/bin/bash
# Installed as /usr/local/bin/run-komunikasi.sh; loads env then execs the server.
set -euo pipefail
set -a
source /etc/komunikasi/.env
set +a
: "${WEB_DIST_DIR:=/opt/komunikasi/web/dist}"
: "${MEDIA_DIR:=/opt/komunikasi/media}"
export WEB_DIST_DIR MEDIA_DIR
cd /opt/komunikasi
exec /opt/komunikasi/komunikasi-server
