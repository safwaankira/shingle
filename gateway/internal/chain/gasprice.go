package chain

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"strconv"
	"time"

	"github.com/safwaankira/shingle/gateway/internal/txbuild"
)

const (
	// GasPriceTTL is how long a live gas price is reused.
	GasPriceTTL = 5 * time.Minute
	// gasPriceRetry is how long a failed read is remembered before trying
	// the RPC again (the fallback fee is used meanwhile).
	gasPriceRetry = 30 * time.Second
)

var priceRe = regexp.MustCompile(`^([0-9]{1,18})ugnot$`)

// GasPrice reads auth/gasprice: {"gas":"1000","price":"1ugnot"}.
func (c *Client) GasPrice(ctx context.Context) (txbuild.GasPrice, error) {
	ctx, cancel := context.WithTimeout(ctx, CallTimeout)
	defer cancel()
	out, err := c.abciQuery(ctx, "auth/gasprice", "")
	if err != nil {
		return txbuild.GasPrice{}, err
	}
	var v struct {
		Gas   string `json:"gas"`
		Price string `json:"price"`
	}
	if err := json.Unmarshal([]byte(out), &v); err != nil {
		return txbuild.GasPrice{}, errors.New("gasprice: bad json")
	}
	gas, err := strconv.ParseInt(v.Gas, 10, 64)
	m := priceRe.FindStringSubmatch(v.Price)
	if err != nil || m == nil || gas <= 0 {
		return txbuild.GasPrice{}, errors.New("gasprice: unexpected value")
	}
	amt, _ := strconv.ParseInt(m[1], 10, 64)
	if amt <= 0 {
		return txbuild.GasPrice{}, errors.New("gasprice: zero price")
	}
	return txbuild.GasPrice{Gas: gas, Amount: amt}, nil
}

// TxFee returns the fee for an unsigned user call: txbuild.FeeFromPrice of
// the live gas price, cached for GasPriceTTL. If the price can't be read it
// returns txbuild.FallbackFee (live = false) and retries the RPC after 30s.
func (c *Client) TxFee(ctx context.Context) (fee txbuild.Fee, live bool) {
	now := time.Now
	if c.now != nil {
		now = c.now
	}
	c.feeMu.Lock()
	defer c.feeMu.Unlock()
	t := now()
	if !c.feeAt.IsZero() && t.Sub(c.feeAt) < c.feeTTL {
		return c.fee, c.feeLive
	}
	gp, err := c.GasPrice(ctx)
	if err != nil {
		c.fee, c.feeLive, c.feeTTL = txbuild.FallbackFee(), false, gasPriceRetry
	} else {
		c.fee, c.feeLive, c.feeTTL = txbuild.FeeFromPrice(gp), true, GasPriceTTL
	}
	c.feeAt = t
	return c.fee, c.feeLive
}
