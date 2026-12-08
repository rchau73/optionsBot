package strategy

import (
	"context"
	"fmt"
	"log/slog"
	"math"
	"time"

	"optionsbot/internal/orders"
)

// A market buy-back whose reply reports less than it asked may still be
// filling (#999). 2026-12-04 stable ETH: a stop-loss on 256 calls was
// answered with 190 filled; the other 66 filled after the reply was read, the
// position check found the exchange flat twice and removed them from the book
// with no journal line, so about 6.9 ETH of buy-back never reached the P&L.
//
// After such a reply the order is read back (private/get_order_state) and
// every fill past the reply's is booked on the position, at the average price
// of that part; while the order is still open it is followed each cycle,
// before the position check, which does not take the exchange being less
// short on that instrument as drift meanwhile. Nothing is sent, cancelled or
// delayed: the stop's market order goes out exactly as before, and a later
// close of the leg still goes through buyToClose, capped by the exchange and
// by what the followed order may still fill (capToLateOpen), so a re-fired
// stop never buys the same contracts twice.

// lateCloseFollow is how long an open market buy-back is followed. A market
// order is over in moments; past this the position check takes over.
const lateCloseFollow = 10 * time.Minute

// lateClose is a market buy-back the reply left short, still being read.
type lateClose struct {
	posID      string
	instrument string
	orderID    string
	slot       *orders.SlotRef
	reason     string
	note       closeNote
	qty        float64 // what the order asked for
	since      time.Time
	// What is booked so far: filled amount, its cost and the fee.
	filledQty  float64
	filledCost float64
	feeBooked  float64
}

// lateOn reports whether a market buy-back on instrument is still followed.
func (s *Strategy) lateOn(instrument string) bool {
	for _, lc := range s.lateCloses {
		if lc.instrument == instrument {
			return true
		}
	}
	return false
}

// lateOpenQty is what the followed market buy-backs on instrument may still
// fill: asked less booked. A non-empty posID counts only that position's.
func (s *Strategy) lateOpenQty(instrument, posID string) float64 {
	open := 0.0
	for _, lc := range s.lateCloses {
		if lc.instrument == instrument && (posID == "" || lc.posID == posID) {
			open += math.Max(lc.qty-lc.filledQty, 0)
		}
	}
	return open
}

// capToLateOpen keeps a close from buying what a followed market buy-back may
// still fill (#999 review): with 66 of a stop still open, a re-fired stop for
// 66 would fill too and leave the account long 66. The room is the position
// less its own open remainder, and the exchange's short less every open
// remainder on the instrument; a close is sent only for what lies beyond.
// Nothing open → qty unchanged.
func (s *Strategy) capToLateOpen(pos *orders.Position, qty float64) float64 {
	open := s.lateOpenQty(pos.Instrument, "")
	if open <= qtyEpsilon {
		return qty
	}
	room := pos.Qty - s.lateOpenQty(pos.Instrument, pos.ID)
	if s.exchSnap != nil {
		room = math.Min(room, s.exchSnap.short[pos.Instrument]-open)
	}
	room = math.Max(room, 0)
	if qty <= room+qtyEpsilon {
		return qty
	}
	slog.Warn("buy back capped: an earlier market buy-back on the instrument is still filling",
		"instrument", pos.Instrument, "requested_qty", qty, "open_qty", open, "sent_qty", room)
	return room
}

// followMarketClose reads back a market buy-back whose reply filled less than
// it asked and books what filled since; an order still open is followed each
// cycle (checkLateCloses). It returns the quantity booked now. Any other
// order (a limit, an IOC, a full reply) returns 0 at once.
func (s *Strategy) followMarketClose(ctx context.Context, pos *orders.Position, order orders.Order, fill orders.Fill, slot *orders.SlotRef, note closeNote) float64 {
	if order.OrderType != orders.TypeMarket || fill.OrderID == "" || fill.Qty >= order.Qty-qtyEpsilon {
		return 0
	}
	lc := &lateClose{
		posID: pos.ID, instrument: pos.Instrument, orderID: fill.OrderID, slot: slot,
		reason: order.TriggerReason, note: note, qty: order.Qty, since: time.Now(),
		filledQty: fill.Qty, filledCost: fill.FillPrice * fill.Qty, feeBooked: fill.Fee,
	}
	slog.Warn("market buy-back reported a partial fill: reading the order back",
		"instrument", pos.Instrument, "order_id", fill.OrderID, "reason", order.TriggerReason,
		"requested_qty", order.Qty, "reply_filled_qty", fill.Qty)
	st, err := s.exch.GetOrderState(ctx, fill.OrderID)
	if err != nil {
		slog.Warn("market buy-back: order read-back failed, retried next cycle",
			"instrument", pos.Instrument, "order_id", fill.OrderID, "err", err)
		s.lateCloses[lc.orderID] = lc
		return 0
	}
	return s.applyLateState(ctx, lc, st)
}

// checkLateCloses reads every followed market buy-back and books its new
// fills; a finished order, or one followed past lateCloseFollow, is dropped.
func (s *Strategy) checkLateCloses(ctx context.Context) {
	for id, lc := range s.lateCloses {
		if st, err := s.exch.GetOrderState(ctx, lc.orderID); err != nil {
			slog.Warn("market buy-back: could not read the order", "order_id", lc.orderID, "err", err)
		} else {
			s.applyLateState(ctx, lc, st)
		}
		if _, still := s.lateCloses[id]; still && time.Since(lc.since) > lateCloseFollow {
			delete(s.lateCloses, id)
			slog.Error("market buy-back still unfinished: no longer followed, the position check matches the book to the exchange",
				"instrument", lc.instrument, "order_id", lc.orderID, "booked_qty", lc.filledQty, "requested_qty", lc.qty)
		}
	}
}

// applyLateState books what the order filled past what is booked and keeps
// following it while it is open. It returns the quantity booked.
func (s *Strategy) applyLateState(ctx context.Context, lc *lateClose, st orders.OrderStateInfo) float64 {
	booked := s.bookLateFill(ctx, lc, st)
	if st.State == "open" {
		s.lateCloses[lc.orderID] = lc
	} else {
		delete(s.lateCloses, lc.orderID)
	}
	return booked
}

// bookLateFill books the part of the order filled since the last booking, at
// that part's average price (from the order's average over all its fills),
// with the fee charged since.
func (s *Strategy) bookLateFill(ctx context.Context, lc *lateClose, st orders.OrderStateInfo) float64 {
	extra := st.FilledAmount - lc.filledQty
	if extra <= qtyEpsilon {
		return 0
	}
	price := LatePartPrice(st.AvgPrice, st.FilledAmount, lc.filledQty, lc.filledCost)
	fee := math.Max(s.orderFee(ctx, lc.orderID)-lc.feeBooked, 0)
	before := lc.filledQty
	lc.filledQty, lc.filledCost, lc.feeBooked = st.FilledAmount, lc.filledCost+price*extra, lc.feeBooked+fee

	pos, ok := s.state.GetPosition(lc.posID)
	if !ok {
		slog.Error("market buy-back filled more but its position left the book; the position check matches the exchange",
			"instrument", lc.instrument, "order_id", lc.orderID, "filled_qty", extra)
		return 0
	}
	fill := orders.Fill{OrderID: lc.orderID, FillPrice: price, Qty: extra, Fee: fee, Timestamp: time.Now(), TargetQty: lc.qty}
	note := lc.note
	note.detail = LateFillDetail(lc.note.detail, before, extra, lc.qty)
	slog.Warn("market buy-back filled after its reply: booked",
		"instrument", lc.instrument, "order_id", lc.orderID, "late_qty", extra,
		"price", fmt.Sprintf("%.6f", price), "order_filled_qty", st.FilledAmount, "requested_qty", lc.qty)
	return s.bookClose(pos, fill, lc.reason, orders.TypeMarket, note, lc.slot, false)
}

// LatePartPrice is the average price of an order's fills past those already
// booked: the order's whole cost (avg × filled) less the cost booked, over
// the rest. A missing average (0) books the rest at the booked part's
// average, the best price known.
// A rounding that leaves no positive cost books the order's average.
func LatePartPrice(avg, filled, bookedQty, bookedCost float64) float64 {
	rest := filled - bookedQty
	if avg <= 0 {
		if bookedQty > 0 {
			return bookedCost / bookedQty
		}
		return 0
	}
	if rest <= qtyEpsilon {
		return avg
	}
	if price := (avg*filled - bookedCost) / rest; price > 0 {
		return price
	}
	return avg
}

// LateFillDetail is the journal's detail for a part of a market buy-back
// that filled after its reply: the close's own why, then the read-back.
func LateFillDetail(detail string, booked, extra, requested float64) string {
	return fmt.Sprintf("%s — filled after the reply: the market order reported %g of %g, %g more read back from the order",
		detail, booked, requested, extra)
}
