# Research: "agent cards for realms" on Gno.land (T8 + T13 of gnolang/gno#5661)

Researched 2026-12-16. Primary sources only. Local checkouts: gnolang/gno master d0e6d59 (2026-12-16), gnoverse/gno-mcp 66deade (2026-12-14, v0.13.1), gnoverse/x402 bca6473, a2aproject/A2A bdd9c9e (2026-12-15), all under /home/claude/research-src/ (gno at /home/claude/gnolang/gno).
Live checks were run against https://rpc.gno.land and https://gno.land on 2026-12-16 (chain-id `gnoland-1`).

Evidence limits (read first):
- GitHub issue/PR pages cannot be fetched live (robots.txt blocks WebFetch on /issues?q= and /pulls; raw curl is 403). The only copy of #5661 I could read is WebFetch's stored copy of https://github.com/gnolang/gno/issues/5661 dated 2026-09-27. Status "as of Dec 2026" is therefore INFERRED from code at HEAD, not from the live issue. Re-check the issue by hand before filing.
- That copy shows no assignees and no comment dates; the T-rows have no sub-issue numbers.

---------------------------------------------------------------------------
## 1. Issue #5661 "AI agents x Gno" (source: https://github.com/gnolang/gno/issues/5661, stored copy 2026-09-27)

Goal (paraphrase): usable realms for AI agents via read tools, payments, identity, A2A task interfaces. Explicitly deferred: open-ended agent writes (generic MCP tools broadcasting arbitrary txs).

Use cases
- U3: "Realm-as-a2a-service." and "A realm exposes a typed task interface" (any compatible agent can discover and call it).
- U4: "Realm authors get AI integration by default." and "no MCP server code, no custom integration." (one-click "Add to AI client").

Tasks as of the stored copy (checked = done): T1 MCP read server [x]; T2 dev-side tools [ ]; T3 trust/safety layers [x]; T4 distribution [x]; T5 gno-build skill [x]; T6 gno-review skill [x]; T7 agent identity [ ]; T8 [ ]; T9 session API [x]; T10 x402 [ ]; T11 paywalled reference realm [ ]; T12 A2A-x402 wiring [ ]; T13 [ ].

Exact asks (short quotes from the same page):
- T8: "Realm exposes the a2a v1.0 task interface (8 lifecycle states)". Page text: lifecycle and task history first; payment is Phase 2. T8 is a dependency of T12 (A2A-x402 wiring).
- T13: "Generates pre-configured install artifacts"; the row says the artifact points at `gnomcp --realm <path>`. Depends on T1. Phase 2, open.
- T7: "Phase 1 implements the realm-agent flavor" (realm-agents get chain-verifiable capabilities; address-agents are self-attested and "parked").
- T9: "A session is the on-chain mandate: a bounded delegated grant from master to session key". Done; builds on merged gnolang/gno PRs #5307 (account sessions) and #5614 (follow-up).
- Linked: #5624 (Union bridge, gates bridged USDC); repo decision "separate external repo at gnoverse/gno-mcp" (resolved 2026-05-20); "external a2a-client interop ... out of scope for Phase 1" (resolved 2026-05-21); open PR gnoverse/gno-mcp#62 (indexer URL error messages/docs, mentioned in a comment only).
- Acceptance ideas: none stated as a checklist. The implied acceptance is: a realm answers the 8 a2a v1.0 task states and keeps task history on chain (T8); an artifact generated per realm installs with no custom code (T13).
- Owners: none listed on the page. Comment authors: hazennetworksolutions (runs a Topaz node/indexer and a per-realm "Add to AI client" explorer button plus a gnomcp guide; i.e. a third party has already built a T13-like button), gfanton (maintainer), luisllaver, Ectsang.
- gfanton comment (maintainer stance): a session is a mandate (bounded grant, typed scopes, chain-enforced); "Agent cards stay identity-only"; payment authorization is bound on-chain via master and session addresses.
- Ectsang comment: agent cards alone do not answer whether a caller may spend from a principal's funds; T12 needs an explicit authorization step.

Has anyone started T8/T13? Findings:
- gnoverse/gno-mcp docs/adr/a2a_serve_mode.md (https://github.com/gnoverse/gno-mcp/blob/main/docs/adr/a2a_serve_mode.md): "Status: accepted, not yet in tree. A proof of concept exists on a development branch; its wire shape is not a2a v1.0, and a rewrite onto the official a2a-go SDK is planned before merge." The maintainers have therefore started the BRIDGE side (T8-adjacent) privately; the branch is not visible (branches page blocked).
- Same ADR: "The realm implements the a2a task lifecycle on chain (SubmitTask / GetTaskStatus / CancelTask / AgentCard)"; "Realm authors must implement the task-lifecycle pattern; a community library is the expected path." That sentence is the opening for this project: the community library = the Gno package.
- gnoverse/gno-mcp README Roadmap: "a2a serve mode (agent-to-agent realm bridge)". internal/server/registry.go has `CapA2A // reserved for a2a serve mode; no tools use this capability`.
- gnolang/gno master (my clone): no a2a / agent-card code anywhere in gno.land/, examples/, contribs/ (grep for "agent card|agentcard|a2a" hits only unrelated hex/test data).
- gnoverse org page (stored copy 2026-10-15, 10 of 40 repos shown): no repo about A2A. Web search for "gno.land realm A2A agent card" found nothing Gno-specific.
- gnoweb at master has an "Ask AI" menu (components/ai_links.go) that links to https://mcp.gno.dev; there is NO install-artifact generator and no "Add to AI client" button upstream (grep of gno.land/pkg/gnoweb: only ai_links.go mentions gnomcp). So T13 is unstarted upstream; hazennetworksolutions has a private/third-party button.
- Not verifiable: open PRs/branches on gnolang/gno or gnoverse/* (GitHub pages blocked). Before building, search by hand: github.com/gnolang/gno/pulls?q=a2a, github.com/gnoverse/gno-mcp/branches.

---------------------------------------------------------------------------
## 2. gnoverse/gno-mcp (cloned; https://github.com/gnoverse/gno-mcp)

Licence: Apache-2.0 (LICENSE; README badge). Version 0.13.1 (package.json, gemini-extension.json). Status banner in README: "Work in progress - unaudited and pre-release"; "Writes are confined to dev/testnet - no code path signs on mainnet"; "the session write path will be reworked".

Tools (25; docs/tools.md https://github.com/gnoverse/gno-mcp/blob/main/docs/tools.md)
- Chain reads (no config): `gno_render` (realm, path?; vm/qrender, ~4 KB cap, wrapped in `<untrusted_content>`), `gno_read` (package source: outline / symbols / full), `gno_eval` (path, expr; vm/qeval), `gno_packages` (vm/qpaths), `gno_account`, `gno_status`, `gno_profile_list`.
- Discovery: `gno_connect` (reads `gnoconnect:rpc` / `gnoconnect:chainid` meta-tags from a gnoweb page, internal/gnoweb/discover.go), `gno_profile_add` (in-memory).
- Indexer (only if a profile has `tx-indexer-url`, must be the full GraphQL path e.g. `.../graphql/query`): `gno_history`, `gno_activity`.
- Writes (dev/testnet only): `gno_call` (realm, func, args[], send, simulate, identity, key), `gno_run`, `gno_addpkg`, `gno_cla_*`, `gno_key_*`, `gno_faucet_fund`.
- Sessions: `gno_session_propose` (allow_paths[], allow_run, spend_limit, expires_in, master_address) emits a paste-ready `gnokey maketx session create` command the user signs; `gno_session_revoke`; `gno_auth_status`.
- Reads of realms: vm/qrender, vm/qeval, vm/qfile, vm/qpaths, vm/qdoc, vm/qpkgmeta_json (internal/chain/client.go, real.go); NOT vm/qfuncs. Indexer via GraphQL for history only.
- Session model (docs/adr/session_authorization.md): chain-enforced via gnolang/gno `auth.MsgCreateSession{Creator, SessionKey, ExpiresAt, AllowPaths, SpendLimit, SpendPeriod}` (tm2/pkg/sdk/auth/msgs.go:17). AllowPaths grammar (gno.land/pkg/gnoland/allow_paths.go): `*`, or `vm/exec`, `vm/run`, `bank/send`, `bank/multisend`; only `vm/exec` may carry `:<realm path>` - so a session can be scoped to one realm, NOT to one function. Clamps: testnet max spend 100gnot, 7d, 10 paths. The chain bills the full offered gas fee against the spend limit.
- Safety posture (docs/security.md): keys stay in gnokey; no signing on real-funds chains; every chain-derived byte wrapped in an untrusted-content envelope; every write audit-logged. ADR a2a_serve_mode: "narrowing agent writes to realm-published task interfaces is the structural fix" and "For realms that publish an agent card, gnomcp validates invocations against the card's declared methods and argument schemas - including gno_call against card-having realms" (planned, not shipped).

How it is installed into clients (docs/gnomcp.md https://github.com/gnoverse/gno-mcp/blob/main/docs/gnomcp.md)
- One-liner: `curl -fsSL https://raw.githubusercontent.com/gnoverse/gno-mcp/main/scripts/install.sh | sh` (binary to ~/.local/bin, checksum verified; wires Claude Code, Gemini CLI, Codex).
- Claude Code: `claude plugin marketplace add gnoverse/gno-mcp`; `claude plugin install gnomcp@gnoverse`; `claude mcp add gnomcp --scope user -- ~/.local/bin/gnomcp` (plugin manifest .claude-plugin/{plugin,marketplace}.json).
- Codex: `codex mcp add gnomcp -- ~/.local/bin/gnomcp` (+ .codex-plugin/mcp.json). Gemini: `gemini extensions install https://github.com/gnoverse/gno-mcp`. OpenCode: `{"plugin":["gnomcp@git+https://github.com/gnoverse/gno-mcp.git"]}`. Cursor: plugin flow via .cursor-plugin/plugin.json.
- Generic JSON: `{"mcpServers":{"gnomcp":{"command":"gnomcp","args":[]}}}`; Docker: `{"command":"docker","args":["run","-i","--rm","ghcr.io/gnoverse/gnomcp:latest"]}`.
- No `.mcpb`/`.dxt` bundle and no `npx` command exist in the repo (grep). Transport is stdio only (a2a ADR: "gnomcp speaks MCP over stdio"); no HTTP/remote MCP mode.
- CLI flags in cmd/gnomcp/main.go: only `-config`, `-audit-path`, `-audit-reads`, `-sessions-path`. The `gnomcp --realm <path>` flag named in T13 DOES NOT EXIST yet. Profiles live in ~/.config/gnomcp/profiles.toml; built-ins: `testnet` (onyx-1), `local` (dev), `mainnet` (gnoland-1, read-only).

What a per-realm install artifact could be, given the above (no new gnomcp code needed to start):
- (A) Prompt-style artifact: a copyable text block ("install gnomcp, then read gno.land/r/x/y and use these tools") - works today on every client.
- (B) JSON: gnomcp has no per-realm arg, so the honest artifact is `{"mcpServers":{"gnomcp":{"command":"gnomcp","args":[]}}}` + a `profiles.toml` snippet + a "first message" prompt naming the realm. A `--realm` flag is a gno-mcp change (PR to gnoverse/gno-mcp), not something to assume.
- (C) Deep links: Cursor template `cursor://anysphere.cursor-deeplink/mcp/install?name=$NAME&config=$BASE64_ENCODED_CONFIG` (config = base64 of JSON.stringify of the server entry, then URL-encoded). Source: https://docs.grok.com/build/agents-window/mcp/install-links . Caveat: the canonical https://cursor.com/docs/context/mcp/install-links and docs.cursor.com URLs now 302-redirect to that docs.grok.com page, so confirm the scheme in Cursor itself. VS Code deep link: not documented on the fetched page (https://code.visualstudio.com/docs/copilot/customization/mcp-servers lists only the Command Palette / Customizations editor flow).
- (D) Claude Code one-liner: `claude mcp add [options] <name> -- <command> [args...]` and for remote servers `claude mcp add --transport http <name> <url>`; project file `.mcp.json` with `"type":"http","url":...` (https://code.claude.com/docs/en/mcp). A remote-HTTP A2A/MCP gateway would let (D) be a single URL.
- (E) `.mcpb` (renamed DXT): zip with manifest.json, installed by opening the file in Claude for macOS/Windows (https://github.com/modelcontextprotocol/mcpb; spec https://github.com/modelcontextprotocol/mcpb/blob/main/MANIFEST.md). Page does not say it can be installed from a URL. A static per-realm .mcpb would need a binary server inside; more work than A-D.

---------------------------------------------------------------------------
## 3. A2A protocol v1.0 (normative: https://github.com/a2aproject/A2A/blob/main/specification/a2a.proto ; prose https://a2a-protocol.org/latest/specification/ ; changes https://a2a-protocol.org/latest/whats-new-v1/)

Latest release 1.0.0 (prior 0.3.0, 0.2.6, 0.1.0). The .proto is normative (spec s1.4). Versions go in the `A2A-Version` header (Major.Minor; empty means 0.3; VersionNotSupportedError otherwise).

AgentCard (a2a.proto `message AgentCard`, lines 362-399). REQUIRED in 1.0: `name`, `description`, `supportedInterfaces[]`, `version`, `capabilities`, `defaultInputModes[]`, `defaultOutputModes[]`, `skills[]`. Optional: `provider{organization,url both required}`, `documentationUrl`, `securitySchemes{}` (oneof apiKey / httpAuth / oauth2 / openIdConnect / mtls), `securityRequirements[]`, `signatures[]` (JWS: `protected`, `signature`, optional `header`), `iconUrl`.
- AgentInterface (lines 336-356): `url`, `protocolBinding` ("JSONRPC" | "GRPC" | "HTTP+JSON", open string), `protocolVersion` (e.g. "1.0"), optional `tenant` - all but tenant required. Spec s8.3: first entry is preferred; client must echo `tenant` in every request.
- AgentSkill (436-453): required `id`, `name`, `description`, `tags[]`; optional `examples[]`, `inputModes[]`, `outputModes[]`, `securityRequirements[]`. A skill has NO input/output JSON schema field and no operation binding: it is descriptive ("largely a descriptive concept"). Mapping a skill to a callable realm function must be done by convention (e.g. a `DataPart` carrying `{"skill":"id","args":{...}}` and/or an AgentExtension).
- AgentCapabilities: `streaming`, `pushNotifications`, `extensions[]{uri,description,required,params}`, `extendedAgentCard`. AgentExtension is the sanctioned place to declare Gno-specific data (chain-id, realm path, function schemas).
- Well-known path: `https://{server_domain}/.well-known/agent-card.json` (spec s8.2; IANA template spec s14.3). Other discovery: registries/catalogs and direct configuration (a card can be handed over by URL or content - useful: the install page can hand the card to the client). Media type `application/a2a+json`.
- Sample card in spec s8.5 (https://github.com/a2aproject/A2A/blob/main/docs/specification.md, lines 2144-2220). Minimal valid 1.0 card shape:
  `{"name":..,"description":..,"supportedInterfaces":[{"url":"https://gw.example/a2a","protocolBinding":"JSONRPC","protocolVersion":"1.0"}],"version":"1.0.0","capabilities":{"streaming":false},"defaultInputModes":["application/json","text/plain"],"defaultOutputModes":["application/json","text/markdown"],"skills":[{"id":"..","name":"..","description":"..","tags":[".."]}]}`
- JSON-RPC methods (spec s9.4): `SendMessage`, `SendStreamingMessage`, `GetTask`, `ListTasks` (new, cursor paging), `CancelTask`, `SubscribeToTask`, `GetExtendedAgentCard`, plus push-config methods. Request: `{"jsonrpc":"2.0","id":1,"method":"SendMessage","params":{SendMessageRequest}}`; `SendMessageRequest{tenant?, message{messageId, role:ROLE_USER, parts[]}, configuration{acceptedOutputModes, historyLength, returnImmediately, taskPushNotificationConfig}, metadata}`; result is `{task}` or `{message}`.
- Task: `{id, contextId, status{state,message,timestamp}, artifacts[], history[], metadata}`. TaskState (8 + unspecified): TASK_STATE_SUBMITTED, WORKING, COMPLETED, FAILED, CANCELED, INPUT_REQUIRED, REJECTED, AUTH_REQUIRED. THIS is the "8 lifecycle states" of T8. Terminal: COMPLETED/FAILED/CANCELED/REJECTED; interrupted: INPUT_REQUIRED/AUTH_REQUIRED. Part is one-of `text | raw | url | data` plus `mediaType`, `filename`, `metadata` (no `kind`).
- v1.0 vs 0.3 breaking changes (whats-new-v1): methods `message/send`->`SendMessage`, `tasks/get`->`GetTask`, `tasks/cancel`->`CancelTask`, `agent/getAuthenticatedExtendedCard`->`GetExtendedAgentCard`; card `url`+`preferredTransport`+`additionalInterfaces`+top-level `protocolVersion` -> `supportedInterfaces[]` (each with its own protocolVersion); `supportsAuthenticatedExtendedCard` -> `capabilities.extendedAgentCard`; enums kebab-case -> `TASK_STATE_*`, `ROLE_USER/ROLE_AGENT`; TextPart/FilePart/DataPart merged into `Part`, `kind` removed; timestamps ISO-8601 UTC ms; errors use google.rpc.Status. Well-known path unchanged (`agent-card.json`; 0.2.x used `agent.json`). To be tolerant, a gateway could emit both 1.0 and a 0.3-shaped card, but the gno-mcp ADR targets 1.0 via the official a2a-go SDK.

---------------------------------------------------------------------------
## 4. How a realm exposes a card on chain (verified live and in the gno source)

Facts verified:
- Realms cannot serve HTTP, so nothing on chain can satisfy `/.well-known/agent-card.json` or a JSON-RPC endpoint by itself. gnoweb has no `/.well-known/` route (grep gno.land/pkg/gnoweb); its operator aliases map static markdown/realm paths, not JSON, and realm content is deliberately kept out of metadata paths (alias_static.go comment: "a realm is permissionless, and metadata it could set without displaying it is the abuse #3910 warned about").
- vm/qfuncs EXISTS (handler.go:98). `abci_query` path `vm/qfuncs`, data = realm path, base64 in JSON-RPC. Live call on gno.land/r/gnoland/blog returned JSON array: `[{"FuncName":"AdminSetAdminAddr","Params":[{"Name":".arg_0","Type":"interface {.seal func(); ...realm...}","Value":""},{"Name":"addr","Type":"string","Value":""}],"Results":null},...]`. It is raw (the realm param shows as a huge interface type, address shows as `string`) - no docs.
- vm/qdoc EXISTS and returns rich JSON (package_path, package_doc, imports, funcs with docs, files/lines). gnoweb wraps it: `GET https://gno.land/r/<realm>$help&json` returns `{"pkg_path","chain_id":"gnoland-1","remote":"https://rpc.gno.land","functions":[{"type","name","crossing":bool,"signature","doc","params":[{"name","type","doc"}],"results","file","line"}]}` with `Content-Type: application/json` (handler_http.go ServeHelpJSON ~l.1210; callableFuncs filters to exported non-method funcs and drops the leading `realm` param). `crossing:true` = first param is `realm` (state-changing entry point); `crossing:false` = readable via qeval. Verified live on r/gnoland/blog (15 funcs: 5 crossing writes like AddComment(postSlug, comment), Render, PostExists...) and r/gnoland/wugnot (Allowance, BalanceOf, TotalSupply, Render read-only; Approve, Deposit, Transfer, TransferFrom, Withdraw crossing). Function `doc` fields are EMPTY for these realms (blog, wugnot): auto-derivation gives names/types but no descriptions unless authors write doc comments.
- vm/qeval returns a Go-style string `(0 int64)`; vm/qeval_json exists but returns typed amino JSON (`{"results":[{"T":{"@type":"/gno.PrimitiveType","value":"1024"},"N":"Hny9sekFAAA="}]}` for an int64): awkward for consumers. vm/qrender returns the raw string; gnoweb honours `Accept: text/markdown` (negotiate.go) and returned `content-type: text/markdown` for gno.land/r/gnoland/wugnot:. So a JSON card returned from `Render(":agent-card")` would be served as text/markdown through gnoweb but is cleanly retrievable as raw bytes via `vm/qrender`.
- gnoweb already exposes agent-oriented views: `$help&json`, `$state&json`, `$download` (whole package as text), `$source`. Its Ask-AI prompts tell assistants to read `$help&json` for "the chain ID and RPC to use" (components/ai_links.go).

Options compared
- (a) Render path `:agent-card` returning JSON: zero new VM features, realm-author controlled, one qrender read (cheap, bounded). Con: author must hand-write JSON, can drift from real functions, and realm-authored text is untrusted prompt-injection surface (gno-mcp wraps every realm byte in `<untrusted_content>`).
- (b) qeval of an exported function (`AgentCard() string`): equivalent; output comes back Go-quoted, needs unquoting; qeval_json is worse. Prefer (a) for the card, (b) for typed reads.
- (c) Stateless gateway (the only way to satisfy A2A transport): serves `/.well-known/agent-card.json` for realm X by (1) vm/qrender `X:agent-card` if present, else (2) synthesising from `$help&json` / vm/qdoc; serves JSON-RPC `SendMessage`/`GetTask`/`ListTasks`/`CancelTask` by mapping skill -> read: vm/qrender|qeval, write: build an UNSIGNED MsgCall and return it as an INPUT_REQUIRED/AUTH_REQUIRED task with a gnokey command, gnoweb action link, or Adena payload for a human to sign. gnoweb's help view already generates the gnokey command and `$help` action links for a function (GetHelpView), so the link format is reusable. This matches the maintainers' "realm as source of truth, gnomcp is a thin bridge" ADR and their no-daemon preference (a per-realm foreground process or a serverless function).
- Task state on chain (T8 proper): a small Gno package (`p/.../a2a`) with an AVL/bptree of tasks, the 8 states as constants, `Submit(cur realm, skill, argsJSON) taskID`, `Status(id)`, `Cancel(cur realm, id)`, and `AgentCard(...)` helpers; ADR names these exact entry points (SubmitTask / GetTaskStatus / CancelTask / AgentCard). Every submission is a chain write with gas; fine for bounded typed work, not chatter (ADR consequence).

Auto-deriving a card: feasible and verified for structure. Mapping: realm path -> card `name`/`id`; package doc -> `description`; each exported function -> one AgentSkill (`id`=func name, `name`, `description`=doc comment, `tags`=["read"|"write", realm path], `examples` synthesised from signature); param schema -> carried in an AgentExtension or in `skill.description` because AgentSkill has no schema field; `crossing` decides read vs write and drives `securityRequirements`/AUTH_REQUIRED. Caveats: doc comments mostly empty on mainnet; `address`/`realm` types appear differently in qfuncs vs qdoc; unsafe functions (Admin*, Mod*) should be filtered by an author allow-list, not just derived. Fully derived cards are untrusted metadata (author did not opt in), so the opt-in `:agent-card` path should take precedence and be what the "install page" labels as realm-authored.

---------------------------------------------------------------------------
## 5. Identity (T7) and the safety stance

- T7 is open; Phase 1 = realm-agents with chain-verifiable capabilities; address-agents (self-attested) are parked (issue page). gfanton: "Agent cards stay identity-only", spending is authorised by sessions on chain. No identity code exists in gnolang/gno master (grep).
- Allowed today: reads on any chain including mainnet (qrender, qeval, qfile, qdoc, qpaths) and, on testnet/dev only, agent-key or session-signed writes inside AllowPaths/SpendLimit. Mainnet: "no code path signs" (README Security).
- Stance: open-ended agent write tools deferred for security (issue page: "open-ended agent writes ... deferred"); typed task interfaces are "the intended default agent-write path" (a2a ADR); card validation narrows `gno_call` for card-having realms (planned). Prepared transactions that need a human signature (gnokey command, session proposal command) are the accepted pattern: `gno_session_propose` only emits a command; user signs with own gnokey.
- Residual risk the maintainers document: prompt injection through realm-controlled strings (T3 "documented residual injection risk"; every realm byte enveloped as untrusted). A card is realm-controlled text, so the gateway/installer must sanitise and must never auto-execute.

---------------------------------------------------------------------------
## 6. Demo targets on mainnet gnoland-1 (verified 2026-12-16 via `$help&json` and/or vm/qrender)

Chain is young: vm/qpaths `gno.land/r/gnoland/` lists only blog, boards2/v0, coins, wugnot. gno.land/r/gnoland/home and gno.land/r/gnoland/users/v1 return package-not-found on mainnet (do not use).
- gno.land/r/gnoland/wugnot - best demo: 9 funcs, clean typed read/write split. Reads: BalanceOf(owner address) int64, Allowance, TotalSupply, Render; writes: Deposit, Withdraw(amount), Transfer(to,amount), Approve, TransferFrom. Render shows "wrapped GNOT ($wugnot) ... Total supply 6501267504158, Known accounts 243". Money-moving, so ideal for the "prepared tx needs human signature" story.
- gno.land/r/gnoland/boards2/v0 - 51 funcs (31 crossing); Render works ("# Boards ... Currently there are no boards"); CreateBoard/CreateThread/CreateReply good social skills; empty state, so avoid claiming live content.
- gno.land/r/gnoland/blog - 15 funcs, Render lists three real posts (e.g. "Gno.land Mainnet Upgraded to v1.7.0", 30 Oct 2026); AddComment is the single safe write; Admin*/Mod* functions must be hidden by the card.
- gno.land/r/gov/dao - governance (21 funcs; VoteOnProposal etc.); good read skill ("what is being voted").
- gno.land/r/sys/users - name registry (ResolveAddress, IsNameTaken, RegisterUser); good read-only skill pair. gno.land/r/sys/names small; gno.land/r/demo/profile (Get/SetStringField, 7 funcs) and gno.land/r/demo/defi/grc20factory (17 funcs, incl. Faucet) exist and are small enough for a one-slide demo; gnoland/coins has only Render.
- Verify commands (reproducible):
  `curl -s 'https://gno.land/r/gnoland/wugnot$help&json'`
  `D=$(printf '%s' 'gno.land/r/gnoland/wugnot' | base64 -w0); curl -s https://rpc.gno.land -H 'content-type: application/json' -d "{\"jsonrpc\":\"2.0\",\"id\":1,\"method\":\"abci_query\",\"params\":{\"path\":\"vm/qfuncs\",\"data\":\"$D\"}}"`
  `curl -s -H 'Accept: text/markdown' 'https://gno.land/r/gnoland/wugnot:'`

---------------------------------------------------------------------------
## Design implications (for the build)

1. Ship three pieces: (i) a Gno package `p/<ns>/a2acard` (builders for AgentCard JSON + 8-state task store + `Render(":agent-card")` helper), (ii) a stateless gateway (Go or TS, a2a-go SDK per the ADR) that turns any realm into a spec-valid v1.0 card at `/.well-known/agent-card.json` (opt-in card first, `$help&json` derivation as fallback) and JSON-RPC `SendMessage/GetTask/CancelTask/ListTasks`, (iii) an install page per realm that emits artifacts A-D from section 2.
2. Make writes human-signed: gateway returns INPUT_REQUIRED/AUTH_REQUIRED with a gnokey command/gnoweb link; reads execute directly. This fits the maintainers' stance and mainnet's no-signing rule.
3. Use `$help&json` as the schema source (already live, stable JSON) rather than inventing a new introspection format; propose it upstream as a `$agent-card` gnoweb view (T13 upstream hook) once the package exists.
4. Demo on wugnot (+ blog, boards2), mainnet reads, testnet (onyx-1) for the write path.
5. Avoid duplicating the closed gno-mcp work: build the card format and the realm library; offer the gateway as a bridge consumable by `gnomcp a2a --serve` later.

---------------------------------------------------------------------------
## Summary (12 lines)
1. #5661 T8 ("realm exposes a2a v1.0 task interface, 8 lifecycle states") and T13 ("generates pre-configured install artifacts ... gnomcp --realm") are open, with no owners or sub-issues visible; my only copy of the issue is dated 2026-09-27.
2. Nobody has shipped either: gno master has no a2a code; gno-mcp ADR says a2a serve mode is "accepted, not yet in tree" and asks for "a community library" for realm authors.
3. gnoweb already offers `$help&json` (callable functions with params, docs, `crossing` flag), `$download`, and an Ask-AI menu linking to mcp.gno.dev; no install-artifact generator exists.
4. gno-mcp: 25 tools, Apache-2.0, stdio only, installed via curl|sh, claude plugin/mcp add, gemini/codex/opencode/cursor plugins; no .mcpb/npx; the `--realm` flag does not exist.
5. Sessions (T9) scope by `vm/exec:<realm>` + spend limit, per realm not per function; writes only on dev/testnet, mainnet is read-only.
6. A2A v1.0 card required fields: name, description, supportedInterfaces[], version, capabilities, defaultInput/OutputModes, skills[] (id,name,description,tags); `url`/`protocolVersion`/`preferredTransport` of 0.3 are gone.
7. Methods are SendMessage/GetTask/CancelTask/ListTasks; TaskState has 8 values (TASK_STATE_*); well-known path `/.well-known/agent-card.json`.
8. AgentSkill has no input schema, so function signatures must travel via description or an AgentExtension.
9. vm/qfuncs exists (raw, no docs); vm/qdoc and gnoweb `$help&json` give docs-rich JSON; qeval_json is awkward; qrender returns raw strings (best for a `:agent-card` JSON path).
10. Minimal off-chain piece: a stateless HTTPS gateway for the well-known URL + JSON-RPC, because realms and gnoweb cannot serve `/.well-known/`.
11. Best mainnet demos (verified live): r/gnoland/wugnot, r/gnoland/blog, r/gnoland/boards2/v0; r/gnoland/home and users/v1 do not exist on gnoland-1.
12. Most important design constraint: agents must never sign or broadcast autonomously on mainnet; every write is a typed, card-declared skill that returns an unsigned tx/gnokey command for a human, and all realm-authored card text is untrusted input.
