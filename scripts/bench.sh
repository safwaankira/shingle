#!/usr/bin/env bash
# Times the live gateway's /card/ endpoint from this machine. Read-only.
# Usage: scripts/bench.sh [realm-path] [runs]
#   cold = a new curl process: new TCP + TLS connection, first request
#   warm = a second request on that same kept-alive connection
# The gateway caches resolved cards for 60 s, so after the first run the
# server side is warm too; the cold/warm split is about the connection.
set -euo pipefail

GW="${SHINGLE:-https://shingle-tavern.fly.dev}"
REALM="${1:-gno.land/r/gnoland/wugnot}"
RUNS="${2:-10}"
URL="$GW/card/$REALM"
FMT='%{http_code} %{time_connect} %{time_appconnect} %{time_starttransfer} %{time_total}\n'

echo "# $(date -u +%Y-%m-%dT%H:%M:%SZ)  GET $URL  x$RUNS"
echo "# run  kind  http  tcp_s  tls_s  ttfb_s  total_s"
cold=(); warm=()
for i in $(seq 1 "$RUNS"); do
  out=$(curl -s -o /dev/null -o /dev/null -w "$FMT" "$URL" "$URL")
  c=$(sed -n 1p <<<"$out"); w=$(sed -n 2p <<<"$out")
  printf '%4d  cold  %s\n%4d  warm  %s\n' "$i" "$c" "$i" "$w"
  cold+=("$(awk '{print $5}' <<<"$c")"); warm+=("$(awk '{print $5}' <<<"$w")")
done

stats() { printf '%s\n' "$@" | sort -n | awk '{a[NR]=$1} END {printf "min %.3f  median %.3f  max %.3f s\n", a[1], (NR%2 ? a[(NR+1)/2] : (a[NR/2]+a[NR/2+1])/2), a[NR]}'; }
echo "# cold total: $(stats "${cold[@]}")"
echo "# warm total: $(stats "${warm[@]}")"
