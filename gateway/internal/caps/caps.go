// Package caps holds the hard spending caps for the operator key and the
// drafting model. Every check runs before anything is signed or any model is
// called. Counters are persisted to a JSON file so a restart does not reset
// them; only the per-IP draft limit lives in memory.
package caps

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// Limits (SPEC decision 2 and 8; T07 and T07-fix briefs). One draft costs
// about 1.44 GNOT (fees + storage deposit for RequestDraft, ClaimTask and
// CompleteDraft), so six drafts' worth of GNOT fits in one day.
const (
	DraftsPerDay     = 5             // RequestDraft calls per UTC day (mirrors the realm)
	OperatorTxPerDay = 60            // all operator txs per UTC day
	UgnotPerDay      = 10_000_000    // fee + storage deposit per UTC day (10 GNOT)
	ModelNanoUSD     = 1_000_000_000 // $1.00 lifetime of the state file, in nano-USD
	DraftsPerIPHour  = 10
	maxIPs           = 10000
)

// ErrCap is wrapped by every refusal.
var ErrCap = errors.New("cap reached")

// State is what is persisted.
type State struct {
	Day         int64 `json:"day"` // UTC day (unix seconds / 86400) the daily counters belong to
	Drafts      int   `json:"drafts"`
	OperatorTxs int   `json:"operatorTxs"`
	Ugnot       int64 `json:"ugnot"`
	ModelNano   int64 `json:"modelNanoUsd"` // lifetime
}

// Caps enforces the limits. Safe for concurrent use.
type Caps struct {
	mu   sync.Mutex
	path string
	now  func() time.Time
	st   State
	ips  map[string][]time.Time
}

// Open loads dir/caps.json, creating dir and the file if missing. A file that
// exists but can't be parsed is an error: refusing to start is safer than
// starting from zero.
func Open(dir string, now func() time.Time) (*Caps, error) {
	if now == nil {
		now = time.Now
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("caps: state dir: %w", err)
	}
	c := &Caps{path: filepath.Join(dir, "caps.json"), now: now, ips: map[string][]time.Time{}}
	b, err := os.ReadFile(c.path)
	switch {
	case err == nil:
		if err := json.Unmarshal(b, &c.st); err != nil {
			return nil, fmt.Errorf("caps: corrupt %s: %w", c.path, err)
		}
	case errors.Is(err, os.ErrNotExist):
		if err := c.save(); err != nil {
			return nil, err
		}
	default:
		return nil, fmt.Errorf("caps: read: %w", err)
	}
	return c, nil
}

func (c *Caps) day() int64 { return c.now().UTC().Unix() / 86400 }

// roll resets the daily counters on a later UTC day only: a clock that
// steps back never resets them. Caller holds mu.
func (c *Caps) roll() {
	if d := c.day(); d > c.st.Day {
		c.st.Day = d
		c.st.Drafts = 0
		c.st.OperatorTxs = 0
		c.st.Ugnot = 0
	}
}

// save writes the state to a temp file, fsyncs it, renames it over the
// state file and fsyncs the directory, so a crash leaves the old or the new
// state, never a torn one.
func (c *Caps) save() error {
	b, _ := json.Marshal(c.st)
	tmp := c.path + ".tmp"
	f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return fmt.Errorf("caps: write: %w", err)
	}
	if _, err := f.Write(b); err != nil {
		f.Close()
		return fmt.Errorf("caps: write: %w", err)
	}
	if err := f.Sync(); err != nil {
		f.Close()
		return fmt.Errorf("caps: fsync: %w", err)
	}
	if err := f.Close(); err != nil {
		return fmt.Errorf("caps: write: %w", err)
	}
	if err := os.Rename(tmp, c.path); err != nil {
		return fmt.Errorf("caps: write: %w", err)
	}
	if d, err := os.Open(filepath.Dir(c.path)); err == nil {
		_ = d.Sync()
		d.Close()
	}
	return nil
}

// Flush writes the current state to disk (used on shutdown).
func (c *Caps) Flush() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.save()
}

// CheckOperatorTx checks the tx, draft and GNOT caps for one more operator
// tx without recording anything, and returns the ugnot left today. It runs
// before any tx is built or signed.
func (c *Caps) CheckOperatorTx(draft bool) (int64, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.roll()
	left := UgnotPerDay - c.st.Ugnot
	switch {
	case c.st.OperatorTxs+1 > OperatorTxPerDay:
		return 0, fmt.Errorf("%w: %d operator txs per UTC day", ErrCap, OperatorTxPerDay)
	case draft && c.st.Drafts+1 > DraftsPerDay:
		return 0, fmt.Errorf("%w: %d draft requests per UTC day", ErrCap, DraftsPerDay)
	case left <= 0:
		return 0, fmt.Errorf("%w: %d ugnot per UTC day", ErrCap, UgnotPerDay)
	}
	return left, nil
}

// ReleaseOperatorTx undoes one SpendOperatorTx for a tx that was never sent
// (same UTC day only; never below zero).
func (c *Caps) ReleaseOperatorTx(draft bool, ugnot int64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.st.Day != c.day() {
		return
	}
	c.st.OperatorTxs = max(0, c.st.OperatorTxs-1)
	if draft {
		c.st.Drafts = max(0, c.st.Drafts-1)
	}
	c.st.Ugnot = max(0, c.st.Ugnot-max(0, ugnot))
	_ = c.save()
}

// SpendOperatorTx checks and records one operator tx that may spend up to
// ugnot (fee + max deposit). draft marks a RequestDraft call. Nothing is
// recorded when a cap would be exceeded, or when the state can't be saved.
func (c *Caps) SpendOperatorTx(draft bool, ugnot int64) error {
	if ugnot < 0 {
		return errors.New("caps: negative spend")
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.roll()
	switch {
	case c.st.OperatorTxs+1 > OperatorTxPerDay:
		return fmt.Errorf("%w: %d operator txs per UTC day", ErrCap, OperatorTxPerDay)
	case draft && c.st.Drafts+1 > DraftsPerDay:
		return fmt.Errorf("%w: %d draft requests per UTC day", ErrCap, DraftsPerDay)
	case c.st.Ugnot+ugnot > UgnotPerDay:
		return fmt.Errorf("%w: %d ugnot per UTC day (spent %d, this tx up to %d)", ErrCap, UgnotPerDay, c.st.Ugnot, ugnot)
	}
	prev := c.st
	c.st.OperatorTxs++
	if draft {
		c.st.Drafts++
	}
	c.st.Ugnot += ugnot
	if err := c.save(); err != nil {
		c.st = prev
		return err
	}
	return nil
}

// RefundUgnot gives back part of a reservation once the real spend is known
// (same UTC day only; never below zero).
func (c *Caps) RefundUgnot(n int64) {
	if n <= 0 {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.st.Day != c.day() {
		return
	}
	c.st.Ugnot -= n
	if c.st.Ugnot < 0 {
		c.st.Ugnot = 0
	}
	_ = c.save()
}

// CheckModel refuses if spending worstNano more would pass the $1 cap.
func (c *Caps) CheckModel(worstNano int64) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.st.ModelNano+worstNano > ModelNanoUSD {
		return fmt.Errorf("%w: model spend $1.00 total (spent $%.6f, worst case of this call $%.6f)",
			ErrCap, float64(c.st.ModelNano)/1e9, float64(worstNano)/1e9)
	}
	return nil
}

// ReserveModel checks and records worstNano in one step, so concurrent
// calls can't both pass a check only one fits. Settle it with SettleModel.
func (c *Caps) ReserveModel(worstNano int64) error {
	if worstNano < 0 {
		return errors.New("caps: negative reservation")
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.st.ModelNano+worstNano > ModelNanoUSD {
		return fmt.Errorf("%w: model spend $1.00 total (spent $%.6f, worst case of this call $%.6f)",
			ErrCap, float64(c.st.ModelNano)/1e9, float64(worstNano)/1e9)
	}
	prev := c.st
	c.st.ModelNano += worstNano
	if err := c.save(); err != nil {
		c.st = prev
		return err
	}
	return nil
}

// SettleModel replaces a reservation with the real cost (which is recorded
// in full even if it is above the reservation).
func (c *Caps) SettleModel(reservedNano, actualNano int64) error {
	actualNano = max(0, actualNano)
	c.mu.Lock()
	defer c.mu.Unlock()
	c.st.ModelNano = max(0, c.st.ModelNano-reservedNano+actualNano)
	return c.save()
}

// AddModel records nano-USD actually spent on a model call.
func (c *Caps) AddModel(nano int64) error {
	if nano <= 0 {
		return nil
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.st.ModelNano += nano
	return c.save()
}

// AllowDraftIP records one draft request from ip, refusing the 11th within
// an hour. In memory only.
func (c *Caps) AllowDraftIP(ip string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	now := c.now()
	cut := now.Add(-time.Hour)
	if len(c.ips) >= maxIPs {
		for k, ts := range c.ips {
			if len(ts) == 0 || !ts[len(ts)-1].After(cut) {
				delete(c.ips, k)
			}
		}
	}
	ts := c.ips[ip]
	keep := ts[:0]
	for _, t := range ts {
		if t.After(cut) {
			keep = append(keep, t)
		}
	}
	if len(keep) >= DraftsPerIPHour {
		c.ips[ip] = keep
		return fmt.Errorf("%w: %d draft requests per IP per hour", ErrCap, DraftsPerIPHour)
	}
	c.ips[ip] = append(keep, now)
	return nil
}

// ReleaseDraftIP gives back the newest per-IP slot taken by AllowDraftIP,
// for a draft request that sent no tx.
func (c *Caps) ReleaseDraftIP(ip string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if ts := c.ips[ip]; len(ts) > 0 {
		c.ips[ip] = ts[:len(ts)-1]
	}
}

// Snapshot returns the current counters (daily ones rolled to today).
func (c *Caps) Snapshot() State {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.roll()
	return c.st
}
