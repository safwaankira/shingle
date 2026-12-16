# Scripts

Both scripts take one argument, the network: `local`, `onyx-1` or `gnoland-1`.

| Network | Chain id | RPC |
| --- | --- | --- |
| local | dev | http://127.0.0.1:26657 (gnodev) |
| onyx-1 | onyx-1 | https://rpc.onyx.testnets.gno.land |
| gnoland-1 | gnoland-1 | https://rpc.gno.land (no `:443` with gnokey) |

Needs `gnokey` (via `~/gnome-tavern/env.sh`), `jq`, `curl` and `base64`.

## deploy.sh

```bash
scripts/deploy.sh onyx-1
```

Deploys in dependency order: `p/.../shingle/v0`, then `r/.../shingle/v0`, then `r/.../shingle/barkeep/v0`. For each package:

1. Skips it if `vm/qpkgmeta_json` already says `live` (safe to re-run). If it says `inert` (submitted, parked), it does not resubmit and goes straight to waiting.
2. `gnokey maketx addpkg ... -simulate only` and prints the gas used.
3. Sends the real `addpkg` with:
   - `-gas-wanted` = simulated gas x 1.3, rounded up
   - `-gas-fee` = gas-wanted x the live price from `auth/gasprice` (1 ugnot per 1000 gas when it can't be read), x 2
   - `-max-deposit` = bytes of every file in the package dir x 100 ugnot x 1.5 (an upper bound; the chain only takes what is stored)
4. Polls `vm/qpkgmeta_json` every 10 s for up to 10 min until `live` (gpao approval); stops on `rejected` and prints the reason.

Signs with key `tavern` in `~/gnome-tavern/gnokey-home` (empty password via `-insecure-password-stdin`).

Writes `deployments/<network>.json`: network, chainId, rpc, packages (path, txHash, height, gasUsed, deposit, status), gitCommit, date. Extra keys already in that file (such as `demo`) are kept.

`gnoland-1` (mainnet) refuses to run if the git tree is dirty, and asks you to type `MAINNET` first.

`local`: gnodev loads the workspace (`gno/gnowork.toml`) itself, so the three packages are already live and `deploy.sh local` is not needed:

```bash
cd gno && gnodev local -add-account g1ppcdzc7kqr9wwrx38xlqyzcfzykw5c93kmzfe9=10000000000000ugnot -no-watch
```

## smoke.sh

```bash
scripts/smoke.sh onyx-1
```

Read-only; sends no transactions. Uses JSON-RPC `abci_query` and checks:

- `vm/qrender` of `""` on the registry and barkeep (sign heading present)
- `vm/qrender` `:agent-card` on both: parses as JSON with every A2A v1.0 required key and the right name
- `vm/qrender` `:tasks` on the registry
- `vm/qeval` `Menu()` on barkeep

Prints a PASS/FAIL table and exits non-zero on any failure.

## Observed cost

onyx-1, 16 Dec 2026, gas price 1 ugnot per 1000 gas (fee sent = 2x that, on gas-wanted):

| Package | Files (bytes) | Gas used | Fee paid | Storage | Deposit locked |
| --- | --- | --- | --- | --- | --- |
| p/shingle/v0 | 54,642 | 72.2 M | 0.19 GNOT | 24,302 B | 2.43 GNOT |
| r/shingle/v0 | 80,558 | 105.3 M | 0.27 GNOT | 74,758 B | 7.48 GNOT |
| r/shingle/barkeep/v0 | 14,859 | 21.7 M | 0.06 GNOT | 25,885 B | 2.59 GNOT |

About 13 GNOT in total, most of it refundable deposit. Calls: `Order` 4.6 M gas; `RequestDraft` 8.2 M, `ClaimTask` 6.9 M, `CompleteDraft` 13.5 M gas (a 2-skill draft adds about 7.7 KB of storage across request and complete).

Onyx, like mainnet, parks every `addpkg` until the gpao approver enables it (seconds to a few minutes; status at https://gpas.latest.testnets.gno.land). Barkeep's storage is 1.74x its file bytes (its init stores the card and the adoption snippet), so the first try with a x1.5 deposit cap was refused by gpao as "not enough gnot for storage"; the cap is now x3, and a parked package whose recorded cap is below that is resubmitted to the same path.
