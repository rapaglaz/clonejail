#!/bin/sh
#
# Entry point of the download phase, the only one with a network. As root it blocks every private
# range (LAN, Tailscale, the Mac), then it runs the command as node without any privileges.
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

# Apple container saves the output of the main process on the Mac without a limit. So the command writes to a pipe, and
# limit.sh passes on the first 10 MB and the end as another user, whose files the command cannot open. Only the shell that waits for the
# status stays root. 3 is the status and 4 the output on the Mac, the command must not get them.
# RES_OPTIONS: the first DNS packet of a new Apple VM is lost, and the default is to wait 5 seconds
as_node() {
    setpriv --reuid=node --regid=node --init-groups --bounding-set=-all --inh-caps=-all --no-new-privs "$@"
}
exec 4>&1
status="$(
    {
        {
            result=0
            as_node env HOME=/home/node USER=node RES_OPTIONS="timeout:1 attempts:5" "$@" 2>&1 3>&- 4>&- || result=$?
            # A process in the background would keep the pipe open, and the download would wait for it
            as_node sh -c 'kill -9 -1' 3>&- 4>&-
            echo "$result" >&3
        } | setpriv --reuid=nobody --regid=nogroup --clear-groups --bounding-set=-all --inh-caps=-all \
            --no-new-privs /opt/clonejail/limit.sh 10485760 >&4 2>&1 3>&- 4>&-
    } 3>&1
)"
exit "$status"
