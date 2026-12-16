# Gno realm patterns for the Gnome Tavern build (as of 2026-12-16)

Sources: gnolang/gno `master` @ d0e6d59 (16 Dec 2026, "fixes from v1.9.0"), cloned and read locally; docs.gno.land pages are the rendered `docs/` folder of that repo. Live checks against https://rpc.gno.land (gnoland-1) done by curl.
Base for repo links: `B = https://github.com/gnolang/gno/blob/master/`. Links below are written out in full.

## 0. Version reality check (read first)

- Mainnet `gnoland-1` now runs **v1.9.0** (halt 2026-12-15 09:16Z), not 1.8.x. Source: https://github.com/gnolang/gno/blob/chain/mainnet/misc/deployments/mainnet.gno.land/UPGRADES.md
- Testnet is Onyx `onyx-1`, tracks mainnet code, has faucet; `https://rpc.latest.testnets.gno.land:443` always points at the current testnet. Mainnet has no faucet, transfers locked. Source: https://github.com/gnolang/gno/blob/master/docs/resources/gnoland-networks.md
- The `unsafe` API and `cur realm` syntax below exist at tags v1.8.1, v1.9.0 and master (checked raw files: https://raw.githubusercontent.com/gnolang/gno/v1.9.0/gnovm/stdlibs/chain/runtime/unsafe/unsafe.gno).
- Language target is Go 1.17 plus `any`: NO generics, no `min/max/clear`, no goroutines/channels/select, no dot-imports. Source: https://github.com/gnolang/gno/blob/master/docs/resources/go-gno-compatibility.md
- Many old tutorials (std.PrevRealm, std.GetOrigCaller, `crossing()`, `gno.mod`) are obsolete. Trust only the files linked here.

## 1. Realm basics

### Layout and gnomod.toml
- A realm is a directory of `.gno` files + `gnomod.toml`. Package name in source must equal the last path element (`gno.land/r/demo/counter` -> `package counter`); last element must match `[a-z][a-z0-9_]+` (min 2 chars), max path length 256. Source: https://github.com/gnolang/gno/blob/master/docs/resources/gno-packages.md
- Minimal `gnomod.toml` (only `gno = "0.9"` is supported). Source: https://github.com/gnolang/gno/blob/master/examples/gno.land/r/demo/counter/gnomod.toml
```toml
module = "gno.land/r/<g1addr-or-name>/tavern"
gno = "0.9"
```
- Optional keys: `draft`, `private` (re-uploadable, unimportable), `ignore`; `[addpkg]` is filled by the chain; `replace` blocks deploy. Create with `gno mod init <pkgpath>`. Workspace: an empty `gnowork.toml` at repo root lets `gno test`/`gno lint` resolve local `p/` deps. Source: https://github.com/gnolang/gno/blob/master/docs/resources/configuring-gno-projects.md
- Types of packages: `/p/` pure (no state, cannot import `/r/`), `/r/` realm, `/e/` ephemeral (MsgRun). Source: https://github.com/gnolang/gno/blob/master/docs/resources/gno-packages.md
- Versioned paths are the convention for libs (`gno.land/p/nt/avl/v0` -> `package avl`). Source: same page.

### State
- Package-level globals of a realm are persisted automatically between txs; `init(cur realm)` runs once at deploy. Sources: https://github.com/gnolang/gno/blob/master/docs/resources/realms.md , https://github.com/gnolang/gno/blob/master/docs/resources/effective-gno.md (section "Understand the importance of init()"), real init: https://github.com/gnolang/gno/blob/master/examples/gno.land/r/gnoland/wugnot/wugnot.gno
- Canonical minimal realm (note `_ realm` first param = crossing function; `Render` has fixed signature):
```go
package counter
import "strconv"
var counter int
func Increment(_ realm) int { counter++; return counter }
func Render(_ string) string { return strconv.Itoa(counter) }
```
  Source: https://github.com/gnolang/gno/blob/master/examples/gno.land/r/demo/counter/counter.gno
- Use `avl.Tree` for anything that grows (maps rewrite the whole object per write; map wins only under ~250 entries). Source: https://github.com/gnolang/gno/blob/master/docs/resources/effective-gno.md (section "Prefer avl.Tree over map")
- Realm values (`cur`, `cur.Previous()`) cannot be stored in state (panic "cannot persist realm value"); store `.Address()`/`.PkgPath()` strings. Source: https://github.com/gnolang/gno/blob/master/docs/resources/gno-interrealm-v2.md (section 5.3)

### Crossing functions (interrealm v2)
- Exported entry points a user can `maketx call` MUST be crossing: first param `cur realm` (or `_ realm`). `-func` on a non-crossing function is rejected; read those via `vm/qeval`. Source: https://github.com/gnolang/gno/blob/master/docs/resources/gnokey.md (section Call)
- Call shapes: `Other(cross(cur), args)` into another realm; `Foo(cur, args)` same-realm non-crossing call. `cur` is a first-param-only contextual keyword. Source: https://github.com/gnolang/gno/blob/master/docs/resources/gno-interrealm-v2.md (section 5.1) and https://github.com/gnolang/gno/blob/master/docs/resources/go-gno-compatibility.md
- Crossing methods / helpers taking "token-style" `(_ int, rlm realm)` and asserting `rlm.IsCurrent()`; call as `o.TransferOwnership(0, cur, newOwner)`. Source: https://github.com/gnolang/gno/blob/master/examples/gno.land/p/nt/ownable/v0/ownable.gno
- Only crossing funcs are legal as tx entry points; `/p/` packages cannot declare them. Source: gno-interrealm-v2.md section 5 (link above).
- Functions with struct/non-byte-slice args cannot be called via MsgCall; only primitives (and `[]byte` base64). MsgRun is restricted on mainnet (see 5), so keep entry-point args to string/int/bool/address. Sources: https://github.com/gnolang/gno/blob/master/examples/gno.land/r/docs/complexargs/complexargs.gno , https://github.com/gnolang/gno/blob/master/misc/deployments/mainnet.gno.land/README.md ("Inert packages" bullet: `run_submitters` limited to GovDAO T1 members)

### Caller identity (use `cur`, not the old std API)
```go
caller := cur.Previous().Address()          // who called me (EOA or realm)
cur.Previous().IsUserCall()                 // true only for direct maketx call EOA
self := cur.Address(); path := cur.PkgPath()
```
- `realm` methods: Address, PkgPath, Previous, IsCurrent, IsCode, IsUser, IsUserCall, IsUserRun, IsEphemeral, Sub. Source: https://github.com/gnolang/gno/blob/master/docs/resources/gno-interrealm-v2.md (section 5.2)
- Real admin-check example: https://github.com/gnolang/gno/blob/master/examples/gno.land/r/docs/security_patterns/security_patterns.gno (`cur.Previous().Address() != admin` -> panic).
- Stack-walking fallbacks live in `chain/runtime/unsafe`: `unsafe.PreviousRealm()`, `unsafe.CurrentRealm()`, `unsafe.OriginCaller()`, `unsafe.OriginSend()`. Docs say prefer `cur`; `OriginCaller` is tx.origin (phishable). Source: https://github.com/gnolang/gno/blob/master/gnovm/stdlibs/chain/runtime/unsafe/unsafe.gno and https://github.com/gnolang/gno/blob/master/docs/resources/gno-security-guide.md (sections 5.6, 5.8, 5.9)
- Imports: `"chain"`, `"chain/banker"`, `"chain/runtime"` (ChainHeight, ChainID, AssertOriginCall), `"chain/runtime/unsafe"`. Source: https://github.com/gnolang/gno/blob/master/docs/resources/gno-stdlibs.md

### Receiving and sending GNOT
- Player pays by `-send 1000000ugnot` on `maketx call`. Read it with `unsafe.OriginSend().AmountOf("ugnot")`. The tx FAILS with `UnobservedSendError` if coins were sent but the function never read them. Sources: https://github.com/gnolang/gno/blob/master/docs/resources/gnokey.md , https://github.com/gnolang/gno/blob/master/gno.land/pkg/sdk/vm/errors.go
- Safe payment guard = pair `IsUserCall()` + amount check (NOT `IsUser()`, which lets MsgRun ephemerals consume the envelope). Source: https://github.com/gnolang/gno/blob/master/docs/resources/effective-gno.md (section "Verifying inbound Coin payments"); real code: https://github.com/gnolang/gno/blob/master/examples/gno.land/r/gnoland/wugnot/wugnot.gno (Deposit uses `runtime.AssertOriginCall()` + `unsafe.OriginSend()`).
```go
func Join(cur realm) {
	if !cur.Previous().IsUserCall() { panic("direct call only") }
	paid := unsafe.OriginSend().AmountOf("ugnot")
	if paid != entryFee { panic("wrong entry fee") }
	// record cur.Previous().Address() in state
}
```
- Payout: `b := banker.NewBanker(banker.BankerTypeRealmSend, cur); b.SendCoins(cur.Address(), winner, chain.Coins{{"ugnot", amt}})`. `from` must be the realm's own address (no transferFrom/pull payments). Sources: https://github.com/gnolang/gno/blob/master/examples/gno.land/r/demo/disperse/disperse.gno , https://github.com/gnolang/gno/blob/master/docs/resources/effective-gno.md
- Read-only balances: `banker.NewReadonlyBanker().GetCoins(addr)`. Source: https://github.com/gnolang/gno/blob/master/docs/resources/gno-stdlibs.md
- Pull-style payouts (record `owed[addr]`, let the user `Claim`) avoid failing mid-loop; design suggestion, not from the repo.

### Panic / validation
- In Gno `panic` is the normal error path: it aborts the tx and rolls back all state. Returning `error` does NOT roll back. Source: https://github.com/gnolang/gno/blob/master/docs/resources/effective-gno.md (section "Embrace panic")
- Validate addresses with `addr.IsValid()` (see security_patterns link above); bound loops and string lengths.
- A panic crossing a realm boundary cannot be caught by `defer/recover` (tx aborts); `revive(fn)` exists only in test mode. Source: https://github.com/gnolang/gno/blob/master/docs/resources/gno-interrealm-v2.md (section 9)
- Emit events for off-chain indexing: `chain.Emit("Joined", "player", addr.String())`. Source: https://github.com/gnolang/gno/blob/master/gnovm/stdlibs/chain/emit_event.gno

## 2. Render(path) and gnoweb markdown

- `func Render(path string) string`; gnoweb calls `vm/qrender` and renders markdown. `/r/x/y` -> Render(""), `/r/x/y:foo/bar?k=v` -> Render("foo/bar?k=v"). Sources: https://github.com/gnolang/gno/blob/master/docs/users/explore-with-gnoweb.md , https://github.com/gnolang/gno/blob/master/docs/resources/gnokey.md (section vm/qrender: "`<pkgpath>:<renderpath>`, colon required")
- Router `gno.land/p/nt/mux/v0` (live on mainnet, verified by `vm/qpkgmeta_json`): build once in `init`, then `return router.Render(path)`. Handlers get `*mux.ResponseWriter` and `*mux.Request` with `req.GetVar("name")`, `req.Query.Get("k")`, wildcard `*`. Source: https://github.com/gnolang/gno/blob/master/examples/gno.land/r/docs/routing/routing.gno and https://github.com/gnolang/gno/blob/master/examples/gno.land/p/nt/mux/v0/request.gno
```go
router = mux.NewRouter()
router.HandleFunc("", home)
router.HandleFunc("table/{id}", tableHandler)   // /r/.../tavern:table/7?tab=log
router.HandleFunc("player/{addr}", playerHandler)
```
- ALWAYS sanitize user text before returning it: `gno.land/p/nt/markdown/sanitize/v0` -> `sanitize.InlineText`, `Block`, `TableCell`, `URL`, `InlineCode`, `UserName`. Source: https://github.com/gnolang/gno/blob/master/docs/resources/gno-security-guide.md (section 5.10) and https://github.com/gnolang/gno/blob/master/examples/gno.land/p/nt/markdown/sanitize/v0/sanitize.gno
- Gno-flavored markdown extras (all demoed in one realm): tables, task lists, footnotes, alerts `> [!NOTE]`, `<gno-columns>` + `<gno-columns-sep />`, `<gno-frame>`, `<gno-form>` with `<gno-input name= type= placeholder= required=>`, `<gno-textarea>`, `<gno-select>`. Source: https://github.com/gnolang/gno/blob/master/examples/gno.land/r/docs/markdown/markdown.gno
- Images load only from gnoweb assets, `data:` SVG, ipfs gateway, imgur, github/githubusercontent. Source: https://github.com/gnolang/gno/blob/master/docs/users/explore-with-gnoweb.md
- Clickable calls:
  - `<gno-form exec="Join">` with `<gno-input name=...>`; input `name`s must match function param names in order. The page's own doc says this is the idiomatic wallet form. Source: https://github.com/gnolang/gno/blob/master/examples/gno.land/r/docs/buttons/buttons.gno
  - Link-only: `txlink.Call("Join", "table", "7")` -> `/r/.../tavern$help&func=Join&table=7`; builder `txlink.NewLink("Join").AddArgs("k","v").SetSend("1000000ugnot").URL()`; empty value = user fills in wallet. Package `gno.land/p/moul/txlink/v0` (live on mainnet). Source: https://github.com/gnolang/gno/blob/master/examples/gno.land/r/docs/txlink/txlink.gno and https://github.com/gnolang/gno/blob/master/examples/gno.land/p/moul/txlink/v0/txlink.gno
  - `$help&func=Foo&arg=val` links are the GnoConnect standard that Adena understands (needs `gnoconnect:*` meta tags on non-gnoweb sites). Source: https://github.com/gnolang/gno/blob/master/docs/resources/gnoconnect.md
- Markdown builders: `gno.land/p/moul/md/v0` (Bold, H1-H6, BulletList, OrderedList, Link, Image, Blockquote, CodeBlock, CollapsibleSection, Columns, EscapeText) and `gno.land/p/moul/mdtable/v0` (`mdtable.Table{Headers: ...}.Append(row)`, `.String()`). Both live on mainnet. Sources: https://github.com/gnolang/gno/blob/master/examples/gno.land/p/moul/md/v0/md.gno , https://github.com/gnolang/gno/blob/master/examples/gno.land/p/moul/mdtable/v0/mdtable.gno
- Formatting: `gno.land/p/nt/ufmt/v0` (`ufmt.Sprintf`, `Errorf`); `fmt` is not available in realm code (only in tests/filetests). Source: https://github.com/gnolang/gno/blob/master/examples/gno.land/p/nt/ufmt/v0/ufmt.gno ; stdlib list: https://github.com/gnolang/gno/tree/master/gnovm/stdlibs

### Package catalogue (all under https://github.com/gnolang/gno/tree/master/examples/gno.land/p)
| Need | Package | Notes |
|---|---|---|
| AVL tree | `p/nt/avl/v0` | `Tree.Set/Get/Has/Remove/Iterate/ReverseIterate/IterateByOffset/Size`; keys are strings, sorted lexicographically (zero-pad numeric keys or use `p/nt/seqid/v0`). README: https://github.com/gnolang/gno/blob/master/examples/gno.land/p/nt/avl/v0/README.md |
| Pagination | `p/nt/avl/pager/v0` | `pager.NewPager(tree, 50, false).MustGetPageByPath(path)` parses `?page=&size=`; `page.Picker(path)` renders nav. Used by https://github.com/gnolang/gno/blob/master/examples/gno.land/r/gnops/valopers/valopers.gno |
| Read-only tree view | `p/nt/avl/rotree/v0` | export trees safely |
| IDs | `p/nt/seqid/v0` | sortable sequential ids (`ID.Next()`, `String()` base32 sortable) |
| Sorting | stdlib `sort` (`sort.Sort`, `sort.Slice`-less: use `sort.Interface`, `sort.Ints/Strings`, `sort.Stable`) | no `slices`/`maps` pkgs, no generics. https://github.com/gnolang/gno/blob/master/gnovm/stdlibs/sort/sort.gno |
| Hashing | stdlib `crypto/sha256` (`Sum256` only), `crypto/keccak256`, `encoding/hex`, `encoding/base64` | see 3 |
| Time | stdlib `time` (`time.Now()` = block time, `Format`, `Add`, `Until`) | https://github.com/gnolang/gno/blob/master/gnovm/stdlibs/time/time.gno |
| Access control | `p/nt/ownable/v0`, `p/moul/authz/v0`, `p/nt/addrset` (NOT on mainnet yet: qpkgmeta said absent), `p/moul/addrset/v0` | check `vm/qpkgmeta_json` before depending |
| Test helpers | `p/nt/uassert/v0`, `p/nt/urequire/v0`, `p/nt/testutils/v0` (`TestAddress("name")`) | all live on mainnet |
| Tokens | `p/nt/grc20/v0`, `r/gnoland/wugnot` | wrapped GNOT |

## 3. Hashing and commit-reveal

- Hash: `sha256.Sum256([]byte(x))` returns `[32]byte`; hex via `hex.EncodeToString(sum[:])`. Sources: https://github.com/gnolang/gno/blob/master/gnovm/stdlibs/crypto/sha256/sha256.gno , https://github.com/gnolang/gno/blob/master/gnovm/stdlibs/encoding/hex/hex.gno ; used together in https://github.com/gnolang/gno/blob/master/examples/gno.land/p/nt/bylaws/v0/bylaws.gno (line ~115) and https://github.com/gnolang/gno/blob/master/examples/gno.land/r/demo/defi/atomicswap/swap.gno
- Block height: `runtime.ChainHeight() int64` (`chain/runtime`). Block time: `time.Now()`. Source: https://github.com/gnolang/gno/blob/master/gnovm/stdlibs/chain/runtime/native.gno and gno-stdlibs.md. Test harness adds 5 s of block time per skipped height: https://github.com/gnolang/gno/blob/master/gnovm/tests/stdlibs/testing/context_testing.gno (SkipHeights). Use height-based windows for determinism-in-tests; mainnet block time is not asserted by any doc I found, so do not hardcode seconds-per-block.
- Closest in-repo example is a hash-lock/preimage reveal with a deadline: atomicswap (`require(time.Now().Before(timelock))`, `Claim` hashes preimage and compares hex). Source: https://github.com/gnolang/gno/blob/master/examples/gno.land/r/demo/defi/atomicswap/swap.gno . No dedicated commit-reveal realm exists in examples/ (grep for "reveal" only hit unrelated files).
- Sketch (mine, built from the verified APIs above): commit = `hex(sha256(salt + ":" + move + ":" + cur.Previous().Address()))`; bind the address into the preimage so copied commits are useless; store `commitHeight`; reveal allowed when `ChainHeight() > commitHeight` and `<= commitHeight+window`; on reveal recompute and compare; forfeit unrevealed after window via a public `Settle` anyone can call.
- No safe on-chain randomness: `math/rand` is a PRNG ("easily predictable regardless of seeding") and there is no `crypto/rand`; use commit-reveal across players, not block data. Sources: https://github.com/gnolang/gno/blob/master/gnovm/stdlibs/math/rand/rand.gno , https://github.com/gnolang/gno/blob/master/docs/resources/go-gno-compatibility.md (`crypto/rand` = nondet)
- Salts must be chosen client-side; never store plaintext moves before reveal (all state, and all tx args, are public).

## 4. Testing

- Unit tests: `*_test.gno` in the package. Crossing code is tested with `func TestX(cur realm, t *testing.T)` and `Fn(cross(cur), ...)`; plain tests `func TestRender(t *testing.T)` still work. Copy: https://github.com/gnolang/gno/blob/master/examples/gno.land/r/demo/counter/counter_test.gno and https://github.com/gnolang/gno/blob/master/examples/gno.land/r/docs/tdd/tdd_test.gno
- Fake callers / payments (stdlib `testing`; real source of truth is the test stdlib): `testing.SetRealm(testing.NewUserRealm(addr))`, `testing.SetOriginCaller(addr)`, `testing.SetOriginSend(chain.NewCoins(chain.NewCoin("ugnot", n)))`, `testing.IssueCoins(addr, coins)`, `testing.NewCodeRealm("gno.land/r/x/y")` (simulate an attacker realm), `testing.SetHeight(h)`, `testing.SkipHeights(n)` (+5 s per height). Sources: https://github.com/gnolang/gno/blob/master/gnovm/tests/stdlibs/testing/context_testing.gno and https://github.com/gnolang/gno/blob/master/docs/resources/gno-stdlibs.md (testing section; `SetHeight` is not in the docs page, only in source)
- Typical pattern with asserts (note `uassert/urequire` take `cur` as the 2nd arg for abort/panic helpers; `var cur realm` placeholder is used when callbacks do not cross). Copy: https://github.com/gnolang/gno/blob/master/examples/gno.land/r/sys/namereg/v0/users_test.gno
```go
testing.SetRealm(testing.NewUserRealm(addr))
testing.SetOriginSend(chain.NewCoins(chain.NewCoin("ugnot", fee)))
urequire.NotPanics(t, cur, func() { Join(cross(cur)) })
uassert.AbortsContains(t, cur, "wrong entry fee", func(cur realm) { Join(cur) }) // cross-realm panics
testing.SkipHeights(10)
```
  uassert API: https://github.com/gnolang/gno/blob/master/examples/gno.land/p/nt/uassert/v0/uassert.gno
- Filetests (`filetests/*_filetest.gno`, golden output): header `// PKGPATH:` / `// SEND:`; `func main(cur realm)`; footer directives `// Output:`, `// Error:`, `// Realm:`, `// Events:`, `// Gas:`, `// Storage:`. Run `gno test -run "_filetest.gno" .`; regenerate with `gno test --update-golden-tests .`. Sources: https://github.com/gnolang/gno/blob/master/docs/resources/gno-testing.md ; examples with payments and balances: https://github.com/gnolang/gno/blob/master/examples/gno.land/r/gnoland/wugnot/filetests/z0_filetest.gno ; expected panic: https://github.com/gnolang/gno/blob/master/examples/gno.land/r/gnoland/boards2/v0/filetests/z_create_reply_01_filetest.gno
- Commands: `gno test . -v`, `-run <pattern>`, `-timeout`, `-failfast`, `-print-runtime-metrics` (gas/mem/cpu), `-print-events`, `-p N`. Source: https://github.com/gnolang/gno/blob/master/gnovm/cmd/gno/test.go
- COVERAGE: I found no `-cover`/`-coverprofile` flag in `gno test` (grep over gnovm/cmd and docs returned nothing). Treat coverage as unavailable; use `-print-runtime-metrics` and filetest `// Gas:` / `// Storage:` for cost regression instead.
- Also: `gno fmt ./...`, `gno lint ./...` (https://github.com/gnolang/gno/blob/master/docs/builders/getting-started.md); `gnodev .` runs local node + gnoweb at http://localhost:8888 with funded `devtest` account `g1jg8mtutu9khhfwc4nxmuhcpftf0pajdhfvsqf5`, auto-redeploys on save (https://github.com/gnolang/gno/blob/master/docs/resources/gnodev.md).
- Tests do not type-check `_test.gno`/filetests for builtin-shadowing etc. that addpkg enforces; run `gno lint` and a gnodev deploy before mainnet. Source: go-gno-compatibility.md ("Reserved identifiers").

## 5. Deploying

Source for all commands: https://github.com/gnolang/gno/blob/master/docs/resources/gnokey.md , https://github.com/gnolang/gno/blob/master/docs/resources/gas-fees.md , https://github.com/gnolang/gno/blob/master/docs/builders/getting-started.md
```bash
# key
gnokey add alice          # keep the mnemonic; fund via https://faucet.gno.land (testnet only)
# dry-run first: prints gas + storage deposit + suggested fee, sends nothing
gnokey maketx addpkg -pkgpath gno.land/r/<g1addr>/tavern -pkgdir . \
  -gas-fee 5000ugnot -gas-wanted 5000000 -max-deposit 1000000ugnot \
  -chainid onyx-1 -remote https://rpc.onyx.testnets.gno.land:443 -simulate only alice
# real deploy: same command with -broadcast (default) and the suggested -gas-wanted/-gas-fee (+1 ugnot)
# call (crossing func), with payment
gnokey maketx call -pkgpath gno.land/r/<g1addr>/tavern -func Join -args 7 \
  -send 1000000ugnot -gas-fee 2000ugnot -gas-wanted 2000000 \
  -chainid gnoland-1 -remote https://rpc.gno.land:443 alice
# free reads
gnokey query vm/qrender --data "gno.land/r/<g1addr>/tavern:table/7" -remote https://rpc.gno.land:443
gnokey query vm/qeval   --data 'gno.land/r/<g1addr>/tavern.Pot()'   -remote https://rpc.gno.land:443
```
- `-chainid` defaults to `dev`, `-remote` to 127.0.0.1:26657. `-args` once per arg; variadic = repeated `-args`. `-broadcast=false` prints unsigned tx; `-simulate test` (default) pre-checks, `-simulate only` estimates, `-simulate skip` sends blind. `-pkgpath` overrides the `module` in gnomod.toml on deploy. Source: gnokey.md (links above).
- Gas: fee is flat, price = fee / gas-wanted; floor 1ugnot per 1000 gas (`gnokey query auth/gasprice`); you pay the full fee even if the tx fails; ~2,000,000 gas-wanted for a call, 5-10M+ for a realm deploy. Source: gas-fees.md.
- Storage deposit: 100 ugnot per byte of added state/code, locked (refunded when realm frees data); chain default cap `default_deposit` = 100000000ugnot (1 MB); raise with `-max-deposit`. Example deploy of 3187 bytes locked 318700ugnot. `gnokey query vm/qstorage --data <pkgpath>` shows usage. Sources: https://github.com/gnolang/gno/blob/master/docs/resources/storage-deposit.md , getting-started.md.
- Path rules: address namespace `gno.land/r/<your g1...>/name` is permissionless. Registered names (`nym-[a-z]{5,13}\d{3}`, e.g. `nym-tavernfan001`, free to register via `r/sys/namereg/v0.Register`, EOA call only) own `r/<name>/*` and `p/<name>/*`. Mainnet namespace enforcement is on from block 1. Sources: https://github.com/gnolang/gno/blob/master/examples/gno.land/r/sys/namereg/v0/api.gno , https://github.com/gnolang/gno/blob/master/examples/gno.land/r/sys/namereg/v0/users.gno , https://github.com/gnolang/gno/blob/master/examples/gno.land/r/sys/names/verifier.gno , https://github.com/gnolang/gno/blob/master/misc/deployments/mainnet.gno.land/README.md . The docs page on users still says username namespaces are "planned" (https://github.com/gnolang/gno/blob/master/docs/resources/users-and-teams.md): the code above is newer, so verify on testnet. Safest for a hackathon: deploy under your `g1...` address.
- Package `/p/` deployments reject `-send`. `addpkg` checks: type-check, CLA (currently off), reserved/builtin identifier names, namespace auth. Sources: gnokey.md, getting-started.md, go-gno-compatibility.md.
- GPAS / approval (mainnet is `code_submission_policy=inert`): `addpkg` only PARKS the package; nothing type-checks or runs until an address in `pkg_approvers` (the gpao oracle) sends `MsgEnablePackage`. `gnokey query vm/qpkgmeta_json --data <pkgpath>` returns `"status":"live" | "inert" | "absent"`; `vm/qinertpaths` lists parked ones. Sources: https://github.com/gnolang/gno/blob/master/docs/resources/gnokey.md (section enablepkg/rejectpkg), https://github.com/gnolang/gno/blob/master/misc/deployments/mainnet.gno.land/README.md
- What gpao checks (the oracle behind gpas.*): extracts `MsgAddPackage` from each block; typecheck AND preprocess using stdlibs from disk and every `/p/`,`/r/` import resolved from the chain; both must finish within a 10 s wall-clock budget (`--verify-budget`); over budget = left pending/retried (max 3 re-verifies, then `gave_up`), not rejected; an import that is parked (not yet live) holds the package pending, an import that exists nowhere = rejected. The chain re-runs the typecheck at enable time. Statuses: `rejected | pending | gave_up | blocked | approved | unknown`. Source: https://github.com/gnolang/gno/blob/master/contribs/gpao/README.md . Only `https://gpas.latest.testnets.gno.land` (testnet) is named in the docs; I found no repo doc naming the mainnet gpas URL, so treat `gpas.gno.land` as unverified from primary docs. Lookup is by exact package path. Source: https://github.com/gnolang/gno/blob/master/docs/builders/getting-started.md
- Practical order: deploy `/p/` helpers first and wait until `live` before deploying the realm that imports them (a parked import stalls the importer). Submission charge is OFF on mainnet at genesis. Source: gpao README + mainnet README above.
- `maketx run` on mainnet is limited to GovDAO T1 `run_submitters`; do not design flows that need MsgRun. Source: mainnet README. Check with `gnokey query params/vm:p:run_submitters -remote https://rpc.gno.land:443`.
- Re-deploy: a path can only be added once; use versioned paths (`.../tavern/v1`, `/v2`) or a `private = true` realm (re-uploadable but unimportable and re-upload locks deposit again, issue #6248). Sources: gno-packages.md (version suffixes), configuring-gno-projects.md, storage-deposit.md.

## 6. Client side (plain web page)

- Read state with no wallet via Tendermint RPC `abci_query`. Verified live against mainnet (JSON-RPC POST, `data` is BASE64 of `<pkgpath>:<renderpath>`; the quoted-string URI form errored with "illegal base64 data"):
```js
const RPC = "https://rpc.gno.land:443";
async function q(path, data) {
  const r = await fetch(RPC, {method:"POST", headers:{"content-type":"application/json"},
    body: JSON.stringify({jsonrpc:"2.0", id:1, method:"abci_query", params:{path, data: btoa(data)}})});
  const j = await r.json(); const b = j.result.response.ResponseBase;
  if (b.Error) throw new Error(JSON.stringify(b.Error));
  return atob(b.Data);   // result is base64 in ResponseBase.Data
}
q("vm/qrender", "gno.land/r/gnoland/wugnot:");           // markdown string
q("vm/qeval", 'gno.land/r/<addr>/tavern.Pot()');           // text like "(100 int)"
q("vm/qeval_json", 'gno.land/r/<addr>/tavern.Pot()');      // Amino JSON TypedValue[]
```
  Sources: https://github.com/gnolang/gno/blob/master/docs/resources/rpc-endpoints.md (abci_query, errors sit at `response.ResponseBase.Error`, HTTP 200 even on failure; int64 are quoted strings), https://github.com/gnolang/gno/blob/master/docs/builders/query-state-api.md (qeval_json/qpkg_json/qobject_json/qtype_json). Use `btoa(unescape(encodeURIComponent(s)))` for non-ASCII.
- Prefer returning compact, parse-friendly strings/JSON from a dedicated realm getter (e.g. `func StateJSON() string`) and read it via `vm/qeval`; no CORS issue was observed in curl but browser CORS on `rpc.gno.land` is not documented: test from a browser origin, or proxy.
- Queries run under an internal gas cap, so unbounded getters can fail; `vm/qeval`/`qrender` need `rpc.allow_code_execution=true` (public nodes). Source: rpc-endpoints.md, gnokey.md.
- Wallet signing with Adena (primary source: https://docs.adena.app/integrations/establish-connection.md and https://docs.adena.app/integrations/transactions/sign-and-send-a-transaction.md):
```js
if (!window.adena) window.open("https://adena.app/", "_blank");
await adena.AddEstablish("Gnome Tavern", ["gnoland-1"]);   // connect; error 1000 if you skip this
const res = await adena.DoContract({
  messages: [{ type: "/vm.m_call", value: {
    caller: myAddr,                 // from adena.GetAccount()
    send: "1000000ugnot",          // "" for none
    pkg_path: "gno.land/r/<addr>/tavern",
    func: "Join", args: ["7"] }}],   // args are strings
  memo: "",
  // networkInfo: { chainId: "gnoland-1", rpcUrl: "https://rpc.gno.land:443" }  // optional
});  // res.code===0, res.data.hash/height
```
  Other message types: `/bank.MsgSend`, `/vm.m_addpkg`, `/vm.m_run`. Detect account/network change events: https://docs.adena.app/integrations/detect-events/detect-an-account-change.md . Also `@adena-wallet/sdk` (`AdenaSDK.createAdenaWallet()`, `connectWallet()`, `getAccount()`): https://docs.adena.app/integrations/use-adena-wallet-sdk/javascript.md . I did not find `gasFee/gasWanted` params in the current DoContract doc: the wallet chooses them.
- gnoweb path (no JS needed): `$help&func=Join&table=7` links and `<gno-form exec="Join">` open the gnoweb function page / Adena prompt; Adena is the only listed compatible client. Sources: gnoconnect.md, third-party-wallets.md (https://github.com/gnolang/gno/blob/master/docs/users/third-party-wallets.md). For a custom site, add `<meta name="gnoconnect:rpc" ...>`, `gnoconnect:chainid`, `gnoconnect:txdomains` so Adena treats your `$help` links as tx links.
- Tx result events: indexer GraphQL at https://indexer.gno.land/graphql (mainnet) for history; no websocket event subscription and no `tx_search` on RPC. Source: gnoland-networks.md and rpc-endpoints.md ("Not available").

## 7. Pitfalls

Language / compile
- No generics, goroutines, channels, `select`, dot-imports, `complex`, `uintptr`; shadowing ANY builtin identifier (`len`, `cross`, `rune`, `iota`, `int` as var/param names) is rejected at addpkg (not in tests!). Source: go-gno-compatibility.md
- `cur` is only legal as first param of a crossing func; `fmt`, `os`, `log`, `slices`, `maps`, `math/big`, `crypto/rand` are absent from realm stdlibs (check list: https://github.com/gnolang/gno/tree/master/gnovm/stdlibs). Use `ufmt`, `sort`, `strings`, `strconv`, `errors`, `math/overflow`.
- `/p/` packages are immutable after init; mutating `/p/`-owned objects panics. Realm struct types cannot be constructed from another realm (provide constructors); do not return pointers to internal state. Sources: gno-interrealm-v2.md sections 3.2-3.3, gno-security-guide.md section 5.1
- Package name must equal last path element; versioned suffix `/v1` is ignored for the name. Source: gno-packages.md
- Inside a realm, anything exported is callable by anyone; every state-mutating crossing function needs its own auth. Non-crossing exported funcs are only readable via qeval.

Determinism / security
- Maps iterate in insertion order (deterministic); no time/rand nondeterminism: `time.Now()` is block time. Source: effective-gno.md. Slices converted from strings have cap==len. Source: go-gno-compatibility.md
- `OriginCaller()` as auth = tx.origin phishing. `IsUser()` for payment guards = bypass via MsgRun. `OriginSend` is shared across the whole call chain. Source: gno-security-guide.md sections 5.5, 5.9
- Escape all user strings in Render (names, messages) with `sanitize`; a name containing `](javascript:...` or a table pipe breaks pages. Source: gno-security-guide.md section 5.10
- Do not trust an `address` argument as identity; derive from `cur.Previous().Address()`. Source: gno-security-guide.md section 5.6
- Reentrancy / callbacks: avoid invoking caller-supplied funcs or interfaces while holding authority; checks-effects-interactions before `SendCoins`. Source: gno-security-guide.md sections 5.3-5.4, https://github.com/gnolang/gno/tree/master/examples/gno.land/r/docs/soliditypatterns (reentrancy, banker, ownable, statelock)

Gas / storage
- Every added byte locks 100 ugnot; gas is per VM op and per object read/write. Avoid: iterating whole `avl.Tree` or big slices in a tx, growing slices (whole slice rewritten), `map` over ~250 entries, building long strings with `+=` in Render loops for large lists (paginate with `pager`), storing per-block history on chain (emit events instead). Sources: effective-gno.md ("Prefer avl.Tree"), gas-fees.md ("Gas Optimization Tips"), avl README.
- Render runs under qrender gas cap: cap list sizes, build the router once in `init`, never rebuild constants per call. Source: routing.gno comment.
- Anyone can free storage and collect the released deposit: design deletion paths deliberately. Source: storage-deposit.md.
- Settle/timeout logic must be callable by ANYONE (no cron on chain); there is no scheduler, so "advance the game" needs a user tx. Design implication of the VM having no background execution (my inference).
- Gas simulation: always `-simulate only` and add the printed margin before mainnet; once included you pay the fee even on failure. Source: gas-fees.md

## Open items I could not confirm from primary docs
1. Mainnet GPAS URL and its exact UI/checks beyond gpao behaviour.
2. Seconds-per-block on mainnet (use heights, not wall-clock, for windows; or read `time.Now()` deltas live).
3. Browser CORS policy of `rpc.gno.land`.
4. Whether name-based namespaces (`nym-...`) can deploy right now on mainnet in practice (code says yes, docs page says planned).
5. Any `gno test` coverage support.
