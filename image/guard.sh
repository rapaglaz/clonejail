#!/bin/sh
#
# Entry point of the download phase, the only one with a network. As root it blocks every private
# range (LAN, Tailscale, the Mac), then it drops all privileges for good and runs the command as node.
# The ranges for documentation are included, because "container system dns create --localhost" can lead
# such an address to the loopback of the Mac.
# A failure to load the rules stops the container before the command starts.
# Usage: guard.sh <command> [args...]

set -eu

dns="$(awk '$1 == "nameserver" && $2 !~ /:/ { print $2; exit }' /etc/resolv.conf)"
[ -n "$dns" ] || {
    echo "guard: no IPv4 name server in /etc/resolv.conf" >&2
    exit 1
}

nft -f - <<RULES
table inet guard {
    chain output {
        type filter hook output priority 0; policy accept;
        oif lo accept
        ip daddr $dns udp dport 53 accept
        ip daddr $dns tcp dport 53 accept
        ip daddr { 0.0.0.0/8, 10.0.0.0/8, 100.64.0.0/10, 169.254.0.0/16, 172.16.0.0/12, 192.0.0.0/24, 192.0.2.0/24, 192.168.0.0/16, 198.18.0.0/15, 198.51.100.0/24, 203.0.113.0/24, 224.0.0.0/3 } reject
        ip6 daddr != ::1 reject
    }
}
RULES

# The volume is fresh. Drop CHOWN with the other capabilities before touching the repository.
chown node:node /work

# RES_OPTIONS: the first DNS packet of a new Apple VM is lost, and the default is to wait 5 seconds
exec setpriv --reuid=node --regid=node --init-groups --bounding-set=-all --inh-caps=-all \
    --no-new-privs env HOME=/home/node USER=node RES_OPTIONS="timeout:1 attempts:5" "$@"
