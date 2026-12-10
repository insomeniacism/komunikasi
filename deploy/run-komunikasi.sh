#!/bin/bash
# Installed as /usr/local/bin/run-komunikasi.sh; loads env then execs the server.
set -euo pipefail
set -a
source /etc/komunikasi/.env
set +a
: "${WEB_DIST_DIR:=/opt/komunikasi/web/dist}"
export WEB_DIST_DIR
cd /opt/komunikasi
exec /opt/komunikasi/komunikasi-server
