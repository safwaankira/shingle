# Shingle

## Goal
Any Gno realm can hang out a shingle: a standard A2A v1.0 agent card plus a one-click "Add to Claude" install, so AI agents can find, read and use it, while every state change is still signed by a human.

Problem (evidence):
- Gno's own plan "AI agents x Gno" (https://github.com/gnolang/gno/issues/5661) lists T8 "realm exposes the a2a v1.0 task interface (8 lifecycle states)" and T13 "pre-configured install artifacts" as open, with use cases U3 (realm as an A2A service, discoverable through an agent card) and U4 (one-click "Add to AI client").
- gno-mcp's ADR `docs/adr/a2a_serve_mode.md` (gnoverse/gno-mcp) marks A2A serve mode "accepted, not yet in tree" and expects "a community library" for the realm side. Neither exists today (gno master has no a2a code; checked 16 Dec 2026).
- Mainnet realms ship with empty doc comments (r/gnoland/wugnot, r/gnoland/blog), so an agent reading `$help` gets function names and nothing else.
- Named users: Arjun, a Bengaluru Go developer shipping his first realm, wants agents to be able to use it without writing an MCP server; Meera, a Pune DeFi user in Claude Desktop, wants to ask "what can wugnot do?" and get a safe, signable action.
- Gallery check (886 Gnome Tavern builds, 16 Dec): 0 builds do agent cards, A2A or install artifacts.

## Type
build (hackathon: Gnome Tavern, Gno.land, DoraHacks)

## References
- research/gno-realm-patterns.md: realm syntax (v1.9 mainnet: `cur realm`, `cross(cur)`), tests, deploy, gpao approval, Adena.
- research/a2a-agent-cards.md: A2A v1.0 card schema (supportedInterfaces[], no url/protocolVersion), 8 TASK_STATE_* values, SendMessage/GetTask/CancelTask/ListTasks, `$help&json`, vm/qdoc, vm/qrender, gno-mcp facts, demo realms that exist.
- Tracker winner patterns used: Moolam's "judge in ten minutes" proof table; XooX one chain-only hook with crisp rules; "rules in code, model only for what rules can't see"; ship with history (pre-filled cards); one concrete refusal in the demo.

## Decisions (from grilling, 16 Dec)
1. Scope: all four parts: (a) Gno package, (b) registry realm that is also the live demo service, (c) gateway on Fly.io, (d) "Add to Claude" install page.
2. Writes: humans sign. Any skill that changes a user's state returns an unsigned tx (JSON), a gnokey command and a gnoweb/Adena action link. No agent ever signs for a user.
   - Exception, stated in the README: the Shingle service key signs only its OWN operational txs (submitting a draft-card task on a requester's behalf, completing it). Capped in code (updated after R1): max 10 draft requests and 60 operator writes per UTC day; drafts store only their spec (JSON and sign built on read) to bound storage deposit. Roles: immutable deployer (rotates the operator), rotatable operator (runs tasks).
3. Hosting: one Fly.io machine, shared-cpu-1x 256 MB, stays inside the user's $22/month total cap.
4. Name: Shingle ("hang out your shingle"). Never use a "Gno" prefix anywhere in names.
5. Demo service: "draft a card". An agent asks Shingle to draft a card for realm X; the worker reads X's source and doc JSON, writes plain skill descriptions with a model, and posts the draft on chain.
6. Auto cards: the gateway serves a basic card for ANY mainnet realm, built from gnoweb `$help&json`, badged "unverified".
7. Install targets: Claude Code and Claude Desktop only.
8. Model: NEAR AI Cloud first, DeepSeek fallback. Spend cap $1.00 total, enforced in code (counter persisted on disk; refuses calls past the cap).
9. Look: painted tavern sign. Each card renders as a hanging wooden sign with gilded lettering; skills listed as a chalkboard menu.
10. Judge path: paste any mainnet realm path, its sign and skills appear in about a second, with "Add to Claude" buttons. No wallet, no login.
11. Drafts are public at once with a "community draft" badge. Approval: only the address in the realm path (gno.land/r/<g1addr>/...) can approve or replace a draft, with one signed tx. Realms under a namespace (nym-…) can't be approved by draft; they self-publish by importing the package.
12. Repo: public, github.com/safwaankira/shingle. Pushes stay under the 4/hour hook. No Claude attribution lines in commits.
13. Card trust levels, shown everywhere as a badge: VERIFIED (the realm itself renders `:agent-card` via the package) > APPROVED (a draft approved by the path's address) > DRAFT (community draft) > UNVERIFIED (auto from `$help&json`).

## Hard rules
- Contest: live on Gno.land testnet (onyx-1) at submission AND on mainnet (gnoland-1) before 18 Dec 01:00 UTC; public repo; README; demo video; short description. No "Gno" prefix in the project name.
- Mainnet package paths are permanent: decide paths once (below) and use `/v0` style suffixes.
- Mainnet gpao approval: `addpkg` parks the package until the oracle typechecks it; deploy `p/` before `r/`; wait for `status: live` (vm/qpkgmeta_json) before deploying dependents. Check https://gpas.gno.land.
- `maketx run` is GovDAO-only on mainnet: every entry point takes primitive args only.
- Realm-authored card text is untrusted input: the gateway and install page escape it; MCP tool descriptions built from it are prefixed "Untrusted realm-provided text:" and length-capped (300 chars per skill description).
- Never sign or broadcast a user's state change. Never store or log user keys.
- Spending caps live in code (model $1 total; service gas 2 GNOT/day; 50 service txs/day).

## Stack / tools
- Gno 0.9 module format (`gnomod.toml`), mainnet v1.9.0, testnet onyx-1. Toolchain on the Mac: `source ~/gnome-tavern/env.sh`; key `tavern` in `~/gnome-tavern/gnokey-home` (address g1ppcdzc7kqr9wwrx38xlqyzcfzykw5c93kmzfe9).
- Package: `gno.land/p/g1ppcdzc7kqr9wwrx38xlqyzcfzykw5c93kmzfe9/shingle/v0`
- Registry/demo realm: `gno.land/r/g1ppcdzc7kqr9wwrx38xlqyzcfzykw5c93kmzfe9/shingle/v0`
- Example realm that imports the package: `gno.land/r/g1ppcdzc7kqr9wwrx38xlqyzcfzykw5c93kmzfe9/shingle/barkeep/v0` (a tiny tavern "menu" realm: read skill `Menu`, write skill `Order(item string)` that just records an order; shows both skill kinds).
- Gateway + worker: Go 1.27 single binary (`gateway/`), stdlib net/http + `github.com/gnolang/gno` gnoclient for reads/tx building; MCP over Streamable HTTP via `github.com/modelcontextprotocol/go-sdk` (check licence); deployed to Fly.io app `shingle-tavern` (region `sin` or `bom`).
- Install page: static HTML/CSS/JS served by the gateway at `/`, no framework, design stack: frontend-design first, ui-deslop pass, Not-boring check.

## Architecture (blueprint)
Parts:
1. `p/.../shingle/v0` (Gno package): `Card`, `Skill` (id, name, description, tags, examples, kind read|write, function, params), `NewCard(...)`, `(*Card).JSON()` emitting an A2A v1.0 AgentCard, `(*Card).Sign()` emitting the gnoweb markdown sign, and `TaskBook` (A2A task lifecycle: 8 TASK_STATE_* values, guarded transitions, Submit/Get/Cancel/List, per-task owner address, AVL storage).
2. `r/.../shingle/v0` (registry + demo service): its own card (VERIFIED); `RequestDraft(cur, realmPath string) uint64` (service key only, per decision 2); `ClaimTask`/`CompleteDraft(cur, id, cardJSON)` (worker address only, set once at init = deployer, changeable only by the deployer; disclosed); `Approve(cur, realmPath string)` and `Replace(cur, realmPath, cardJSON)` (only the g1 address in the realm path); `Render`: `/` sign gallery + stats, `/r/<path>` one sign, `:agent-card` JSON, `/tasks` task board.
3. `r/.../shingle/barkeep/v0` (example adopter): imports the package, renders `:agent-card` → VERIFIED.
4. Gateway (Fly): `GET /` install page; `GET /card/{realmPath...}` JSON card + trust level (resolution order: realm `:agent-card` → approved/draft in registry → auto from `$help&json`); `GET /r/{realmPath...}/.well-known/agent-card.json`; `POST /a2a/{realmPath...}` A2A JSON-RPC (SendMessage, GetTask, CancelTask, ListTasks); `POST /mcp/{realmPath...}` MCP Streamable HTTP endpoint exposing the realm's skills as tools (read → executes via vm/qeval or vm/qrender; write → returns unsigned tx JSON + gnokey command + gnoweb action link); `GET /sign/{realmPath...}.svg` painted sign image; `GET /healthz`. All endpoints public and read-only toward users; the only writes are service-key txs to the registry, rate-limited (decision 2) and per-IP (10 draft requests/hour).
5. Worker (goroutine in the gateway binary): polls registry tasks every 30 s; claims SUBMITTED; reads target realm via vm/qdoc + `$help&json` + source (vm/qfile); asks the model for skill descriptions in a fixed JSON shape; validates (every skill maps to a real exported function, descriptions ≤300 chars, no URLs); completes the task on chain; on any failure marks FAILED with a reason.

Flows:
- Judge: open gateway `/` → paste `gno.land/r/gnoland/wugnot` → card + sign in ~1 s (UNVERIFIED or DRAFT) → "Add to Claude Code" copies `claude mcp add --transport http shingle-wugnot https://<app>/mcp/gno.land/r/gnoland/wugnot`; "Add to Claude Desktop" shows the custom-connector URL with 3 steps.
- Agent read: Claude calls MCP tool `wugnot.BalanceOf(addr)` → gateway runs vm/qeval → returns value.
- Agent write: Claude calls `wugnot.Deposit` → gateway returns unsigned tx + gnokey command + Adena/gnoweb link; the tool text says "A human must sign this"; the refusal is the demo's concrete moment.
- Draft: Claude calls `shingle.draft_card(realm)` → gateway sends `RequestDraft` with the service key → task SUBMITTED → worker WORKING → COMPLETED with draft → card badge becomes DRAFT; author approves with `Approve` → APPROVED.

## Art & tone direction
- Palette: walnut #3B2416, oak #6B4426, gilt #D4A72C, chalkboard #1F2A24, chalk #EDE6D6, ember #C4532B, ink #14100C.
- Type: sign lettering "IM Fell English SC" (OFL), chalk menu "Kalam" (OFL), code "JetBrains Mono" (OFL). Self-host the fonts.
- Signature look: each realm's card as a hanging carved wooden sign (two chains, bevelled edge, gilded title, trust badge as a wax seal: VERIFIED gold, APPROVED green, DRAFT amber, UNVERIFIED grey). Reference: hand-painted pub signs (British pub sign tradition).
- Wow moment: the sign swings in on its chains when a realm path is pasted; write skills on the chalk menu carry a small quill icon meaning "you sign this".
- gnoweb pages: markdown only; use the gateway's `/sign/...svg` as an image if gnoweb allows external images, else an ASCII sign. Worker must verify.

## Acceptance criteria
- [ ] `gno test` passes for the package and both realms, including filetests for every task transition and every refusal (wrong caller approve, worker-only complete, illegal state transition, cap reached).
- [ ] Package card JSON validates against the A2A v1.0 AgentCard required fields (test fixture copied from a2a.proto field list).
- [ ] All three Gno packages live on testnet onyx-1 and mainnet gnoland-1 (status live via vm/qpkgmeta_json), paths as above.
- [ ] Gateway live on Fly with HTTPS; `/card/` answers for wugnot, blog, gov/dao, sys/users, boards2/v0, barkeep and the registry, each with the correct trust level.
- [ ] MCP endpoint works end to end from Claude Code (`claude mcp add --transport http ...`): one read tool returns real mainnet data; one write tool returns an unsigned tx + gnokey command, and nothing is broadcast.
- [ ] A2A JSON-RPC: SendMessage on `draft_card` creates an on-chain task that reaches COMPLETED with a draft visible in gnoweb; GetTask/ListTasks/CancelTask behave per spec.
- [ ] Caps enforced in code with tests: model $1 total, 50 service txs/day, 2 GNOT/day, 10 drafts/IP/hour.
- [ ] Install page: paste → sign in under 1.5 s on cached cards; works on mobile width 375 px; passes ui-deslop and the Not-boring check.
- [ ] Pre-filled history: at least 6 real drafts on mainnet for real realms before filing.
- [ ] README: proof table (claim | screen | file | test | tx), contract paths, privileged keys and what they can do, why a blockchain, credits, 3-step run.
- [ ] Demo video 1.5–3 min, real live run, readable on mute.

## Testing seam
- Gno: `gno test ./...` in the gno module root (unit tests + filetests); this is the highest seam for all on-chain rules.
- Gateway: HTTP-level tests against a local gnodev node (`gnodev` from the gno toolchain) with the three packages loaded; card resolution, MCP tool listing/calls and A2A methods tested through HTTP only.

## Out of scope
- Agents signing anything for users; x402 or paid tasks (T10–T12); agent identity (T7); A2A streaming/push notifications; clients other than Claude Code and Claude Desktop; editing gno-mcp itself.

## Task queue
| ID | Task | Owner | Status | Score |
|----|------|-------|--------|-------|
| T01 | Package p/shingle/v0: Card, Skill, JSON, Sign, TaskBook + tests | Claude Code | queued | |
| T02 | Registry realm r/shingle/v0 + tests | Claude Code | queued | |
| T03 | Example realm barkeep/v0 + tests | Claude Code | queued | |
| R1 | OpenBot Teammate review of T01–T03 code before any deploy (max 3 fix rounds) | Teammate | queued | |
| T04 | Local gnodev deploy script + testnet deploy | Claude Code | queued | |
| T05 | Gateway: card resolution + auto cards + /card + well-known | Claude Code | queued | |
| T06 | Gateway: MCP endpoint (read executes, write returns unsigned tx) | Claude Code | queued | |
| T07 | Gateway: A2A JSON-RPC + worker + caps | Claude Code | queued | |
| T08 | Install page + sign SVG (design stack) | Claude Code | queued | |
| R2 | OpenBot Teammate review of gateway, worker and caps before Fly/mainnet deploy and before the worker runs unattended; Not-boring scores on page screenshots | Teammate | queued | |
| T09 | Fly deploy + mainnet deploy + 6 real drafts | Claude Code | queued | |
| T10 | README, proof table, demo video | Claude + user | queued | |
| R3 | Final OpenBot Teammate review of the finished entry (AI-judge readiness checklist), then entry-check before filing | Teammate + Claude | queued | |

## Progress log
- 2026-12-16 — Idea picked from gallery gaps + gnolang/gno#5661; grilled 3 rounds; spec written.
- 2026-12-16 — T01 round 1 — score 9.0 — 44 unit tests + filetest green, all A2A keys checked, escaping hardened; p/onbloc/json absent on mainnet so hand-written escaper (`Quote`) — next fix: reject empty skill Name (folded into T02).
- 2026-12-16 — T02 round 1 — score 9.0 — registry done: 26 unit tests + 9 filetests, all refusals covered, daily cap boundary tested; open: card name has no length cap (for R1).
- 2026-12-16 — T03 round 1 — score 9.0 — barkeep: 8 tests, menu/orders/goldens; adoption snippet 17 lines.
- 2026-12-16 — R1 started — Teammate reviewing gno/ before any deploy.
- 2026-12-16 — R1 result — trust 6/10 — 4 high (operator could lock out deployer; U+2028/9 escaping; link/image injection via Blockquote; uncapped fields + deposit drain), 7 medium, 3 low; gpao check clean — next: tasks/R1-fix.md, then T04.
- 2026-12-16 — R1-fix round 1 — all 14 reproduced, fixed, tested (125 PASS); Render("") gas 9.3M→1.3M, agent-card 30.7M→0.33M, draft storage 5,013→3,755 B — next: Teammate re-review (round 2).
- 2026-12-16 — R1 round 2 — trust 8/10, no high issues; 3 low leftovers + partials → tasks/R1-fix2.md; draft requests cap lowered to 5/day (≈7.7 KB deposit each).
- 2026-12-16 — T05 round 1 — score 8.5 — stdlib-only gateway, 37 tests (+race), 18 recorded fixtures; mainnet wugnot → UNVERIFIED 9 skills; local VERIFIED/DRAFT/APPROVED all resolve. Notes: registry route is `card/<path after gno.land/r/>`; first mainnet RPC call after start can take ~6 s → warm-up on boot + Fly min 1 machine in T09.
- 2026-12-16 — R1-fix2 + T04 — testnet onyx-1 live: p/shingle/v0 (2.43 GNOT deposit), r/shingle/v0 (7.48), barkeep/v0 (2.59); demo order + manual draft task for wugnot (deployments/onyx-1.json). Mainnet budget ≈ 12.5 GNOT code + ~0.8/draft.
- 2026-12-17 — Mainnet: Fly app name shingle-tavern reserved; p/shingle/v0 live; r/shingle/v0 submitted, waiting for gpao (~1 h each); barkeep next. Mainnet wallet started at 48.9 GNOT.
- 2026-12-17 — T06 round 1 — score 9.0 — MCP endpoint per realm (go-sdk v1.9.1), no signing/broadcast code at all, live `claude -p` on onyx-1 read Barkeep's menu and returned an unsigned Order tx + gnokey command + gnoweb link.
- 2026-12-17 — Mainnet: r/shingle/v0 live (height 2337818); barkeep not yet sent (deploy job ended early) → T07-fix.
- 2026-12-17 — T07 round 1 — score 8.5 — A2A + signer (tm2 direct, 11.5 MB binary, strict 5-func allow-list) + worker + persisted caps; live onyx-1 draft of r/gnoland/blog COMPLETED in 36 s, 11 skills all valid; NEAR AI Cloud gemini-2.5-flash-lite $0.000834; 1.44 GNOT per draft. Fixes: drop Admin/Mod funcs in code, GNOT cap 10/day, stale WORKING recovery, chain error messages.
- 2026-12-17 — R2 (gateway) — Teammate score 5/10: 4 high (signed pre-cap simulation tx w/ 100 GNOT max deposit; draft-slot draining with fake realms; limiter DoS + IPv6 bypass; unlimited GET amplification), 5 medium, 1 low → tasks/R2-fix.md, then T08.
- 2026-12-17 — R2-fix — all 10 reproduced and fixed with tests (26c9126, 0b38822, d747f25). Open: gov/dao draft failed validation (model copies param docs) → drop `doc` from params (T09 pre-step); allow `gno.land` token in drafts.
- 2026-12-17 — T08 round 1 — install page + per-realm painted SVG sign; cached paste→sign 15–27 ms, uncached 0.85–1.9 s; JS+CSS 13.5 KB; Claude Desktop steps from support.claude.com/en/articles/11175166 (Connectors → + Add → Add custom connector). frontend-design skill wasn't installed (rules followed). Teammate R2 round 2 + Not-boring scores pending.
- 2026-12-17 — Mainnet: all three packages live (barkeep at height 2338973, ~55 min approval). Balance 35.89 GNOT. Realm caps 5 drafts/day → launch drafts: 5 today, 6th after UTC rollover.
- 2026-12-17 — R2 round 2 — safety 7/10 (concurrent draft race, healthz poisoning, limiter tail, draft-ip map, supportedInterfaces[1:]); Not-boring FAILED (impact 6, screenshot 6, theme 7, clarity 6: centred template hero, sign below fold, duplicate pill, Kalam on controls) → tasks/R3-polish.md (final round), then T09.
- 2026-12-17 — R3 (final) — safety 8/10 (one medium: stale resolver cache lets a repeat draft skip the 7-day gate → T09 pre-step A); design PASS: impact 8, screenshot 8, theme 9, clarity 8; 3 small polish fixes → T09 pre-step D.

## Open questions for the user
- Mainnet GNOT: ~20 GNOT to g1ppcdzc7kqr9wwrx38xlqyzcfzykw5c93kmzfe9.
- (done 16 Dec) Testnet faucet: 100 GNOT on onyx-1.
