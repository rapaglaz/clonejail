#!/bin/sh
#
# Starts the VS Code server in a running VM, as node. The main process of the VM is bridge.js, which runs as another
# user and leads to the server and to the application. There is no network interface.
# The output goes to a file in the home directory, which has a size limit. clonejail shows it.
# Usage: CLONEJAIL_TOKEN=<token> start.sh <directory>

set -eu
umask 077

# The home directory is empty and in memory
cp -R /opt/clonejail/home/. "$HOME"
exec >>"$HOME/.clonejail.log" 2>&1
printf '%s' "$CLONEJAIL_TOKEN" >"$HOME/.clonejail-token"
unset CLONEJAIL_TOKEN

# The umask closes the socket for the user of bridge.js. The token protects it.
(
    while [ ! -S /tmp/editor.sock ]; do sleep 0.1; done
    chmod 666 /tmp/editor.sock
) &

cd "/work/$1"
exec code serve-web --socket-path /tmp/editor.sock --connection-token-file "$HOME/.clonejail-token" \
    --accept-server-license-terms --disable-telemetry --default-folder "/work/$1"
