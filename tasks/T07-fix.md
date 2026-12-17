# Task T07-fix: worker/caps follow-ups, then Barkeep mainnet deploy

## Coordinator decisions (supersede SPEC.md where different)
- Caps: operator txs 60/UTC day; GNOT spent 10/UTC day (one draft ≈ 1.44 GNOT incl. deposit; 6 launch drafts must fit in one day); draft requests stay 5/day in the realm — the gateway cap stays 5/day too. Model $1 total unchanged.
- CancelTask stays out of the signer allow-list (keep it strict); document A2A CancelTask as unsupported for running drafts.
- Drop `Admin*`, `Mod*`, `Set*`, `Init*`, `Upgrade*`, `Owner*`, `Pause*`, `Unpause*` functions in CODE before the model sees them and again in validation (rules decide, the model explains). If that leaves 0 skills, keep them but tag "admin".
- DeepSeek: keep the fallback code; on HTTP 402/401 mark the provider unavailable for 1 hour and log once. No top-up needed.

## Steps (gateway/ only)
1. Apply the caps above (tests updated).
2. Admin/moderator filter in worker (both before prompt and in validation) + tests.
3. Stale WORKING recovery: the worker also picks up tasks in WORKING that were claimed by our operator more than 10 minutes ago (by UpdatedHeight vs current height, ~5 s/block) and retries once; if FailTask itself is refused by a cap, it logs and retries next UTC day. Test.
4. When a simulation fails with a chain error type, surface the chain's message (decode the error's `Log`/`Data` fields) instead of "bad simulate response". Test with a recorded fixture.
5. `go vet ./... && go test -race ./...`; commit gateway only: "gateway: admin filter, caps, stale task recovery".

## Then: Barkeep mainnet deploy (user-authorised)
6. Confirm p/shingle/v0 and r/shingle/v0 are `live` on gnoland-1 (vm/qpkgmeta_json).
7. `echo MAINNET | scripts/deploy.sh gnoland-1` (it skips live packages and deploys barkeep/v0). If the script times out while barkeep is "inert"/pending, poll every 60 s up to 90 min until `live`.
8. Fill missing tx details for p/ and r/ in deployments/gnoland-1.json from the earlier deploy (tx hashes: r/shingle/v0 `URM2M/LZ3Q3gHxDxeVQ8/dlqWtws6DNU6jyU13O52aY=` at height 2337818; find p/'s at height 2336877 via the RPC `tx_search` or `block_results`).
9. `scripts/smoke.sh gnoland-1` must pass for all three; commit `deployments/` + any script fix: "deploy: mainnet barkeep, smoke".
Do NOT run any draft or demo calls on mainnet in this task.

## Report
Report format from CLAUDE.md + mainnet status of all three packages, final GNOT balance.
