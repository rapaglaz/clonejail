#!/bin/sh
#
# Starts the VS Code server in a running VM, as node. The main process of the VM is bridge.js, which runs as another
# user and leads to the server and to the application. There is no network interface.
# The output goes to a file in the home directory, which has a size limit. clonejail shows it.
# Usage: CLONEJAIL_TOKEN=<token> start.sh <directory>

set -eu
umask 077

# The home directory is empty and in memory
exec >>"$HOME/.clonejail.log" 2>&1
cp -R /opt/clonejail/home/. "$HOME"
printf '%s' "$CLONEJAIL_TOKEN" >"$HOME/.clonejail-token"
unset CLONEJAIL_TOKEN

# Not in /tmp, because "rm -rf /tmp/*" is a usual command and would cut off the editor. bridge.js must enter the directory.
run="$HOME/.run"
mkdir -m 711 "$run"

# The umask closes the socket for the user of bridge.js. The token protects it.
(
    while [ ! -S "$run/editor.sock" ]; do sleep 0.1; done
    chmod 666 "$run/editor.sock"
) &

# The volume keeps the modes that code in an earlier VM has set. That code can also have renamed or replaced the
# directory, and then the rest of /work must still be reachable.
chmod u+rwx /work
folder="/work/$1"
if ! { chmod u+rwx "$folder" && cd "$folder"; }; then
    echo "warning: $folder cannot be opened, so the editor shows /work"
    folder=/work
    cd "$folder"
fi
# TMPDIR: the server has a socket of its own. settings.json removes the variable from the terminals.
TMPDIR="$run" exec code serve-web --socket-path "$run/editor.sock" --connection-token-file "$HOME/.clonejail-token" \
    --accept-server-license-terms --disable-telemetry --default-folder "$folder"
