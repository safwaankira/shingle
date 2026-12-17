# Task R3-polish: R2 round-3 security fixes + T08 design polish (gateway/ only)

Teammate R2 round 2: safety 7/10 (needs ≥ 8). Not-boring check FAILED (impact 6, screenshot 6, theme 7, clarity 6). This is the final review round for both (cap of 3). Reproduce each security finding with a failing test before fixing. Commit after each part.

## Part A — security (commit "r3: draft lock, healthz, limiter tail, interfaces, draft-ip map")
1. Concurrent draft race: serialize the whole draft path (draftGate → Signer.Call) per realm path AND globally for draft requests (one in flight at a time); a duplicate in flight returns the first call's task. Test: 5 concurrent calls for one realm → 1 tx, 1 cap use.
2. Re-drafting an existing DRAFT card is refused unless the DRAFT is older than 7 days; draftGate scans all open tasks (page through ListTasksJSON), not just 50.
3. /healthz: exempt from limitGET; use a detached 5 s context; never cache a cancelled-context error.
4. ratelimit saturation: check a tail window of 16 for an idle key before refusing.
5. caps.AllowDraftIP: move to the bounded O(1) limiter (same /64 keys); ReleaseDraftIP must not leave empty entries.
6. sanitizeCard: validate EVERY supportedInterfaces entry (https, host = gateway host, path must be `/a2a/<the realm path>`); drop entries that fail; validate skill shape (id/name/description present, lengths).
7. Signer nits: subtract the sim fee from the sim deposit budget; release caps on a pass-2 sign error.
8. ListTasks: filter by state before Resolve. SIGTERM: run hs.Shutdown concurrently with worker drain; (Fly kill_timeout 120 s goes into T09's fly.toml).
9. `go vet ./... && go test -race -count=1 ./...` clean.

## Part B — design polish (commit "page: split layout, seal, type, fixes")
Teammate's three changes + coordinator notes; no new copy except the short chip labels.
1. Desktop ≥ 960 px: two-column split like og.png. Left: wordmark, H1 (max 2 lines at 1440 px), input + button, compact chips with SHORT labels (`r/gnoland/wugnot`, `r/gnoland/blog`, `barkeep (example)`, `r/gov/dao`; full path in data-r), the promise line, the two "Add to Claude" buttons, and a single-line horizontally scrollable command box (no word-break). Right: the complete hanging sign, above the fold at 1440×900 for wugnot (9 skills). Mobile keeps one column with the sign right after the input.
2. Delete the duplicate trust pill under the sign; the wax seal on the sign is the focusable trigger for the trust explanation (tooltip/popover, keyboard accessible). Smooth the seal rim (Bezier wax blob, slight drips), replace the CSS gradient bar with SVG wrought-iron brackets with finials; fix sign.go so the subtitle runs middle-ellipsis BEFORE clamping (barkeep/v0 never shows as BARK…).
3. Typography: Kalam only on the chalkboard inside the sign. Buttons, promise text and Claude Desktop steps use a clean sans (system-ui stack) and mono for commands; IM Fell English SC only for headings and the sign title.
4. Re-run ui-deslop rules and the Not-boring check; take fresh screenshots (desktop 1440×900 and mobile 390×844) for wugnot (mainnet), barkeep (mainnet now — it is live), and the Claude Desktop panel, into gateway/web/screens/ (git-ignored). Regenerate og.png if the sign changed.
5. Tests green; commit.

## Report
Report format from CLAUDE.md + findings table (A1–A8: reproduced? | commit | tests) + screenshot paths.
