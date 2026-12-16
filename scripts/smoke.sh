#!/usr/bin/env bash
# Read-only smoke test of the three Shingle packages over JSON-RPC abci_query.
# Usage: scripts/smoke.sh <local|onyx-1|gnoland-1>
# Exits non-zero if any check fails. Sends no transactions.
set -uo pipefail

NETWORK="${1:-}"
case "$NETWORK" in
  local)     RPC="http://127.0.0.1:26657" ;;
  onyx-1)    RPC="https://rpc.onyx.testnets.gno.land" ;;
  gnoland-1) RPC="https://rpc.gno.land" ;;
  *) echo "usage: $0 <local|onyx-1|gnoland-1>" >&2; exit 2 ;;
esac

ADDR="g1ppcdzc7kqr9wwrx38xlqyzcfzykw5c93kmzfe9"
REG="gno.land/r/$ADDR/shingle/v0"
BAR="gno.land/r/$ADDR/shingle/barkeep/v0"
A2A_KEYS='["name","description","version","supportedInterfaces","capabilities","defaultInputModes","defaultOutputModes","skills"]'

FAIL=0
ROWS=()

# abci <path> <data>: prints the decoded response value; returns 1 on error.
abci() {
  local data_b64 body
  data_b64="$(printf '%s' "$2" | base64 | tr -d '\n')"
  body="$(jq -nc --arg p "$1" --arg d "$data_b64" \
    '{jsonrpc:"2.0",id:1,method:"abci_query",params:{path:$p,data:$d}}')"
  local resp
  resp="$(curl -sS --max-time 30 -H 'Content-Type: application/json' -d "$body" "$RPC")" || return 1
  local err
  err="$(echo "$resp" | jq -r '.result.response.ResponseBase.Error // empty' 2>/dev/null)"
  if [ -n "$err" ] && [ "$err" != "null" ]; then
    echo "$resp" | jq -r '.result.response.ResponseBase.Log // empty' >&2
    return 1
  fi
  echo "$resp" | jq -r '.result.response.ResponseBase.Data // empty' | base64 -d 2>/dev/null
}

check() { # check <name> <pass:0|1> <detail>
  if [ "$2" = "0" ]; then
    ROWS+=("PASS|$1|$3")
  else
    ROWS+=("FAIL|$1|$3")
    FAIL=1
  fi
}

render_check() { # render_check <realm> <route> <needle>
  local out
  if out="$(abci vm/qrender "$1:$2")" && [ -n "$out" ] && grep -qF -- "$3" <<<"$out"; then
    check "qrender $(basename "$(dirname "$1")")/$(basename "$1"):$2" 0 "contains \"$3\""
  else
    check "qrender $(basename "$(dirname "$1")")/$(basename "$1"):$2" 1 "missing \"$3\""
  fi
}

card_check() { # card_check <realm> <name>
  local out missing
  out="$(abci vm/qrender "$1:agent-card")"
  if missing="$(jq -r --argjson k "$A2A_KEYS" '[$k[] as $x | select(has($x) | not) | $x] | join(",")' <<<"$out" 2>/dev/null)" &&
    [ -z "$missing" ] && [ "$(jq -r .name <<<"$out")" = "$2" ]; then
    check "agent-card $2" 0 "valid JSON, all A2A keys, $(jq '.skills | length' <<<"$out") skills"
  else
    check "agent-card $2" 1 "bad JSON or missing keys: ${missing:-parse error}"
  fi
}

render_check "$REG" "" "# Shingle"
render_check "$BAR" "" "# Barkeep"
card_check "$REG" "Shingle"
card_check "$BAR" "Barkeep"
render_check "$REG" "tasks" "# Task board"

menu="$(abci vm/qeval "$BAR.Menu()")"
if [ -n "$menu" ] && grep -q "string" <<<"$menu"; then
  check "qeval barkeep.Menu()" 0 "$(head -c 60 <<<"$menu" | tr '\n' ' ')"
else
  check "qeval barkeep.Menu()" 1 "empty or error"
fi

printf '\nsmoke %s (%s)\n' "$NETWORK" "$RPC"
printf '%-5s %-34s %s\n' "RES" "CHECK" "DETAIL"
for r in "${ROWS[@]}"; do
  IFS='|' read -r res name detail <<<"$r"
  printf '%-5s %-34s %s\n' "$res" "$name" "$detail"
done
exit "$FAIL"
