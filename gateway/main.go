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
//	SHINGLE_STATE_DIR          caps.json location (default ./state)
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
// Local gnodev:
//
//	SHINGLE_RPC=http://127.0.0.1:26657 SHINGLE_GNOWEB=http://127.0.0.1:8888 SHINGLE_CHAIN_ID=dev
package main

import (
	"context"
	"log/slog"
	"net/http"
	"os"
	"strings"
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
		HTTP:     &http.Client{},
	}
	res := cards.New(c)
	res.Log = log
	mcpH := &mcp.Handler{
		Chain: c, Resolver: res, PublicURL: res.PublicURL, Log: log,
		TrustFlyClientIP: os.Getenv("FLY_APP_NAME") != "",
	}
	a2aH := &a2a.Handler{
		Chain: c, Resolver: res, PublicURL: res.PublicURL, Registry: c.Registry, Log: log,
		TrustFlyClientIP: os.Getenv("FLY_APP_NAME") != "",
	}

	mnemonic := secret("SHINGLE_OPERATOR_MNEMONIC")
	nearKey := secret("SHINGLE_NEARAI_KEY")
	deepseekKey := secret("SHINGLE_DEEPSEEK_KEY")
	if mnemonic != "" {
		cp, err := caps.Open(env("SHINGLE_STATE_DIR", "./state"), nil)
		if err != nil {
			log.Error("caps", "err", err)
			os.Exit(1)
		}
		sg, err := signer.New(c.RPC, c.ChainID, c.Registry, mnemonic, cp, &http.Client{})
		mnemonic = ""
		if err != nil {
			log.Error("operator key", "err", err)
			os.Exit(1)
		}
		log.Info("operator key loaded", "address", sg.Address(), "caps", cp.Snapshot())
		a2aH.Signer, a2aH.Drafts = sg, cp
		if os.Getenv("SHINGLE_WORKER") == "1" {
			w := &worker.Worker{
				Chain: c, Query: sg, Tx: sg, Registry: c.Registry, Log: log,
				Model: &worker.ChatClient{Spend: cp, HTTP: &http.Client{}, Log: log, Providers: []worker.Provider{
					worker.NearAI(nearKey), worker.DeepSeek(deepseekKey),
				}},
			}
			if op, err := c.QEval(context.Background(), c.Registry, "Operator()"); err != nil || !strings.Contains(op, sg.Address()) {
				log.Warn("operator key is not the registry's operator; worker not started", "registryOperator", op, "err", err)
			} else {
				log.Info("worker started", "interval", worker.Interval.String())
				go w.Run(context.Background())
			}
		}
	}

	srv := &httpapi.Server{Chain: c, Resolver: res, Log: log, MCP: mcpH, A2A: a2aH,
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
	if err := hs.ListenAndServe(); err != nil {
		log.Error("server stopped", "err", err)
		os.Exit(1)
	}
}
