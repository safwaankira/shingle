# Instructions for worker sessions

Read SPEC.md fully before every task, then read the task brief you were given and the research files it names (in `research/`).

## Always
- Do only what the task brief lists. Do not refactor, rename or "improve" anything outside it.
- Only edit files the brief names. Never touch: `.secrets/`, `research/`, `SPEC.md`, `RUBRIC.md`, `CLAUDE.md`, anything outside `~/gnome-tavern/shingle`.
- Toolchain: run `source ~/gnome-tavern/env.sh` at the start of every shell command that uses go, gno, gnokey or gnodev.
- Gno syntax is mainnet v1.9 / module format `gno = "0.9"`: crossing functions are `func F(cur realm, ...)`, cross-realm calls `F(cross(cur), ...)`, caller is `cur.Previous().Address()`. Never use `std.PrevRealm`, `std.GetOrigCaller`, `crossing()` or `gno.mod` (obsolete). See research/gno-realm-patterns.md.
- Entry points take primitive arguments only (strings, ints, bools).
- Escape all user- or realm-provided text in Render output with `gno.land/p/nt/markdown/sanitize/v0`.
- Run after every change and fix failures before finishing:
  - `cd ~/gnome-tavern/shingle/gno && gno test ./... -v`
  - gateway tasks: `cd ~/gnome-tavern/shingle/gateway && go vet ./... && go test ./...`
- Never deploy to mainnet unless the brief says so. Never sign or broadcast a user's state change.
- Never commit secrets, keys, mnemonics or .env files. Commit small and often with plain messages; never add Co-Authored-By or any "Generated with" footer.
- If anything is ambiguous or a step fails twice: stop, do not guess, and report.

## Project facts
- Repo root: `~/gnome-tavern/shingle` (git, remote github.com/safwaankira/shingle once created)
- Layout:
  - `gno/p/shingle/v0/` package · `gno/r/shingle/v0/` registry realm · `gno/r/shingle/barkeep/v0/` example realm · `gno/gnowork.toml`
  - `gateway/` Go module (gateway + worker + install page in `gateway/web/`)
  - `scripts/` deploy and smoke scripts
  - `research/` notes (read only)
- Key: `tavern` in `~/gnome-tavern/gnokey-home`, address g1ppcdzc7kqr9wwrx38xlqyzcfzykw5c93kmzfe9
- Networks: testnet onyx-1 RPC https://rpc.onyx.testnets.gno.land; mainnet gnoland-1 RPC https://rpc.gno.land (no `:443` with gnokey).

## Report format (end of every task)
TASK: <ID>
STATUS: done | blocked
FILES CHANGED: <paths>
COMMANDS RUN + RESULT: <each>
ACCEPTANCE CHECKS: <each, pass/fail>
NOTES / QUESTIONS: <anything unclear>
