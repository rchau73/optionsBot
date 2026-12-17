package account

import (
	"context"
	"log/slog"
	"sort"
	"sync"
	"time"
)

// Transfers (#1082): the deposits, withdrawals and transfers between accounts
// of one currency, so the monitor's balance in coin can tell growth from money
// moved in or out. Read-only, cached: one read every interval, never one per
// page refresh.

// Transfer is one movement of money into (Amount > 0) or out of (< 0) the
// account, in its currency.
type Transfer struct {
	At     time.Time `json:"at"`
	Amount float64   `json:"amount"`
	Kind   string    `json:"kind"` // deposit | withdrawal | transfer
	ID     int64     `json:"-"`
}

// TransferSource reads the account's transfers of currency between from and to
// (deribit.AccountSource: private/get_transaction_log).
type TransferSource interface {
	Transfers(ctx context.Context, currency string, from, to time.Time) ([]Transfer, error)
}

// TransferStatus is the cached list and how it was read. Known is false until
// the first read succeeds: a balance change can then not be split into growth
// and transfers, and the monitor says so.
type TransferStatus struct {
	Currency  string     `json:"currency"`
	Transfers []Transfer `json:"transfers"`
	Known     bool       `json:"known"`
	AsOf      time.Time  `json:"as_of"`
	Error     string     `json:"error,omitempty"`
}

// TransferLookback is how far back the log is read: the P&L history's span.
const TransferLookback = 366 * 24 * time.Hour

// TransferLog keeps the transfers of one currency. Safe for concurrent use.
type TransferLog struct {
	src      TransferSource
	currency string
	file     string // TransfersFile when set: each successful read is copied there (#1096)

	mu     sync.RWMutex
	status TransferStatus
}

// NewTransferLog reads currency's transfers from src.
func NewTransferLog(src TransferSource, currency string) *TransferLog {
	return &TransferLog{src: src, currency: currency, status: TransferStatus{Currency: currency, Transfers: []Transfer{}}}
}

// WithFile copies each successful read to path (WriteTransferFile), for the
// weekly evidence's reconciliation (#1096). Returns l.
func (l *TransferLog) WithFile(path string) *TransferLog {
	l.file = path
	return l
}

// Status returns the latest list; on a failed read the previous list stays,
// with the error.
func (l *TransferLog) Status() TransferStatus {
	l.mu.RLock()
	defer l.mu.RUnlock()
	st := l.status
	st.Transfers = append([]Transfer(nil), st.Transfers...)
	return st
}

// Start reads at once and then every interval until ctx ends.
func (l *TransferLog) Start(ctx context.Context, interval time.Duration) {
	go func() {
		l.Refresh(ctx, time.Now())
		t := time.NewTicker(interval)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case now := <-t.C:
				l.Refresh(ctx, now)
			}
		}
	}()
}

// Refresh reads the last TransferLookback once.
func (l *TransferLog) Refresh(ctx context.Context, now time.Time) {
	list, err := l.src.Transfers(ctx, l.currency, now.Add(-TransferLookback), now)
	l.mu.Lock()
	defer l.mu.Unlock()
	if err != nil {
		if l.status.Error == "" {
			slog.Warn("transfer log read failed; keeping the last list", "currency", l.currency, "err", err)
		}
		l.status.Error = err.Error()
		return
	}
	l.status = TransferStatus{Currency: l.currency, Transfers: SortTransfers(list), Known: true, AsOf: now}
	if l.file != "" {
		if err := WriteTransferFile(l.file, l.currency, l.status.Transfers, now.Add(-TransferLookback), now); err != nil {
			slog.Warn("transfer file not written; the weekly reconciliation will say transfers are not known", "path", l.file, "err", err)
		}
	}
}

// SortTransfers orders list by time, oldest first, and drops a repeated ID
// (one movement can match two queries) and zero amounts.
func SortTransfers(list []Transfer) []Transfer {
	out := make([]Transfer, 0, len(list))
	seen := map[int64]bool{}
	for _, t := range list {
		if t.Amount == 0 || (t.ID != 0 && seen[t.ID]) {
			continue
		}
		seen[t.ID] = true
		out = append(out, t)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].At.Before(out[j].At) })
	return out
}
