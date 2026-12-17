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
	"log/slog"
	"net/http"
	"os"
	"time"

	"github.com/safwaankira/shingle/gateway/internal/cards"
	"github.com/safwaankira/shingle/gateway/internal/chain"
	"github.com/safwaankira/shingle/gateway/internal/httpapi"
	"github.com/safwaankira/shingle/gateway/internal/mcp"
)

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
	srv := &httpapi.Server{Chain: c, Resolver: res, Log: log, MCP: mcpH}

	addr := ":" + env("PORT", "8080")
	hs := &http.Server{
		Addr:              addr,
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
	log.Info("listening", "addr", addr, "chainId", c.ChainID, "rpc", c.RPC)
	if err := hs.ListenAndServe(); err != nil {
		log.Error("server stopped", "err", err)
		os.Exit(1)
	}
}
