# Shingle

Shingle lets any Gno.land realm hang out a sign: a standard A2A v1.0 agent card plus one-click "Add to Claude", so AI agents can find and use it — and every state change still comes back unsigned for a human.

![A Shingle sign: the realm's card painted as a hanging tavern sign](gateway/web/og.png)

Live on gnoland-1: 3 packages, 3 realm cards drafted on chain (wugnot had 0 of 9 functions documented), 133 Gno + 212 Go tests, about $0.001 of model cost per card.

**Live**

| What | Link |
| --- | --- |
| Install page | https://shingle-tavern.fly.dev |
| One realm's sign (wugnot) | https://shingle-tavern.fly.dev/?r=gno.land/r/gnoland/wugnot |
| Registry realm (mainnet gnoweb) | https://gno.land/r/g1ppcdzc7kqr9wwrx38xlqyzcfzykw5c93kmzfe9/shingle/v0 |
| Barkeep example realm (mainnet) | https://gno.land/r/g1ppcdzc7kqr9wwrx38xlqyzcfzykw5c93kmzfe9/shingle/barkeep/v0 |
| A drafted card on chain (wugnot) | https://gno.land/r/g1ppcdzc7kqr9wwrx38xlqyzcfzykw5c93kmzfe9/shingle/v0:r/gnoland/wugnot |
| On-chain task board | https://gno.land/r/g1ppcdzc7kqr9wwrx38xlqyzcfzykw5c93kmzfe9/shingle/v0:tasks |
| Demo video (2:09, 1080p, readable on mute) | [video/shingle-demo.mp4](video/shingle-demo.mp4) |

## Try it in 10 seconds

1. Open https://shingle-tavern.fly.dev and paste a realm path, e.g. `gno.land/r/gnoland/wugnot`.
2. Click **Add to Claude Code**. The page copies:
   ```bash
   claude mcp add --transport http shingle-wugnot https://shingle-tavern.fly.dev/mcp/gno.land/r/gnoland/wugnot
   ```
3. In Claude Code, ask: *"What can this realm do?"* Reads (like `total_supply`) run against mainnet. Writes (like `deposit`) come back as an unsigned tx, a `gnokey` command and a gnoweb link. Nothing is sent.

Claude Desktop: the page shows the same URL with the three "Add custom connector" steps.

## The problem

- Gno's own plan "AI agents x Gno" ([gnolang/gno#5661](https://github.com/gnolang/gno/issues/5661)) lists **T8** (a realm exposes the A2A v1.0 task interface, with its 8 lifecycle states) and **T13** (pre-configured "Add to AI client" install artifacts) as open.
- gno-mcp's ADR [`a2a_serve_mode`](https://github.com/gnoverse/gno-mcp/blob/main/docs/adr/a2a_serve_mode.md) marks A2A serve mode as "accepted, not yet in tree" and expects a community library for the realm side.
- Mainnet realms ship with empty doc comments. [`r/gnoland/wugnot$help`](https://gno.land/r/gnoland/wugnot$help&json) lists 9 functions and every `doc` field is `""`.

## How it works

```mermaid
flowchart TD
  R["Any Gno realm"] -->|"$help&json, source, :agent-card"| G
  P["p/.../shingle/v0<br/>(package)"] -. imported by .-> B["Barkeep realm<br/>renders :agent-card"]
  B --> G
  REG["r/.../shingle/v0<br/>registry: drafts, approvals,<br/>A2A task book"] --> G
  G["Gateway on Fly<br/>/card · /mcp · /a2a · /sign/{realm}.svg"] --> C["Claude Code / Desktop<br/>or any A2A agent"]
  C -->|"draft_card (A2A)"| G
  G -->|"operator key: RequestDraft,<br/>ClaimTask, CompleteDraft"| REG
  C -.->|"write tools return an unsigned tx<br/>a human signs it"| H["Human + wallet / gnokey"]
```

**Trust ladder** (shown as a wax seal on every sign):

| Level | Meaning |
| --- | --- |
| VERIFIED | The realm renders its own `:agent-card` through the package. |
| APPROVED | A community draft that the address in the realm path (`gno.land/r/<g1addr>/...`) approved on chain. |
| DRAFT | A community draft posted by Shingle's worker. Nobody vouches for it. |
| UNVERIFIED | Built on the fly from `$help&json`: function names and types, no descriptions. |

## Proof table

Go paths are relative to `gateway/internal/` and Gno paths to `gno/`. Tx links point at the RPC node's `/tx` endpoint, so you can check them without an explorer.

| Claim | See it | File | Test | Tx / link |
| --- | --- | --- | --- | --- |
| Package emits A2A v1.0 cards with every required field | [`:agent-card`](https://gno.land/r/g1ppcdzc7kqr9wwrx38xlqyzcfzykw5c93kmzfe9/shingle/v0:agent-card) | `p/shingle/v0/card.gno` | `TestJSONHasRequiredA2AKeys` | [deploy](https://rpc.gno.land/tx?hash=0xCE9842CD130C0537093E5E943FD68BF8C9E03D4946FD7336EE3C79B9B303EC3B) |
| Registry refuses an approval from the wrong address | `Approve` from any other key panics | `r/shingle/v0/shingle.gno` | `z_refuse_wrong_approver_filetest` | [deploy](https://rpc.gno.land/tx?hash=0x51133633F2D9DD0DE01F10F179543CFDD96A5ADC2CE83354EA3C94D773B9D9A6) |
| Task lifecycle: 8 A2A states, guarded transitions | [task board](https://gno.land/r/g1ppcdzc7kqr9wwrx38xlqyzcfzykw5c93kmzfe9/shingle/v0:tasks) | `p/shingle/v0/tasks.gno` | `TestAllowedTransitions`, `TestIllegalTransitions` | — |
| Worker drafts real cards: **wugnot** (task 2) | [sign](https://gno.land/r/g1ppcdzc7kqr9wwrx38xlqyzcfzykw5c93kmzfe9/shingle/v0:r/gnoland/wugnot) | `worker/worker.go` | `worker_test.go` | [CompleteDraft](https://rpc.gno.land/tx?hash=0x095A778CB4A9EC28040867A4EFD5BD69E78D81EAC7FFFDA6D21D4499E531CD1B): 9 skills, $0.00054, 1.04 GNOT |
| … **blog** (task 3) | [sign](https://gno.land/r/g1ppcdzc7kqr9wwrx38xlqyzcfzykw5c93kmzfe9/shingle/v0:r/gnoland/blog) | same | same | [CompleteDraft](https://rpc.gno.land/tx?hash=0x79B610428DB46BFE16EE5A566F9B2532BF641BB2F33507EEB2B4CECD2C22984B): 5 skills, $0.00050, 1.30 GNOT |
| … **gov/dao** (task 5) | [sign](https://gno.land/r/g1ppcdzc7kqr9wwrx38xlqyzcfzykw5c93kmzfe9/shingle/v0:r/gov/dao) | same | same | [CompleteDraft](https://rpc.gno.land/tx?hash=0x8BA98A30E535D81A9943415E6049618DBB2F0D99593CD7FE2C37FEB46DEB6419): 21 skills, $0.00165, 1.65 GNOT |
| MCP and A2A writes never broadcast | write tools return `unsignedTx`, `gnokey`, `gnowebLink` | `mcp/tools.go`, `txbuild/` | `TestWriteToolNeverBroadcasts` | `mcp` and `txbuild` don't import the signer¹ |
| One file signs, for 5 registry functions only | — | `signer/signer.go` | `TestRefusesFuncsOutsideAllowList` | only `signer.go` imports secp256k1¹ |
| Caps enforced in code before signing or a model call | see [caps](#privileged-keys) | `caps/caps.go`, `r/shingle/v0` | `TestModelCapBoundary`, `z_daily_cap_filetest` | — |
| Payable writes carry coins (wugnot `Deposit`) | `deposit` takes `send` | `mcp/payable.go` | `TestPayableFuncs` | gnokey `-send '1000000ugnot'` |
| Deposits and gas on mainnet | [drafts log](deployments/gnoland-1-drafts.json) | `deployments/` | — | 4.78 GNOT, 5 tasks (3 done, 2 failed) |

**Where the rules live** (links pin line ranges on `main`):

| Rule | Code |
| --- | --- |
| Card JSON (A2A v1.0 AgentCard, fixed key order) | [`gno/p/shingle/v0/card.gno#L205-L273`](https://github.com/safwaankira/shingle/blob/main/gno/p/shingle/v0/card.gno#L205-L273) |
| Card size caps | [`gno/p/shingle/v0/card.gno#L22-L44`](https://github.com/safwaankira/shingle/blob/main/gno/p/shingle/v0/card.gno#L22-L44) |
| Task transitions (8 states, terminal states have no way out) | [`gno/p/shingle/v0/tasks.gno#L77-L90`](https://github.com/safwaankira/shingle/blob/main/gno/p/shingle/v0/tasks.gno#L77-L90) |
| Approval: only the address in the realm path | [`gno/r/shingle/v0/shingle.gno#L306-L322`](https://github.com/safwaankira/shingle/blob/main/gno/r/shingle/v0/shingle.gno#L306-L322), [`#L354-L364`](https://github.com/safwaankira/shingle/blob/main/gno/r/shingle/v0/shingle.gno#L354-L364) |
| Registry caps (5 drafts and 60 operator writes per UTC day) | [`gno/r/shingle/v0/shingle.gno#L23-L43`](https://github.com/safwaankira/shingle/blob/main/gno/r/shingle/v0/shingle.gno#L23-L43), checked at [`#L212-L214`](https://github.com/safwaankira/shingle/blob/main/gno/r/shingle/v0/shingle.gno#L212-L214) |
| Signer allow-list (5 functions, registry path only) | [`gateway/internal/signer/signer.go#L39-L46`](https://github.com/safwaankira/shingle/blob/main/gateway/internal/signer/signer.go#L39-L46), enforced at [`#L150-L156`](https://github.com/safwaankira/shingle/blob/main/gateway/internal/signer/signer.go#L150-L156) |
| Worker validation of model output against the realm's real functions | [`gateway/internal/worker/worker.go#L572-L662`](https://github.com/safwaankira/shingle/blob/main/gateway/internal/worker/worker.go#L572-L662) |

¹ Check it yourself in `gateway/`: `go list -deps ./internal/mcp ./internal/txbuild | grep signer` prints nothing, and `grep -rl secp256k1 --include='*.go' .` lists only `internal/signer/signer.go`.

**Two failed drafts, stated plainly.** Mainnet tasks 1 (wugnot) and 4 (gov/dao) ended FAILED. The gateway simulates every tx before signing it, and the simulation gas limit was too low for `CompleteDraft` on mainnet: 10M, when wugnot needed about 30M, and then 50M, when gov/dao needed about 74M. The fix raised it to 150M (commits `d236998` and `1324083`). Tasks 2 and 5 then completed for the same realms. The failed tasks are still on the board with their reasons: [task 1 FailTask](https://rpc.gno.land/tx?hash=0x2176CFDBD45B2987F57638628E17A034213A84EB3D463E3A5AF4F2489E4B01E7), [task 4 FailTask](https://rpc.gno.land/tx?hash=0x0E239DEF168742387BF8139771630B9DA07AE1081DEE1A0BE24EC19F6057FEC8).

## Measured numbers

| Measure | Value | Source |
| --- | --- | --- |
| Tests | 133 Gno tests (incl. 19 filetests) + 212 Go tests, all passing | top-level `--- PASS` lines in `gno test ./... -v` and `go test -count=1 ./... -v` (17 Dec) |
| Draft latency, RequestDraft block → CompleteDraft block | 35.3 s (wugnot), 37.3 s (blog), 32.6 s (gov/dao) | block times at the heights in `deployments/gnoland-1-drafts.json` |
| Model cost per completed draft | $0.00054 / $0.00050 / $0.00165 (NEAR AI Cloud, gemini-2.5-flash-lite) | drafts json |
| Model cost, all 5 mainnet tasks including retries | $0.0070 of the $1.00 lifetime cap | drafts json |
| GNOT per completed draft (fees + storage deposit, 3 txs) | 1.04 / 1.30 / 1.65 GNOT | operator balance before and after |
| `/card/gno.land/r/gnoland/wugnot` from the author's laptop, 10 runs | new connection (TCP + TLS): median 1.72 s; reused connection: median 0.69 s | [`scripts/bench.sh`](scripts/bench.sh) → [`docs/bench.txt`](docs/bench.txt) (17 Dec) |
| Registry `Render` gas, empty registry | home page 1,337,414; `:agent-card` 330,720 | golden values in [`z_gas_home_filetest.gno`](gno/r/shingle/v0/z_gas_home_filetest.gno), [`z_gas_card_filetest.gno`](gno/r/shingle/v0/z_gas_card_filetest.gno) |

**Baseline.** Without Shingle, an agent that reads `$help&json` for wugnot gets this, and nothing more:

```
Allowance  Approve  BalanceOf  Deposit  Render  TotalSupply  Transfer  TransferFrom  Withdraw
(every "doc": "")
```

With Shingle, the same agent gets a DRAFT card with 9 described skills, for example:

- `deposit`: "Deposit ugnot to mint an equivalent amount of wugnot. Minimum deposit is 1000 ugnot."
- `approve`: "Approve spender to withdraw from your account up to amount wugnot."

It also gets an MCP tool per skill. `deposit` takes a `send` amount, because the gateway read wugnot's source and saw it calls `OriginSend`.

## What's on chain

| Package | Mainnet (gnoland-1) | Testnet (onyx-1) |
| --- | --- | --- |
| `gno.land/p/g1ppcdzc7kqr9wwrx38xlqyzcfzykw5c93kmzfe9/shingle/v0` | [gnoweb](https://gno.land/p/g1ppcdzc7kqr9wwrx38xlqyzcfzykw5c93kmzfe9/shingle/v0) · [deploy tx](https://rpc.gno.land/tx?hash=0xCE9842CD130C0537093E5E943FD68BF8C9E03D4946FD7336EE3C79B9B303EC3B) (h 2336877) | [gnoweb](https://onyx.testnets.gno.land/p/g1ppcdzc7kqr9wwrx38xlqyzcfzykw5c93kmzfe9/shingle/v0) · [deploy tx](https://rpc.onyx.testnets.gno.land/tx?hash=0x8483D483A08A0975052AE3D0B0F2F30A1B4FF08B166632C323DBE7CA677DFAF7) |
| `gno.land/r/g1ppcdzc7kqr9wwrx38xlqyzcfzykw5c93kmzfe9/shingle/v0` | [gnoweb](https://gno.land/r/g1ppcdzc7kqr9wwrx38xlqyzcfzykw5c93kmzfe9/shingle/v0) · [deploy tx](https://rpc.gno.land/tx?hash=0x51133633F2D9DD0DE01F10F179543CFDD96A5ADC2CE83354EA3C94D773B9D9A6) (h 2337818) | [gnoweb](https://onyx.testnets.gno.land/r/g1ppcdzc7kqr9wwrx38xlqyzcfzykw5c93kmzfe9/shingle/v0) · [deploy tx](https://rpc.onyx.testnets.gno.land/tx?hash=0xA19AB260F5EE959E4E2286CC451635EA63F800CD364F7D89C92287776299E248) |
| `gno.land/r/g1ppcdzc7kqr9wwrx38xlqyzcfzykw5c93kmzfe9/shingle/barkeep/v0` | [gnoweb](https://gno.land/r/g1ppcdzc7kqr9wwrx38xlqyzcfzykw5c93kmzfe9/shingle/barkeep/v0) · [deploy tx](https://rpc.gno.land/tx?hash=0xA9213D948EDCEAF5B98713A80DCE8A3FBEAC9E4297268896FE75B01804ABB886) (h 2338973) | [gnoweb](https://onyx.testnets.gno.land/r/g1ppcdzc7kqr9wwrx38xlqyzcfzykw5c93kmzfe9/shingle/barkeep/v0) · [deploy tx](https://rpc.onyx.testnets.gno.land/tx?hash=0x75BB85152EC3833B29739C3CC647F56BF1599FB4BF56DAD561193A6D9DE88304) |

All are `live` according to `vm/qpkgmeta_json`. Full details are in `deployments/gnoland-1.json` and `deployments/onyx-1.json`.

## Privileged keys

One address holds both roles today: **`g1ppcdzc7kqr9wwrx38xlqyzcfzykw5c93kmzfe9`**.

- **Deployer** (a constant in the realm and immutable). It can do exactly one thing: `SetOperator(addr)`, which hands the operator role to another address.
- **Operator** (rotatable). The gateway's signer can call exactly 5 registry functions: `RequestDraft`, `ClaimTask`, `CompleteDraft`, `FailTask`, `RejectTask`. The allow-list sits in `signer.go`, and the signer also refuses every other package path.

What the operator **cannot** do:

- Move anyone's funds. The registry has no banker code and holds no user coins.
- Approve or replace a card. Only the address in the realm path can do that.
- Sign a user's write. MCP and A2A writes only build unsigned txs.

Caps live in code, and a refused call spends nothing:

| Cap | Where enforced |
| --- | --- |
| 5 `RequestDraft` per UTC day; 60 operator writes per UTC day | the realm itself and the gateway |
| 10 GNOT per UTC day (fees + storage deposit); worst case checked before signing | gateway caps |
| Model spend $1.00 total (persisted on disk) | gateway caps |
| 10 draft requests per IP per hour; 60 MCP or A2A requests per IP per minute | gateway |

Cap tests: `TestDraftsPerDayBoundary`, `TestOperatorTxBoundary`, `TestUgnotBoundaryAndRefund`, `TestModelCapBoundary`, `TestDraftsPerIPHour`, `TestRefusesBeforeCallingWhenWorstCaseExceedsCap` (Go); `z_daily_cap_filetest.gno`, `z_operator_cap_filetest.gno`, `z_refuse_cap_filetest.gno` (Gno).

**Rotating the operator:**

1. The deployer runs `gnokey maketx call -pkgpath gno.land/r/g1ppcdzc7kqr9wwrx38xlqyzcfzykw5c93kmzfe9/shingle/v0 -func SetOperator -args <new g1 address> ...`.
2. Set `SHINGLE_OPERATOR_MNEMONIC` for the new key with `flyctl secrets set`.

If the key doesn't match `Operator()`, the worker refuses to start.

## Why a blockchain

The cards and their approvals live next to the realm. Anyone can check on chain who approved a card. Other realms can import the package and publish their own card with no server.

## Adopt it in your realm

This is the snippet Barkeep shows on its own page:

```go
import "gno.land/p/g1ppcdzc7kqr9wwrx38xlqyzcfzykw5c93kmzfe9/shingle/v0"

var card *shingle.Card

func init() {
	card = shingle.NewCard("Barkeep", "A tiny tavern counter.", "0.1.0",
		"gno.land/r/<you>/barkeep", "gnoland-1", "https://shingle-tavern.fly.dev")
	card.AddSkill(shingle.Skill{ID: "menu", Name: "Menu", Kind: shingle.Read, Function: "Menu",
		Description: "List what the tavern serves."})
	card.AddSkill(shingle.Skill{ID: "order", Name: "Order", Kind: shingle.Write, Function: "Order",
		Description: "Order one item from the menu.",
		Params:      []shingle.Param{{Name: "item", Type: "string"}}})
}

func Render(path string) string {
	if path == "agent-card" {
		return card.JSON()
	}
	return card.Sign("VERIFIED")
}
```

Once your realm renders `:agent-card`, the gateway shows it as VERIFIED.

## Run it yourself

1. Gno tests: `cd gno && gno test ./... -v`
2. Gateway tests: `cd gateway && go vet ./... && go test ./...`
3. Run the gateway: `cd gateway && go run .` serves read-only against mainnet on `:8080`. Set `SHINGLE_RPC`, `SHINGLE_GNOWEB` and `SHINGLE_CHAIN_ID` to point it at another chain. Drafting also needs `SHINGLE_OPERATOR_MNEMONIC`, `SHINGLE_WORKER=1` and a model key (`SHINGLE_NEARAI_KEY` or `SHINGLE_DEEPSEEK_KEY`). To deploy: `flyctl deploy`.

Deploy scripts for the Gno packages are in [`scripts/`](scripts/README.md).

## Security reviews

Three external review rounds (OpenBot Teammate), each followed by fixes with tests:

| Round | Scope | Score | What was fixed |
| --- | --- | --- | --- |
| R1 | Gno package and realms, before any deploy | trust 6 → 8 | The operator could lock out the deployer; U+2028/2029 escaping in JSON; link/image injection in signs; uncapped fields that could drain the deposit. `Render` gas is now pinned by two gas filetests. |
| R2 | Gateway, worker, caps | safety 5 → 7 | A pre-cap simulation tx was signed with a 100 GNOT max deposit; fake realms could drain the draft slots; limiter DoS and an IPv6 bypass; unlimited GET amplification; a concurrent draft race; healthz poisoning. |
| R3 | Finished entry | safety 8; design pass (impact 8, theme 9) | A stale resolver cache let a repeat draft skip the 7-day gate; three small UI fixes. |

## Credits

- [A2A protocol](https://github.com/a2aproject/A2A) (a2aproject, Apache-2.0): agent card and task schema.
- [modelcontextprotocol/go-sdk](https://github.com/modelcontextprotocol/go-sdk) v1.9.1 (MIT / Apache-2.0, mid-relicence): MCP server.
- [gnolang/gno](https://github.com/gnolang/gno): the gateway imports only `tm2` packages (Apache-2.0) for amino, keys and tx types. The realms use `p/nt/avl` and `p/nt/markdown/sanitize` from the chain.
- Fonts: IM Fell English SC, Kalam and JetBrains Mono, all under the SIL OFL (licence files in `gateway/web/fonts/`).
- [NEAR AI Cloud](https://near.ai) for the drafting model, with DeepSeek as the fallback.

**What was built at this event:** everything since the tag `event-start` (16 Dec 2026). See https://github.com/safwaankira/shingle/compare/event-start...main.

## Usage honesty

The operator key made the mainnet draft tasks (1–5) and the testnet demo (Barkeep's first order and the manual wugnot draft task on onyx-1), and the deployment files label them that way. They are demo data, not user activity.

## Licence

Apache-2.0 (see [LICENSE](LICENSE)).
