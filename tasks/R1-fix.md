# Task R1-fix: fix OpenBot Teammate's R1 review findings (gno/ only)

## Read first
1. SPEC.md (Decisions 2, 11, 13 as updated below)
2. CLAUDE.md
3. All files under gno/

## Context
OpenBot Teammate reviewed gno/ and scored mainnet trust 6/10. For EACH finding below: first reproduce it (a failing test or a filetest output that shows the bug); if you cannot reproduce it, write "not reproduced: <why>" in the report and do not change code for it. Then fix and keep the test. Every fix gets a test.

Spec updates you must apply (coordinator decisions, supersede SPEC.md where they differ):
- Roles: an immutable `deployer` address (const g1ppcdzc7kqr9wwrx38xlqyzcfzykw5c93kmzfe9) and a rotatable `operator` (initially the same address). Only `deployer` may call SetOperator.
- Caps: `RequestDraft` max 10 per UTC day; all operator writes together max 60 per UTC day. Both exposed in Stats() as `requestsToday`, `operatorWritesToday` (computed with a same-day guard).
- Storage: store only the minimal source of truth per entry (Name, Description, SkillsSpec, Status, TaskID, ApprovedBy, UpdatedHeight). Build JSON and Sign on read (Render/CardJSON). The registry's and barkeep's OWN cards are built once in init and cached (cardJSON, cardSign strings).
- Spec size cap: maxSpecBytes = 4096.

## Findings to verify and fix
1. (High) SetOperator is guarded by the operator, not the deployer → add `deployer`; guard SetOperator with deployer; test that operator cannot rotate itself and deployer can.
2. (High) `Quote` emits raw U+2028/U+2029 bytes because the source contains literal characters, and the test masks it → write ASCII escapes ` `/` `; test with escaped literals on the expected side.
3. (High) `Sign` uses sanitize.Blockquote for the description, which keeps inline links/images → render the description line-by-line as `"> " + sanitize.InlineText(line)` after normalising \r\n and \r. Test: description with `[x](https://evil)`, `![i](data:...)`, `<b>`, a gnoweb tx link `[Claim](/r/gnoland/wugnot$help&func=Transfer)`; none may render as a link/image/HTML. Check every other markdown field the same way.
4. (High) Missing caps → in the package: MaxCardName 100, MaxVersion 32, MaxRealmPath 200, MaxSkillID 64, MaxSkillName 100, MaxFunction 100, MaxParams 16, MaxParamLen 64, MaxTags 16, MaxTagLen 32, MaxExamples 8, MaxExampleLen 200; panics with clear messages; tests for each. Apply storage decision above.
5. (Medium) CancelTask after SetOperator → registry CancelTask is operator-only (current operator); test the rotated-out operator is refused and the new one works.
6. (Medium) Daily caps → per the cap decision above; Stats emits both counters; tests at the UTC boundary.
7. (Medium) Render route bug `:r/r/...` and lookups of `r/<path>` → home links use `:r/` + path-without-`gno.land/`… pick ONE consistent route format: `:r/gnoland/wugnot` maps to `gno.land/r/gnoland/wugnot`; fix both link generation and parsing; goldens updated; wrap hrefs with sanitize.URL.
8. (Medium) validatePath allows `.` and single-segment paths → enforce segments matching `[a-z][a-z0-9]*([_-][a-z0-9]+)*`, at least 2 segments after `gno.land/r/` (first may be a g1 address or a namespace), no `.`; tests incl. `gno.land/r/g1…/../../x`.
9. (Medium) A2A conformance → AddSkill requires Description; NewCard requires chainID and an interfaceURL starting with `https://` or `http://`, trims trailing `/`; unexport Card fields behind getters (update callers/tests); barkeep's adoption snippet includes a description.
10. (Medium) Task lifecycle → allow WORKING→REJECTED and INPUT_REQUIRED/AUTH_REQUIRED → FAILED/REJECTED (terminal states stay absorbing); Submit validates skill (non-empty, ≤64) and owner; Transition caps result and reason at 512 bytes; registry gets `RejectTask(cur, id, reason)` (operator only, SUBMITTED or WORKING → REJECTED). Filetests cover INPUT_REQUIRED, AUTH_REQUIRED and REJECTED paths.
11. (Medium) openBy never cleared; homepage eviction → remove openBy entry on every terminal transition; "Recent signs" lists only operator-drafted or approved entries, de-duplicated by path, and a repeat Replace by the same owner within 100 blocks does not re-bump it; test both.
12. (Low) Own card advertises RequestDraft as a user-signable write → change draft_card's description to say it runs through Shingle's A2A endpoint and is signed by Shingle's operator key, and give it tag "operator"; keep approve_draft / replace_card as user writes.
13. (Low) Gas: Quote writes clean spans with WriteString(s[start:i]); own cards cached (see storage decision); barkeep removes unused `counts` or shows it in Render (show it: "Most ordered: ale (3)"); barkeep.Render strips `?query` before routing (also in the registry).
14. (Low) Missing tests → add every test named above plus: 0-skill Sign, re-drafting an existing draft (counts and recent list), maxOpen across days, Render("r/<malicious>"), barkeep day-2 order count reset.

## Steps
1. Work through findings 1–14 in order, committing after each group (1–4, 5–8, 9–11, 12–14) with messages like "r1-fix: deployer key, json escapes, sign injection, caps".
2. After all: `source ~/gnome-tavern/env.sh && cd ~/gnome-tavern/shingle/gno && gno test ./... -v && gno lint ./... && gno fmt -diff ./...` all clean.
3. Measure and report: gas of `Render("")` and `Render("agent-card")` for the registry, and storage bytes added by one CompleteDraft with a 2-skill spec (from filetest `// Storage:` output).

## Files
- Edit/create: only files under gno/.
- Do NOT touch: SPEC.md, CLAUDE.md, tasks/, research/, scripts/.

## Done when
- [ ] Every finding is fixed with a test, or reported as not reproduced with the reason.
- [ ] All tests, lint and fmt clean.
- [ ] Gas and storage numbers reported.

## If blocked
Stop and report.

## Report
Report format from CLAUDE.md, plus a table: finding # | reproduced? | fix commit | test name.
