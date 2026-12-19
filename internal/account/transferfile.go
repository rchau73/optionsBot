package account

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"time"
)

// The transfer file (#1096): the transfer log's list kept on disk, so the
// weekly evidence — which reads files only — can net deposits and
// withdrawals out of its account reconciliation. The bot's TransferLog is the
// only reader of the exchange; this file is its copy, never a second source.
//
// Format (JSON lines): a header line {"read_at","currency","from"} saying the
// exchange's log was read successfully at read_at over [from, read_at], then
// one dated line per transfer {"id","at","amount","kind"}, the amount signed
// in the currency. Rewritten whole on each successful read, merged with the
// lines already in the file (by id), so a transfer older than the lookback
// stays.

// TransfersFile is the file's path relative to the bot's working directory.
const TransfersFile = "data/transfers.jsonl"

// TransferHeader is the file's first line.
type TransferHeader struct {
	ReadAt   time.Time `json:"read_at"`
	Currency string    `json:"currency"`
	From     time.Time `json:"from"` // the earliest time the log has covered
}

// transferLine is one transfer as written.
type transferLine struct {
	ID     int64     `json:"id"`
	At     time.Time `json:"at"`
	Amount float64   `json:"amount"`
	Kind   string    `json:"kind"`
}

// TransferFile is the file as read.
type TransferFile struct {
	TransferHeader
	Transfers []Transfer // oldest first
}

// ReadTransferFile reads path. A missing file is an error (os.ErrNotExist):
// the caller says transfers are not known, never zero.
func ReadTransferFile(path string) (TransferFile, error) {
	f, err := os.Open(path)
	if err != nil {
		return TransferFile{}, err
	}
	defer f.Close()
	var out TransferFile
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64*1024), 1024*1024)
	first := true
	for n := 1; sc.Scan(); n++ {
		if len(sc.Bytes()) == 0 {
			continue
		}
		if first {
			if err := json.Unmarshal(sc.Bytes(), &out.TransferHeader); err != nil || out.ReadAt.IsZero() || out.Currency == "" {
				return TransferFile{}, fmt.Errorf("%s: line 1 is not a transfer header", path)
			}
			first = false
			continue
		}
		var l transferLine
		if err := json.Unmarshal(sc.Bytes(), &l); err != nil || l.At.IsZero() {
			return TransferFile{}, fmt.Errorf("%s: line %d is not a transfer", path, n)
		}
		out.Transfers = append(out.Transfers, Transfer{ID: l.ID, At: l.At.UTC(), Amount: l.Amount, Kind: l.Kind})
	}
	if err := sc.Err(); err != nil {
		return TransferFile{}, err
	}
	if first {
		return TransferFile{}, fmt.Errorf("%s: empty", path)
	}
	out.Transfers = SortTransfers(out.Transfers)
	return out, nil
}

// oldNotInFresh returns the file's transfers that the fresh read does not
// hold. A transfer without an id (0) is matched on its time and amount, so a
// rewrite never counts it twice; one with an id is left to SortTransfers.
func oldNotInFresh(old, fresh []Transfer) []Transfer {
	type key struct {
		at     time.Time
		amount float64
	}
	noID := map[key]bool{}
	for _, t := range fresh {
		if t.ID == 0 {
			noID[key{t.At.UTC(), t.Amount}] = true
		}
	}
	out := make([]Transfer, 0, len(old))
	for _, t := range old {
		if t.ID == 0 && noID[key{t.At.UTC(), t.Amount}] {
			continue
		}
		out = append(out, t)
	}
	return out
}

// WriteTransferFile writes a successful read of the log over [from, readAt]:
// list merged with the transfers already in path (de-duplicated by id),
// atomically. A file of another currency, or one that does not parse, is
// replaced, not merged.
func WriteTransferFile(path, currency string, list []Transfer, from, readAt time.Time) error {
	merged := append([]Transfer(nil), list...)
	if old, err := ReadTransferFile(path); err == nil && old.Currency == currency {
		merged = append(merged, oldNotInFresh(old.Transfers, list)...)
		if !old.From.IsZero() && old.From.Before(from) {
			from = old.From
		}
	} else if err != nil && !errors.Is(err, os.ErrNotExist) {
		// An unreadable file would never be rewritten: replace it with the
		// fresh read (the lookback's transfers) and say so.
		slog.Warn("transfer file unreadable; replacing it with the latest read", "path", path, "err", err)
	}
	merged = SortTransfers(merged)

	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".transfers-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	w := bufio.NewWriter(tmp)
	enc := json.NewEncoder(w)
	if err := enc.Encode(TransferHeader{ReadAt: readAt.UTC(), Currency: currency, From: from.UTC()}); err != nil {
		tmp.Close()
		return err
	}
	for _, t := range merged {
		if err := enc.Encode(transferLine{ID: t.ID, At: t.At.UTC(), Amount: t.Amount, Kind: t.Kind}); err != nil {
			tmp.Close()
			return err
		}
	}
	if err := w.Flush(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}
