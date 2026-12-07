package resend

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"time"

	"optionsbot/internal/orders"
)

// raw holds the orders.OrderLog fields the measure reads.
type raw struct {
	Timestamp     time.Time       `json:"timestamp"`
	Event         string          `json:"event"`
	StrategyID    string          `json:"strategy_id"`
	Slot          *orders.SlotRef `json:"slot"`
	OrderID       string          `json:"order_id"`
	Instrument    string          `json:"instrument"`
	OptionType    string          `json:"option_type"`
	Direction     string          `json:"direction"`
	TriggerReason string          `json:"trigger_reason"`
	Qty           float64         `json:"qty"`
	FilledQty     float64         `json:"filled_qty"`
	LimitPrice    float64         `json:"limit_price"`
	FillPrice     float64         `json:"fill_price"`
}

var wanted = [][]byte{
	[]byte(`"event":"` + orders.EventSubmitted + `"`),
	[]byte(`"event":"` + orders.EventCancelled + `"`),
	[]byte(`"event":"` + orders.EventFilled + `"`),
}

// ReadJournal reads the submitted, cancelled and filled lines of a journal.
// Such a line that does not parse (a torn write) is counted in skipped, as
// orders.ReplayJournal does; every other event is passed over undecoded.
func ReadJournal(r io.Reader) (lines []Line, skipped int, err error) {
	lines, skipped, _, err = readJournal(r)
	return lines, skipped, err
}

// readJournal is ReadJournal plus end, the timestamp of the journal's last
// line of any event (zero when it does not parse): Chains' end.
func readJournal(r io.Reader) (lines []Line, skipped int, end time.Time, err error) {
	br := bufio.NewReaderSize(r, 1<<20)
	var last []byte
	finish := func() time.Time {
		var ts struct {
			Timestamp time.Time `json:"timestamp"`
		}
		if len(last) == 0 || json.Unmarshal(last, &ts) != nil {
			return time.Time{}
		}
		return ts.Timestamp
	}
	for {
		b, rerr := br.ReadBytes('\n')
		b = bytes.TrimSpace(b)
		if len(b) > 0 {
			last = b
		}
		if len(b) > 0 && isWanted(b) {
			var l raw
			if jerr := json.Unmarshal(b, &l); jerr != nil || l.Timestamp.IsZero() {
				skipped++
			} else {
				lines = append(lines, Line{
					At: l.Timestamp, Event: l.Event, StrategyID: l.StrategyID, Slot: l.Slot,
					OrderID: l.OrderID, Instrument: l.Instrument, OptionType: l.OptionType,
					Direction: l.Direction, Trigger: l.TriggerReason, Qty: l.Qty,
					FilledQty: l.FilledQty, LimitPrice: l.LimitPrice, FillPrice: l.FillPrice,
				})
			}
		}
		if errors.Is(rerr, io.EOF) {
			return lines, skipped, finish(), nil
		}
		if rerr != nil {
			return lines, skipped, time.Time{}, fmt.Errorf("read journal: %w", rerr)
		}
	}
}

// isWanted is a cheap check before decoding: most lines are P&L ticks.
func isWanted(b []byte) bool {
	for _, w := range wanted {
		if bytes.Contains(b, w) {
			return true
		}
	}
	return false
}

// ReadJournalFile reads the journal at path; end is its last line's time
// (zero when that line does not parse), for Chains.
func ReadJournalFile(path string) (lines []Line, skipped int, end time.Time, err error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, 0, time.Time{}, fmt.Errorf("open journal %s: %w", path, err)
	}
	defer f.Close()
	return readJournal(f)
}
