# Task R1-fix2: R1 round-2 leftovers (gno/ only), then T04

## Read first
SPEC.md, CLAUDE.md, gno/ (all).

## Context
Teammate's round-2 re-review: mainnet trust 8/10, no high issues. Fix these leftovers, each with a test, then run tasks/T04.md (testnet deploy). Coordinator decision: draft requests cap drops from 10 to 5 per UTC day (storage deposit is ~7.7 KB per drafted card incl. task; mainnet GNOT budget is small).

## Steps
1. card.gno NewCard: `interfaceURL` must be `http://` or `https://` followed by a non-empty host with no whitespace, max 200 bytes; trailing slashes trimmed only after the host; `chainID` max 64 bytes and `[a-z0-9-]+`. Tests incl. bare `https://`, `http:///`, `https://a b`.
2. registry: increment `opCount`/`reqCount` only after all validation and cap checks pass. Test with a refused call that the counters don't move (note: filetest revive semantics — assert via a unit test that calls the guard path).
3. registry: requests cap = 5/day (update tests/goldens).
4. sign.gno: a write skill tagged "operator" shows Kind "operator only" instead of "write, you sign". Test.
5. registry Replace cooldown: a repeat Replace within 100 blocks keeps the original `UpdatedHeight` for the recent-list position (cooldown measured from the last bump, not a sliding window). Test.
6. Missing tests: recentEntries=10 and boardTasks=50 truncation; nDraft/nApproved assertions in TestReplace; one cross-realm caller test using testing.NewCodeRealm showing a code realm cannot approve someone else's path.
7. `gno test ./... -v && gno lint ./... && gno fmt -diff ./...` clean; commit "r1-fix2: url/chain-id validation, counters, labels, tests".
8. Then carry out tasks/T04.md exactly (it says do not touch gno/; that refers to T04's own steps). Note from T05: the registry route for a stored card is `card/<path without gno.land/r/>` e.g. `card/gnoland/wugnot`; onyx-1 gnoweb is believed to be https://onyx.testnets.gno.land — verify it in T04 step 4.

## Report
Report format from CLAUDE.md for R1-fix2, then T04's report (with gnoweb URLs and tx hashes).
