# DoraHacks submission: Shingle (Gnome Tavern)

Mainnet deployment link: https://gno.land/r/g1ppcdzc7kqr9wwrx38xlqyzcfzykw5c93kmzfe9/shingle/v0
Mainnet realm or package path: gno.land/r/g1ppcdzc7kqr9wwrx38xlqyzcfzykw5c93kmzfe9/shingle/v0

## Project name
Shingle

## One-line pitch (≤ 140 chars)
Any Gno realm gets an A2A agent card and one-click "Add to Claude"; agents read it, and every write comes back unsigned for a human.

## Description (≤ 200 words)
Shingle lets any Gno.land realm hang out a sign: a standard A2A v1.0 agent card plus one-click "Add to Claude", so AI agents can find and use it — and every state change still comes back unsigned for a human.

Paste any mainnet realm path at shingle-tavern.fly.dev. Its card appears as a painted tavern sign with a trust seal: VERIFIED, APPROVED, DRAFT or UNVERIFIED. "Add to Claude Code" gives an MCP endpoint for that realm. Read tools query mainnet. Write tools return an unsigned tx, a gnokey command and a gnoweb link, and they never broadcast.

Most mainnet realms ship with empty doc comments, so the registry realm also serves as an A2A service. An agent asks for a card, and the task runs through the 8 A2A states on chain. A worker reads the realm's source, drafts plain descriptions with a model and posts the draft on chain. Only the address in the realm path can approve it. Realms can also publish their own card in 15 lines by importing the package.

On mainnet: 3 packages and 3 drafted cards (wugnot, blog, gov/dao). 133 Gno and 206 Go tests. Spending caps are enforced in code.

## Testnet (onyx-1)
- gnoweb: https://onyx.testnets.gno.land/r/g1ppcdzc7kqr9wwrx38xlqyzcfzykw5c93kmzfe9/shingle/v0
- Realm path: gno.land/r/g1ppcdzc7kqr9wwrx38xlqyzcfzykw5c93kmzfe9/shingle/v0

## All package paths (mainnet and testnet)
- gno.land/p/g1ppcdzc7kqr9wwrx38xlqyzcfzykw5c93kmzfe9/shingle/v0 (package)
- gno.land/r/g1ppcdzc7kqr9wwrx38xlqyzcfzykw5c93kmzfe9/shingle/v0 (registry and A2A demo service)
- gno.land/r/g1ppcdzc7kqr9wwrx38xlqyzcfzykw5c93kmzfe9/shingle/barkeep/v0 (example adopter, VERIFIED)

## Live gateway
https://shingle-tavern.fly.dev (try `/?r=gno.land/r/gnoland/wugnot`)

## New project built during Gnome Tavern?
Yes. Everything in the repo was built during the event, after the tag `event-start` (16 Dec 2026): https://github.com/safwaankira/shingle/compare/event-start...main

## Repository
https://github.com/safwaankira/shingle

## Demo video
`video/shingle-demo.mp4` in the repo (2:02, 1080p, readable on mute). The coordinator adds the hosted link.

## Tags
gno, gnoland, a2a, mcp, ai-agents, claude, agent-card, developer-tools, infrastructure
