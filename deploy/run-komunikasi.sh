#!/bin/bash
set -euo pipefail
set -a
source /etc/komunikasi/.env
set +a
exec /opt/komunikasi/komunikasi-server
