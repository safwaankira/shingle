// Command gateway serves Shingle agent cards for Gno realms.
//
// Environment (mainnet defaults):
//
//	SHINGLE_RPC       https://rpc.gno.land
//	SHINGLE_GNOWEB    https://gno.land
//	SHINGLE_CHAIN_ID  gnoland-1
//	SHINGLE_REGISTRY  gno.land/r/g1ppcdzc7kqr9wwrx38xlqyzcfzykw5c93kmzfe9/shingle/v0
//	PORT              8080
//
// Operator key, worker and caps (T07):
//
//	SHINGLE_OPERATOR_MNEMONIC  operator key; enables draft_card on /a2a (never logged)
//	SHINGLE_WORKER=1           also run the drafting worker (needs the mnemonic)
//	SHINGLE_STATE_DIR          caps.json location (default ./state). On Fly this
//	                           must be a mounted volume (T09 mounts one), or the
//	                           spending counters reset on every deploy.
//	SHINGLE_NEARAI_KEY         NEAR AI Cloud key (first model provider)
//	SHINGLE_DEEPSEEK_KEY       DeepSeek key (fallback)
//
// Testnet (onyx-1):
//
//	SHINGLE_RPC=https://rpc.onyx.testnets.gno.land
//	SHINGLE_GNOWEB=https://onyx.testnets.gno.land
//	SHINGLE_CHAIN_ID=onyx-1
//	SHINGLE_REGISTRY=gno.land/r/g1ppcdzc7kqr9wwrx38xlqyzcfzykw5c93kmzfe9/shingle/v0
//
// Shutdown: on SIGTERM or SIGINT the worker stops polling, a task already
// in flight finishes its tx, the HTTP server drains, and caps are flushed.
//
// Local gnodev:
//
//	SHINGLE_RPC=http://127.0.0.1:26657 SHINGLE_GNOWEB=http://127.0.0.1:8888 SHINGLE_CHAIN_ID=dev
package main

import (
	"context"
	"embed"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/safwaankira/shingle/gateway/internal/a2a"
	"github.com/safwaankira/shingle/gateway/internal/caps"
	"github.com/safwaankira/shingle/gateway/internal/cards"
	"github.com/safwaankira/shingle/gateway/internal/chain"
	"github.com/safwaankira/shingle/gateway/internal/httpapi"
	"github.com/safwaankira/shingle/gateway/internal/mcp"
	"github.com/safwaankira/shingle/gateway/internal/signer"
	"github.com/safwaankira/shingle/gateway/internal/worker"
)

// webFiles is the install page (gateway/web, without screens/).
//
//go:embed web/index.html web/app.js web/style.css web/og.png web/favicon.svg web/fonts
var webFiles embed.FS

// secret reads and clears an env var so child processes never see it.
func secret(k string) string {
	v := os.Getenv(k)
	_ = os.Unsetenv(k)
	return v
}

func env(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

func main() {
	log := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	slog.SetDefault(log)

	c := &chain.Client{
		RPC:      env("SHINGLE_RPC", "https://rpc.gno.land"),
		Gnoweb:   env("SHINGLE_GNOWEB", "https://gno.land"),
		ChainID:  env("SHINGLE_CHAIN_ID", "gnoland-1"),
		Registry: env("SHINGLE_REGISTRY", "gno.land/r/g1ppcdzc7kqr9wwrx38xlqyzcfzykw5c93kmzfe9/shingle/v0"),
		HTTP:     chain.NewHTTPClient(),
	}
	res := cards.New(c)
	res.Log = log
	payable := &mcp.PayableIndex{Source: c}
	mcpH := &mcp.Handler{
		Chain: c, Resolver: res, PublicURL: res.PublicURL, Log: log, Payable: payable,
		TrustFlyClientIP: os.Getenv("FLY_APP_NAME") != "",
	}
	a2aH := &a2a.Handler{
		Chain: c, Resolver: res, PublicURL: res.PublicURL, Registry: c.Registry, Log: log, Payable: payable,
		TrustFlyClientIP: os.Getenv("FLY_APP_NAME") != "",
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, os.Interrupt)
	defer stop()
	var (
		workerDone chan struct{}
		capsStore  *caps.Caps
	)

	mnemonic := secret("SHINGLE_OPERATOR_MNEMONIC")
	nearKey := secret("SHINGLE_NEARAI_KEY")
	deepseekKey := secret("SHINGLE_DEEPSEEK_KEY")
	if mnemonic != "" {
		cp, err := caps.Open(env("SHINGLE_STATE_DIR", "./state"), nil)
		if err != nil {
			log.Error("caps", "err", err)
			os.Exit(1)
		}
		sg, err := signer.New(c.RPC, c.ChainID, c.Registry, mnemonic, cp, chain.NewHTTPClient())
		mnemonic = ""
		if err != nil {
			log.Error("operator key", "err", err)
			os.Exit(1)
		}
		capsStore = cp
		log.Info("operator key loaded", "address", sg.Address(), "caps", cp.Snapshot())
		a2aH.Signer, a2aH.Drafts = sg, cp
		if os.Getenv("SHINGLE_WORKER") == "1" {
			w := &worker.Worker{
				Chain: c, Query: sg, Tx: sg, Registry: c.Registry, Log: log, Cache: res,
				Model: &worker.ChatClient{Spend: cp, HTTP: chain.NewHTTPClient(), Log: log, Providers: []worker.Provider{
					worker.NearAI(nearKey), worker.DeepSeek(deepseekKey),
				}},
			}
			// The operator check runs in the background with cold-start
			// retries, so the HTTP server is up (and healthy) meanwhile.
			workerDone = make(chan struct{})
			go func() {
				defer close(workerDone)
				var op string
				err := chain.RetryColdStart(ctx, func(ctx context.Context) error {
					var err error
					op, err = c.QEval(ctx, c.Registry, "Operator()")
					return err
				})
				if err != nil || !strings.Contains(op, sg.Address()) {
					log.Warn("operator key is not the registry's operator; worker not started", "registryOperator", op, "err", err)
					return
				}
				log.Info("worker started", "interval", worker.Interval.String())
				w.Run(ctx)
			}()
		}
	}

	// Boot warm-up: the first RPC call (with cold-start retries), then the
	// demo realms' cards, in the background.
	go func() {
		if err := chain.RetryColdStart(ctx, func(ctx context.Context) error {
			_, err := c.Status(ctx)
			return err
		}); err != nil {
			log.Warn("first rpc call failed after retries", "err", err)
		}
		n := res.Warm(ctx, demoRealms(c.Registry))
		log.Info("card cache warmed", "realms", n)
	}()

	webFS, err := fs.Sub(webFiles, "web")
	if err != nil {
		log.Error("web files", "err", err)
		os.Exit(1)
	}
	srv := &httpapi.Server{Chain: c, Resolver: res, Log: log, MCP: mcpH, A2A: a2aH, Web: webFS,
		TrustFlyClientIP: os.Getenv("FLY_APP_NAME") != ""}

	addr := ":" + env("PORT", "8080")
	hs := &http.Server{
		Addr:              addr,
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      90 * time.Second, // a draft request waits for its block,
		IdleTimeout:       60 * time.Second,
	}
	log.Info("listening", "addr", addr, "chainId", c.ChainID, "rpc", c.RPC)
	errc := make(chan error, 1)
	go func() { errc <- hs.ListenAndServe() }()
	select {
	case err := <-errc:
		log.Error("server stopped", "err", err)
		flush(log, capsStore)
		os.Exit(1)
	case <-ctx.Done():
	}
	log.Info("shutting down")
	// HTTP shutdown and worker drain run at the same time, inside one
	// deadline under Fly's kill_timeout (120 s, set in fly.toml).
	sctx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancel()
	httpDone := make(chan struct{})
	go func() {
		if err := hs.Shutdown(sctx); err != nil {
			log.Warn("http shutdown", "err", err)
		}
		close(httpDone)
	}()
	if workerDone != nil {
		select {
		case <-workerDone:
		case <-sctx.Done():
			log.Warn("worker did not stop in time")
		}
	}
	<-httpDone
	flush(log, capsStore)
	log.Info("stopped")
}

// demoRealms are the realms the install page and the demo use: their cards
// are cached on boot.
func demoRealms(registry string) []string {
	return []string{
		"gno.land/r/gnoland/wugnot",
		"gno.land/r/gnoland/blog",
		"gno.land/r/gov/dao",
		"gno.land/r/sys/users",
		"gno.land/r/gnoland/boards2/v0",
		strings.TrimSuffix(registry, "/v0") + "/barkeep/v0",
		registry,
	}
}

// shutdownTimeout bounds the graceful stop (Fly kill_timeout is 120 s).
const shutdownTimeout = 110 * time.Second

func flush(log *slog.Logger, cp *caps.Caps) {
	if cp == nil {
		return
	}
	if err := cp.Flush(); err != nil {
		log.Error("caps flush failed", "err", err)
	}
}
