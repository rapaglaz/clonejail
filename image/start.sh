#!/bin/sh
#
# Main process of a running VM: the VS Code server and the bridge to the port of the application.
# There is no network interface; both are reachable only through sockets in /run/clonejail.
# Usage: CLONEJAIL_TOKEN=<token> start.sh <directory> <application-port>

set -eu
umask 077

printf '%s' "$CLONEJAIL_TOKEN" >"$HOME/.clonejail-token"
unset CLONEJAIL_TOKEN
rm -f /run/clonejail/web.sock

node /opt/clonejail/bridge.js /run/clonejail/app.sock "127.0.0.1:$2" &

cd "/work/$1"
exec code serve-web --socket-path /run/clonejail/web.sock --connection-token-file "$HOME/.clonejail-token" \
    --accept-server-license-terms --disable-telemetry --default-folder "/work/$1"
