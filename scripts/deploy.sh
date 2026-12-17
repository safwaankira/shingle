#!/usr/bin/env bash
# Deploy the three Shingle packages in dependency order:
#   p/shingle/v0 -> r/shingle/v0 -> r/shingle/barkeep/v0
# Usage: scripts/deploy.sh <local|onyx-1|gnoland-1>
# Each package is simulated first, then sent with gas = simulated x 1.3,
# fee = live gas price x 2, max deposit = package file bytes x 100 ugnot x 3
# (x1.5 proved too low on onyx-1: barkeep's init state is 1.74x its files).
# A package already live at its path is skipped. Writes deployments/<network>.json.
set -euo pipefail

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
# shellcheck disable=SC1090
source "$HOME/gnome-tavern/env.sh"

NETWORK="${1:-}"
case "$NETWORK" in
  local)     CHAIN_ID="dev";       RPC="http://127.0.0.1:26657" ;;
  onyx-1)    CHAIN_ID="onyx-1";    RPC="https://rpc.onyx.testnets.gno.land" ;;
  gnoland-1) CHAIN_ID="gnoland-1"; RPC="https://rpc.gno.land" ;;
  *) echo "usage: $0 <local|onyx-1|gnoland-1>" >&2; exit 2 ;;
esac

KEY="tavern"
KEYHOME="$HOME/gnome-tavern/gnokey-home"
ADDR="g1ppcdzc7kqr9wwrx38xlqyzcfzykw5c93kmzfe9"
POLL_SECS=10
POLL_MAX=60 # 60 x 10 s = 10 min
if [ "$NETWORK" = "gnoland-1" ]; then
  POLL_MAX=540 # 90 min: mainnet gpao approval took ~1 h per package
fi
PKGS=(
  "gno.land/p/$ADDR/shingle/v0|gno/p/shingle/v0"
  "gno.land/r/$ADDR/shingle/v0|gno/r/shingle/v0"
  "gno.land/r/$ADDR/shingle/barkeep/v0|gno/r/shingle/barkeep/v0"
)
OUT="$ROOT/deployments/$NETWORK.json"

if [ "$NETWORK" = "gnoland-1" ]; then
  if [ -n "$(git -C "$ROOT" status --porcelain)" ]; then
    echo "refusing: git tree is dirty; commit first" >&2
    exit 1
  fi
  printf 'About to deploy to MAINNET (gnoland-1). Packages are permanent.\nType MAINNET to continue: '
  read -r answer
  if [ "$answer" != "MAINNET" ]; then
    echo "refusing: confirmation not given" >&2
    exit 1
  fi
fi

# query <path> <data>: prints the "data:" payload of an ABCI query.
query() {
  gnokey query "$1" --data "$2" -remote "$RPC" 2>/dev/null | sed -n 's/^data: //p'
}

pkg_status() {
  query vm/qpkgmeta_json "$1" | jq -r '.status // "unknown"' 2>/dev/null || echo unknown
}

# Live gas price: <price amount in ugnot> per <gas>.
GP_JSON="$(gnokey query auth/gasprice -remote "$RPC" 2>/dev/null | sed -n '/^data: /,$p' | sed 's/^data: //')"
GP_GAS="$(echo "$GP_JSON" | jq -r '.gas // empty' 2>/dev/null || true)"
GP_PRICE="$(echo "$GP_JSON" | jq -r '.price // empty' 2>/dev/null | sed 's/ugnot//' || true)"
if [ -z "$GP_GAS" ] || [ -z "$GP_PRICE" ] || [ "$GP_GAS" = "0" ]; then
  GP_GAS=1000 GP_PRICE=1 # research notes floor: 1 ugnot per 1000 gas
fi
echo "network $NETWORK ($CHAIN_ID) via $RPC; gas price ${GP_PRICE}ugnot/${GP_GAS}gas"

addpkg() { # addpkg <path> <dir> <gas-wanted> <fee> <deposit> <simulate-mode>
  echo "" | gnokey maketx addpkg \
    -pkgpath "$1" -pkgdir "$ROOT/$2" \
    -gas-wanted "$3" -gas-fee "${4}ugnot" -max-deposit "${5}ugnot" \
    -chainid "$CHAIN_ID" -remote "$RPC" -simulate "$6" \
    -insecure-password-stdin -home "$KEYHOME" "$KEY" 2>&1
}

field() { # field <label> <text>: value after "LABEL:" on its line
  echo "$2" | sed -n "s/^$1:[[:space:]]*//p" | head -1
}

ENTRIES="[]"
for entry in "${PKGS[@]}"; do
  path="${entry%%|*}"
  dir="${entry##*|}"
  echo
  echo "== $path"
  status="$(pkg_status "$path")"
  if [ "$status" = "live" ]; then
    echo "already live, skipping"
    prev="{}"
    if [ -f "$OUT" ]; then
      prev="$(jq -c --arg p "$path" '(.packages // [])[] | select(.path == $p)' "$OUT" 2>/dev/null || echo '{}')"
      [ -n "$prev" ] || prev="{}"
    fi
    ENTRIES="$(jq -c --arg p "$path" --argjson prev "$prev" \
      '. + [({path: $p, txHash: "", height: 0, gasUsed: 0, deposit: ""} + $prev + {status: "live"})]' <<<"$ENTRIES")"
    continue
  fi

  bytes="$(cat "$ROOT/$dir"/* | wc -c | tr -d ' ')"
  deposit=$(( bytes * 100 * 3 ))
  tx_hash="" height=0 gas_used=0 storage=""

  parked_cap=0
  if [ "$status" = "inert" ]; then
    parked_cap="$(query vm/qpkgmeta_json "$path" | jq -r '.max_deposit // "0"' | sed 's/ugnot//')"
  fi
  if [ "$status" = "inert" ] && [ "${parked_cap:-0}" -ge "$deposit" ]; then
    echo "already submitted and parked (inert); waiting for approval"
  else
    if [ "$status" = "inert" ]; then
      echo "parked with max-deposit ${parked_cap}ugnot < ${deposit}ugnot; resubmitting to the same path"
    fi
    sim="$(addpkg "$path" "$dir" 200000000 1000000 "$deposit" only)" || { echo "$sim"; echo "simulate failed for $path" >&2; exit 1; }
    sim_gas="$(field "GAS USED" "$sim")"
    if [ -z "$sim_gas" ]; then echo "$sim"; echo "no gas estimate for $path" >&2; exit 1; fi
    gas_wanted=$(( (sim_gas * 13 + 9) / 10 ))
    fee=$(( (gas_wanted * GP_PRICE + GP_GAS - 1) / GP_GAS * 2 ))
    echo "simulated gas $sim_gas -> gas-wanted $gas_wanted, fee ${fee}ugnot, max-deposit ${deposit}ugnot ($bytes bytes)"

    res="$(addpkg "$path" "$dir" "$gas_wanted" "$fee" "$deposit" test)" || { echo "$res"; echo "addpkg failed for $path" >&2; exit 1; }
    echo "$res" | grep -E '^(OK!|GAS WANTED|GAS USED|HEIGHT|TX HASH|STORAGE|EVENTS)' | grep -v '^EVENTS' || true
    tx_hash="$(field "TX HASH" "$res")"
    height="$(field "HEIGHT" "$res")"
    gas_used="$(field "GAS USED" "$res")"
    storage="$(echo "$res" | grep -E '^STORAGE (FEE|DELTA)' | tr '\n' ' ' | sed 's/ *$//' || true)"
    if [ -z "$tx_hash" ]; then echo "$res"; echo "no tx hash for $path" >&2; exit 1; fi
  fi

  # wait for the package to go live (gpao approval on inert chains)
  n=0
  while :; do
    status="$(pkg_status "$path")"
    [ "$status" = "live" ] && break
    if [ "$status" = "rejected" ]; then
      echo "REJECTED: $(query vm/qpkgmeta_json "$path")" >&2
      exit 1
    fi
    n=$((n + 1))
    if [ "$n" -gt "$POLL_MAX" ]; then
      echo "timed out after $((POLL_MAX * POLL_SECS / 60)) min waiting for $path to go live (status: $status)" >&2
      exit 1
    fi
    echo "status $status, waiting ${POLL_SECS}s ($n/$POLL_MAX)"
    sleep "$POLL_SECS"
  done
  echo "live"
  if [ -z "$storage" ]; then # inert chains print no STORAGE lines; read the deposit once live
    storage="$(query vm/qstorage "$path" | tr -d '\n' || true)"
  fi
  ENTRIES="$(jq -c --arg p "$path" --arg tx "$tx_hash" --argjson h "${height:-0}" \
    --argjson g "${gas_used:-0}" --arg d "$storage" \
    '. + [{path: $p, txHash: $tx, height: $h, gasUsed: $g, deposit: $d, status: "live"}]' <<<"$ENTRIES")"
done

mkdir -p "$ROOT/deployments"
extra="{}"
if [ -f "$OUT" ]; then
  extra="$(jq -c 'del(.network, .chainId, .rpc, .packages, .gitCommit, .date)' "$OUT" 2>/dev/null || echo '{}')"
fi
jq -n --arg network "$NETWORK" --arg chainId "$CHAIN_ID" --arg rpc "$RPC" \
  --argjson packages "$ENTRIES" --argjson extra "$extra" \
  --arg gitCommit "$(git -C "$ROOT" rev-parse HEAD)" --arg date "$(date -u +%Y-%m-%dT%H:%M:%SZ)" \
  '{network: $network, chainId: $chainId, rpc: $rpc, packages: $packages, gitCommit: $gitCommit, date: $date} + $extra' >"$OUT"
echo
echo "wrote $OUT"
