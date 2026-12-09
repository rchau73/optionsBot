package replay

import (
	"fmt"
	"time"
)

// The implied-volatility jump (#1024): on 2026-12-04 the far calls' prices
// roughly tripled within hours while their delta barely moved (DVOL doubled,
// spot fell away from the strike), and the 2× stop bought them back. The
// stress model's prices are Black–Scholes on DVOL, so price and delta move
// together and the delta exit always acts before a 2× loss: no stop rule was
// ever asked to hold a stop (docs/studies/stop-loss-vol-spike.md). This jump
// multiplies every option's modelled price inside a window and leaves the
// deltas as they are: a MODEL of the 12-04 spike, for cmd/stress's
// -shock ivjump and ivjumprally. Study only: the bot is unchanged.

// IVJump is the scripted spike; the zero value is no spike.
type IVJump struct {
	Multiple float64       // every option's price × this inside the window
	Start    time.Time     // the window's first instant
	Length   time.Duration // the window's length (end excluded)
}

// IVJumpDefaultMultiple and IVJumpDefaultHours are cmd/stress's defaults
// (-ivjump, -ivjumphours): prices ×3.5 for a few hours — the 12-04 stops
// paid 3.3–3.5× their premium; at 3× a leg that has decayed a little since
// its sale stays under today's 2× loss and no rule is asked to hold it.
const (
	IVJumpDefaultMultiple = 3.5
	IVJumpDefaultHours    = 4.0
)

// PriceMultiple is what every option's price is multiplied by at now (pure):
// Multiple inside [Start, Start+Length), 1 outside it or for no spike.
func (j IVJump) PriceMultiple(now time.Time) float64 {
	if j.Multiple <= 0 || j.Length <= 0 || now.Before(j.Start) || !now.Before(j.Start.Add(j.Length)) {
		return 1
	}
	return j.Multiple
}

// Check refuses a multiple under 1 (that is a volatility crush, not a jump)
// and a window that is not positive.
func (j IVJump) Check() error {
	if j.Multiple < 1 {
		return fmt.Errorf("-ivjump %g: want 1 or more (the multiple of every option's price during the spike)", j.Multiple)
	}
	if j.Length <= 0 {
		return fmt.Errorf("-ivjumphours %g: want more than 0", j.Length.Hours())
	}
	return nil
}
