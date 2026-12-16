package deribit

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"optionsbot/internal/account"
	"optionsbot/internal/exchange/transport"
	"optionsbot/internal/gateway"
	"optionsbot/internal/history"
)

// Compile-time check: this is the account poller's source.
var _ account.Source = (*AccountSource)(nil)

// AccountSource reads the account's summaries and positions for the
// monitor's account view (account.Poller, #746). Every call is read-only, on
// the low-priority lane: the non-matching pool.
type AccountSource struct {
	gw transport.Caller
}

// NewAccountSource reads through gw.
func NewAccountSource(gw transport.Caller) *AccountSource { return &AccountSource{gw: gw} }

// Summaries returns every currency's summary in one call
// (private/get_account_summaries, extended).
func (s *AccountSource) Summaries(ctx context.Context) ([]account.Summary, error) {
	resp, err := s.gw.Call(ctx, "private/get_account_summaries", map[string]any{"extended": true}, gateway.PriorityLow)
	if err != nil {
		return nil, fmt.Errorf("get_account_summaries: %w", err)
	}
	var result struct {
		Summaries []account.Summary `json:"summaries"`
	}
	if err := json.Unmarshal(resp.Result, &result); err != nil {
		return nil, fmt.Errorf("decode account summaries: %w", err)
	}
	return result.Summaries, nil
}

// Summary returns one currency's summary (private/get_account_summary,
// extended).
func (s *AccountSource) Summary(ctx context.Context, currency string) (account.Summary, error) {
	resp, err := s.gw.Call(ctx, "private/get_account_summary", map[string]any{"currency": currency, "extended": true}, gateway.PriorityLow)
	if err != nil {
		return account.Summary{}, err
	}
	var sum account.Summary
	if err := json.Unmarshal(resp.Result, &sum); err != nil {
		return account.Summary{}, err
	}
	return sum, nil
}

// Positions returns every position of currency, all kinds
// (private/get_positions).
func (s *AccountSource) Positions(ctx context.Context, currency string) ([]account.PositionRow, error) {
	resp, err := s.gw.Call(ctx, "private/get_positions", map[string]any{"currency": currency}, gateway.PriorityLow)
	if err != nil {
		return nil, fmt.Errorf("get_positions %s: %v", currency, err)
	}
	var rows []account.PositionRow
	if err := json.Unmarshal(resp.Result, &rows); err != nil {
		return nil, fmt.Errorf("decode positions %s: %v", currency, err)
	}
	return rows, nil
}

// Compile-time check: this is the transfer log's source (#1082).
var _ account.TransferSource = (*AccountSource)(nil)

// transferQueries are the transaction-log kinds that move money in or out
// of the account; trades, fees, settlements and funding are results.
var transferQueries = []string{"deposit", "withdrawal", "transfer"}

// transferPages caps the pages read per kind (1000 lines each, Deribit's maximum).
const transferPages = 4

// transactionLog is the part of a private/get_transaction_log answer we read.
type transactionLog struct {
	Logs []struct {
		ID        int64   `json:"id"`
		Timestamp int64   `json:"timestamp"`
		Type      string  `json:"type"`
		Change    float64 `json:"change"`
		Amount    float64 `json:"amount"`
	} `json:"logs"`
	Continuation *int64 `json:"continuation"`
}

// Transfers returns currency's deposits, withdrawals and transfers between
// from and to (private/get_transaction_log, one query per kind). The amount
// is the balance change, signed; a line without one takes its amount, made
// negative for a withdrawal.
func (s *AccountSource) Transfers(ctx context.Context, currency string, from, to time.Time) ([]account.Transfer, error) {
	var out []account.Transfer
	for _, q := range transferQueries {
		params := map[string]any{"currency": currency, "start_timestamp": from.UnixMilli(), "end_timestamp": to.UnixMilli(), "query": q, "count": 1000}
		for page := 0; page < transferPages; page++ {
			resp, err := s.gw.Call(ctx, "private/get_transaction_log", params, gateway.PriorityLow)
			if err != nil {
				return nil, fmt.Errorf("get_transaction_log %s %s: %w", currency, q, err)
			}
			var log transactionLog
			if err := json.Unmarshal(resp.Result, &log); err != nil {
				return nil, fmt.Errorf("decode transaction log %s: %w", currency, err)
			}
			for _, l := range log.Logs {
				if l.Type != "" && l.Type != q {
					continue // a keyword match on another kind of line
				}
				amount := l.Change
				if amount == 0 {
					amount = l.Amount
					if q == "withdrawal" && amount > 0 {
						amount = -amount
					}
				}
				out = append(out, account.Transfer{At: time.UnixMilli(l.Timestamp).UTC(), Amount: amount, Kind: q, ID: l.ID})
			}
			if log.Continuation == nil || len(log.Logs) == 0 {
				break
			}
			params["continuation"] = *log.Continuation
		}
	}
	return account.SortTransfers(out), nil
}

// Compile-time check: this is the balance backfill's source (#1085).
var _ history.BalanceLogSource = (*AccountSource)(nil)

// balancePages caps the pages the backfill reads (1000 lines each): a log
// longer than that in the window is refused whole rather than cut at a page,
// which would leave the boundary day's last line unknown.
const balancePages = 400

// balanceLog is the part of a private/get_transaction_log answer the
// backfill reads: the cash balance after each line.
type balanceLog struct {
	Logs []struct {
		ID        int64    `json:"id"`
		Timestamp int64    `json:"timestamp"`
		Balance   *float64 `json:"balance"`
	} `json:"logs"`
	Continuation *int64 `json:"continuation"`
}

// BalanceLog returns every line of currency's transaction log between from
// and to with the cash balance after it (private/get_transaction_log, every
// kind, paged by continuation, on the low-priority lane). A line without a
// balance is skipped.
func (s *AccountSource) BalanceLog(ctx context.Context, currency string, from, to time.Time) ([]history.BalanceLine, error) {
	params := map[string]any{"currency": currency, "start_timestamp": from.UnixMilli(), "end_timestamp": to.UnixMilli(), "count": 1000}
	var out []history.BalanceLine
	for page := 0; page < balancePages; page++ {
		resp, err := s.gw.Call(ctx, "private/get_transaction_log", params, gateway.PriorityLow)
		if err != nil {
			return nil, fmt.Errorf("get_transaction_log %s: %w", currency, err)
		}
		var log balanceLog
		if err := json.Unmarshal(resp.Result, &log); err != nil {
			return nil, fmt.Errorf("decode transaction log %s: %w", currency, err)
		}
		for _, l := range log.Logs {
			if l.Balance != nil {
				out = append(out, history.BalanceLine{At: time.UnixMilli(l.Timestamp).UTC(), ID: l.ID, Balance: *l.Balance})
			}
		}
		if log.Continuation == nil || len(log.Logs) == 0 {
			return out, nil
		}
		params["continuation"] = *log.Continuation
	}
	return nil, fmt.Errorf("transaction log %s: more than %d pages between %s and %s", currency, balancePages, from.Format(time.DateOnly), to.Format(time.DateOnly))
}
