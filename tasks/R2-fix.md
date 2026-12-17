# Task R2-fix: fix OpenBot Teammate's R2 gateway review (gateway/ only)

## Context
Teammate scored the gateway 5/10 for "safe to run publicly with a funded operator key". For EACH finding: reproduce it first (a failing test); if not reproducible, report "not reproduced: why" and leave the code. Then fix with a test. Commit after each group. Do not touch gno/, scripts/, deployments/, SPEC.md, CLAUDE.md, tasks/. Another job may be polling in this repo; add only gateway/ paths when committing; on index.lock wait 20 s and retry.

## Findings
1. (High) signer signs a simulation tx with 100 GNOT MaxDeposit and 50M gas BEFORE caps are checked → check every cap (tx count, GNOT/day, drafts) before building or signing anything; the simulation tx uses MaxDeposit = remaining daily GNOT budget (never more than 3 GNOT) and gas 10M; the real tx re-checks caps after simulation.
2. (High) draft slots can be drained with fake/duplicate realms → before RequestDraft: the realm must exist on chain (vm/qpkgmeta_json status live) with ≥1 callable non-admin function in `$help&json`; refuse if the resolved trust is VERIFIED or APPROVED; refuse if an open task exists for the path (return that task instead, no tx, no cap use). Caps count only a tx actually sent.
3. (High) rate-limiter DoS / IPv6 bypass → key IPv6 by /64; bounded map (10,000 keys) with LRU eviction, O(1) per request; when saturated, return 429. Same limiter for MCP, A2A and GET routes.
4. (High) GET routes unlimited, no singleflight, no negative cache → rate-limit GET routes (120/min per IP key), singleflight in Resolve per realm path, cache not-found for 30 s, cache /healthz for 5 s.
5. (Medium) prompt/model hardening → cap `$help&json` at 16 KB and source at 40 KB / 12 files; wrap each untrusted block in random-nonce delimiters (`<untrusted id="<nonce>">…</untrusted id="<nonce>">`) and strip any occurrence of the delimiter text from the content; cut strings on rune boundaries; worst-case token estimate = 1 token per byte; reserve worst-case cost atomically before the call and settle with real usage after; if a call times out or reports 0 usage, bill the worst case; checkText rejects all bidi/format runes (U+200E/F, U+202A–202E, U+2066–2069, U+061C, U+FEFF), `javascript:`, `data:`, any `://`, and bare domains (`\b[a-z0-9-]+\.(com|io|xyz|land|dev|app|net|org)\b`).
6. (Medium) VERIFIED cards and MCP read outputs not sanitised → ValidCardJSON requires supportedInterfaces[0].url to be https and its host to equal the gateway host or be absent-from-card-overridden; realmPath in the extension must equal the requested path; strip control/bidi runes and HTML-escape `<`/`>` in all string fields served; MCP read results prefixed "Untrusted chain output:" and stripped the same way.
7. (Medium) txbuild control chars → reject C0/C1 controls (incl. NUL, ESC, backspace) and bidi runes in every input (args, pkgPath, gnoweb base, func).
8. (Medium) caps/state robustness → roll only when day > stored day; fsync file then rename; SIGTERM graceful shutdown (stop worker loop, finish in-flight tx, flush caps); http clients refuse redirects (CheckRedirect returns error); worker validates t.Input with cards.ValidPath before doing anything. Document that Fly needs a volume at SHINGLE_STATE_DIR (T09 will mount it).
9. (Medium) conformance → OPTIONS preflight + CORS Allow-Methods/Allow-Headers (Content-Type, Mcp-Session-Id, Mcp-Protocol-Version, A2A-Version) on MCP/A2A; statusWriter implements Unwrap(); auto-card names skip `v[0-9]+` segments (boards2/v0 → "Boards2"); MaxBytesError → HTTP 413; never include RPC URLs or raw upstream errors in responses; ListTasks returns correct totalSize and no phantom nextPageToken; a completed draft artifact reports the current trust (re-resolve); keep the caller's contextId; MCP tools set ToolAnnotations (readOnlyHint for reads, destructiveHint false + openWorldHint for writes since nothing is sent) and an OutputSchema for write tools.
10. (Low) add tests for everything above, including: CheckTx/DeliverTx failure paths, pre-sim cap block, concurrent caps stress (-race), backward clock, a2a limiter, chunked >64 KB body, OPTIONS/CORS, Fly-Client-IP trust only on Fly, model timeout/0-usage billing, ANSI/NUL txbuild args, boards2 naming.

## Steps
1. Findings 1–4 → commit "r2-fix: pre-sign caps, draft gating, limiter, GET protection".
2. Findings 5–7 → commit "r2-fix: model hardening, card + output sanitising, txbuild controls".
3. Findings 8–10 → commit "r2-fix: state robustness, conformance, tests".
4. `go vet ./... && go test -race -count=1 ./...` clean.
5. Re-run the live onyx-1 check from T07 once (draft for `gno.land/r/gov/dao` or another real realm without a card) to prove nothing regressed; report task id, tx hashes, cost.

## Report
Report format from CLAUDE.md + table: finding # | reproduced? | commit | test names.
