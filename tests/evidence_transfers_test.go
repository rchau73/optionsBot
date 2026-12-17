package tests

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"optionsbot/internal/account"
	"optionsbot/internal/evidence"
	"optionsbot/internal/history"
	"optionsbot/internal/orders"
)

// The weekly reconciliation nets deposits and withdrawals (#1096): the bot's
// transfer log copies each read to data/transfers.jsonl, the evidence reads
// that file and takes the week's transfers out of the gap.

// transferFile is a file read after the week covering it, in currency.
func transferFile(currency string, list ...account.Transfer) evidence.TransferInputs {
	return evidence.TransferInputs{Source: "data/btc/data/transfers.jsonl", File: &account.TransferFile{
		TransferHeader: account.TransferHeader{ReadAt: evWeek.To.Add(time.Hour), Currency: currency, From: evWeek.From.Add(-30 * 24 * time.Hour)},
		Transfers:      list}}
}

func transferAt(at time.Duration, amount float64, id int64) account.Transfer {
	return account.Transfer{At: evWeek.From.Add(at), Amount: amount, Kind: "deposit", ID: id}
}

// Scenario: a deposit week reconciles.
func TestEvidenceTransfers_ADepositWeekReconciles(t *testing.T) {
	t.Parallel()
	in := evInputs(t, nil)
	// 2 BTC, +1 deposited on day 2, the bot's own +0.1 booked by its closes.
	in.Points = []history.Point{balancePoint(time.Hour, 2, 100000, "BTC"), balancePoint(6*24*time.Hour, 3.1, 100000, "BTC")}
	in.Trades = []orders.Trade{reconClose(30*time.Hour, 0.06), reconClose(100*time.Hour, 0.04)}
	in.Transfers = transferFile("BTC", transferAt(-time.Hour, 5, 1), transferAt(50*time.Hour, 1, 2), transferAt(7*24*time.Hour, -3, 3))
	r := evidence.Build(in)
	c := r.Recon
	if !c.Known || c.Flagged || c.TransfersStatus != evidence.TransfersNetted || c.TransferCount != 1 ||
		math.Abs(c.GapPct) > 1e-9 || math.Abs(c.TransfersPct-50) > 1e-9 || c.Transfers == nil || *c.Transfers != 1 {
		t.Fatalf("reconciliation %+v", c)
	}
	md := reconSection(t, r)
	for _, want := range []string{"transfers netted: 1 (deposits and withdrawals in the exchange's log): +1.0000 BTC (+50.00 %)",
		"within the 1.0 % tolerance", "transfers.jsonl (deposits and withdrawals, netted)"} {
		if !strings.Contains(md, want) {
			t.Errorf("section lacks %q:\n%s", want, md)
		}
	}
}

// Scenario: a withdrawal and a bot error in one week.
func TestEvidenceTransfers_AWithdrawalAndABotErrorInOneWeek(t *testing.T) {
	t.Parallel()
	in := evInputs(t, nil)
	// 2 BTC − 0.5 withdrawn + 0.05 booked + a 0.1 close the journal missed = 1.65.
	in.Points = []history.Point{balancePoint(time.Hour, 2, 100000, "BTC"), balancePoint(6*24*time.Hour, 1.65, 100000, "BTC")}
	in.Trades = []orders.Trade{reconClose(30*time.Hour, 0.05)}
	in.Transfers = transferFile("BTC", account.Transfer{At: evWeek.From.Add(40 * time.Hour), Amount: -0.5, Kind: "withdrawal", ID: 9})
	c := evidence.Build(in).Recon
	if !c.Flagged || c.TransferCount != 1 || math.Abs(*c.Gap-0.1) > 1e-12 || math.Abs(c.GapPct-5) > 1e-9 {
		t.Fatalf("the gap is not the missing close alone: %+v", c)
	}
	if slices.Contains(c.Causes, evidence.ReconcileCauseTransfers) || !slices.Contains(c.Causes, "a position the bot's book missed") {
		t.Errorf("a netted week still names transfers as a cause: %q", c.Causes)
	}
}

// Scenario: transfers are not known — no file, an unreadable one, or one
// read before the week ended: the old cause stays and no zero is shown.
func TestEvidenceTransfers_TransfersAreNotKnown(t *testing.T) {
	t.Parallel()
	stale := transferFile("BTC")
	stale.File.ReadAt = evWeek.From.Add(24 * time.Hour)
	late := transferFile("BTC")
	late.File.From = evWeek.From.Add(24 * time.Hour)
	for name, tc := range map[string]struct {
		tr   evidence.TransferInputs
		note string
	}{
		"missing":    {evidence.LoadTransfers(filepath.Join(t.TempDir(), "transfers.jsonl"), func(string, ...any) {}), "transfer file not read: open"},
		"unreadable": {evidence.TransferInputs{Err: "line 2 is not a transfer"}, "transfer file not read: line 2"},
		"none":       {evidence.TransferInputs{}, "no transfer file"},
		"stale":      {stale, "last read"},
		"late":       {late, "covers from"},
		"other unit": {transferFile("ETH"), "the transfers are in ETH, the balance in BTC"},
	} {
		in := evInputs(t, nil)
		in.Points = []history.Point{balancePoint(time.Hour, 2, 100000, "BTC"), balancePoint(6*24*time.Hour, 3, 100000, "BTC")}
		in.Trades = nil
		in.Transfers = tc.tr
		r := evidence.Build(in)
		c := r.Recon
		if c.TransfersStatus != evidence.TransfersNotKnown || !strings.Contains(c.TransfersNote, tc.note) || c.Transfers != nil ||
			!c.Flagged || math.Abs(c.GapPct-50) > 1e-9 || !slices.Contains(c.Causes, evidence.ReconcileCauseTransfers) {
			t.Errorf("%s: %+v", name, c)
		}
		data, _ := json.Marshal(c)
		if strings.Contains(string(data), `"transfers":`) {
			t.Errorf("%s: JSON carries a transfer amount: %s", name, data)
		}
		md := reconSection(t, r)
		if !strings.Contains(md, "transfers not known (") || strings.Contains(md, "transfers netted") {
			t.Errorf("%s: section:\n%s", name, md)
		}
	}
}

// Scenario: live account — percentages and counts only.
func TestEvidenceTransfers_LiveAccount(t *testing.T) {
	t.Parallel()
	in := evInputs(t, nil)
	in.Account = evidence.AccountLive
	in.Trades = nil
	in.Points = []history.Point{balancePoint(time.Hour, 2, 100000, "BTC"), balancePoint(6*24*time.Hour, 3, 100000, "BTC")}
	in.Transfers = transferFile("BTC", transferAt(50*time.Hour, 1, 2))
	r := evidence.Build(in)
	c := r.Recon
	if c.Transfers != nil || c.TransferCount != 1 || math.Abs(c.TransfersPct-50) > 1e-9 || c.Flagged {
		t.Fatalf("reconciliation %+v", c)
	}
	data, _ := json.Marshal(c)
	if strings.Contains(string(data), `"transfers":`) || strings.Contains(string(data), `"gap":`) {
		t.Errorf("JSON carries an amount: %s", data)
	}
	md := reconSection(t, r)
	if strings.Contains(md, " BTC") || !strings.Contains(md, "transfers netted: 1, +50.00 % of the starting balance") {
		t.Errorf("section:\n%s", md)
	}
}

// Scenario: a USDC bot nets in USDC, never through the coin's spot; a coin
// moved into a USD (cross collateral) balance is valued at its spot.
func TestEvidenceTransfers_AUSDCBot(t *testing.T) {
	t.Parallel()
	in := evInputs(t, nil)
	in.Trades = nil
	in.Points = []history.Point{balancePoint(time.Hour, 10000, 150, "USDC"), balancePoint(6*24*time.Hour, 11000, 150, "USDC")}
	in.Transfers = transferFile("USDC", transferAt(50*time.Hour, 1000, 2))
	r := evidence.Build(in)
	c := r.Recon
	if c.Unit != "USDC" || c.Transfers == nil || *c.Transfers != 1000 || c.Flagged || math.Abs(c.GapPct) > 1e-9 {
		t.Fatalf("USDC reconciliation %+v", c)
	}
	if md := reconSection(t, r); !strings.Contains(md, "+1000.0000 USDC (+10.00 %)") {
		t.Errorf("section:\n%s", md)
	}

	usd := evidence.BuildReconciliationWith([]history.Point{balancePoint(0, 200000, 100000, "USD"), balancePoint(48*time.Hour, 300000, 100000, "USD")},
		nil, transferFile("BTC", transferAt(time.Hour, 1, 2)), evWeek, "", "h", "j")
	if usd.Transfers == nil || *usd.Transfers != 100000 || usd.Flagged {
		t.Errorf("a BTC deposit into a USD balance: %+v", usd)
	}
}

// The track record and trend carry the netted gap; an older report reads
// not measured, never recomputed.
func TestEvidenceTransfers_WeekRowAndTrend(t *testing.T) {
	t.Parallel()
	in := evInputs(t, nil)
	in.Points = []history.Point{balancePoint(time.Hour, 2, 100000, "BTC"), balancePoint(6*24*time.Hour, 3, 100000, "BTC")}
	in.Trades = nil
	in.Transfers = transferFile("BTC", transferAt(50*time.Hour, 1, 2))
	netted := evidence.Build(in)
	older := netted
	older.Week, older.From, older.To = "2026-W43", netted.From.AddDate(0, 0, 7), netted.To.AddDate(0, 0, 7)
	older.Recon.TransfersStatus, older.Recon.TransferCount = "", 0

	tr := evidence.BuildTrend("mvp", "btc", "w", []evidence.Report{netted, older}, nil)
	if len(tr.Weeks) != 2 || tr.Weeks[0].ReconGapPct == nil || *tr.Weeks[0].ReconGapPct != 0 || tr.Weeks[0].ReconTransfers != "transfers netted: 1" ||
		tr.Weeks[1].ReconGapPct != nil || !slices.Contains(tr.Weeks[1].NotMeasured, "recon") {
		t.Fatalf("rows %+v", tr.Weeks)
	}
	var b strings.Builder
	if err := evidence.WriteTrendMarkdown(&b, tr); err != nil {
		t.Fatal(err)
	}
	md := b.String()
	for _, want := range []string{"| Reconciliation gap % |", "+0.00 · transfers netted: 1", "Reconciliation gap: the account's balance change"} {
		if !strings.Contains(md, want) {
			t.Errorf("trend lacks %q:\n%s", want, md)
		}
	}
	pack := evidence.BuildPack(evidence.PackInputs{Env: "mvp", Bot: "btc", Trend: &tr, TrendPath: "trend.json"})
	var found bool
	for _, s := range pack.Sections {
		if s.Title != "Account reconciliation" {
			continue
		}
		found = true
		if len(s.Figures) != 2 || s.Figures[0].Display != "+0.00 % · transfers netted: 1" || s.Figures[1].Display != evidence.NotMeasured {
			t.Errorf("pack figures %+v", s.Figures)
		}
	}
	if !found {
		t.Errorf("no pack reconciliation section")
	}
}

// The bot-side writer (#1096 review): TransferLog.Refresh with WithFile, the
// path cmd/bot wires, writes the file the evidence reads; a later read merges
// by id; a failed read leaves the file as it was and keeps the error; without
// WithFile nothing is written.
func TestEvidenceTransfers_TransferLogWritesTheFile(t *testing.T) {
	t.Parallel()
	t0 := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	dep := account.Transfer{At: t0.Add(time.Hour), Amount: 1, Kind: "deposit", ID: 1}
	wd := account.Transfer{At: t0.Add(30 * time.Hour), Amount: -0.5, Kind: "withdrawal", ID: 2}
	for _, tc := range []struct {
		name     string
		withFile bool
		reads    []fakeTransfers // one Refresh each, an hour apart
		want     []int64         // ids in the file, oldest first; nil = no file
		wantRead int             // the read whose time the header carries (index into reads)
		wantErr  bool            // Status().Error set after the last read
	}{
		{name: "a read writes the file", withFile: true, reads: []fakeTransfers{{list: []account.Transfer{dep}}}, want: []int64{1}},
		{name: "a second read merges by id", withFile: true,
			reads: []fakeTransfers{{list: []account.Transfer{dep}}, {list: []account.Transfer{wd, dep}}}, want: []int64{1, 2}, wantRead: 1},
		{name: "a failed read leaves the file", withFile: true,
			reads: []fakeTransfers{{list: []account.Transfer{dep}}, {err: os.ErrDeadlineExceeded}}, want: []int64{1}, wantErr: true},
		{name: "no file without WithFile", reads: []fakeTransfers{{list: []account.Transfer{dep}}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			path := filepath.Join(t.TempDir(), "data", "transfers.jsonl")
			src := &fakeTransfers{}
			l := account.NewTransferLog(src, "BTC")
			if tc.withFile {
				l = l.WithFile(path)
			}
			for i, r := range tc.reads {
				*src = r
				l.Refresh(context.Background(), t0.Add(time.Duration(48+i)*time.Hour))
			}
			if st := l.Status(); (st.Error != "") != tc.wantErr || !st.Known {
				t.Errorf("status %+v", st)
			}
			f, err := account.ReadTransferFile(path)
			if tc.want == nil {
				if !errors.Is(err, os.ErrNotExist) {
					t.Fatalf("a file was written: %+v %v", f, err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			var ids []int64
			for _, tr := range f.Transfers {
				ids = append(ids, tr.ID)
			}
			readAt := t0.Add(time.Duration(48+tc.wantRead) * time.Hour)
			if f.Currency != "BTC" || !f.ReadAt.Equal(readAt) || !slices.Equal(ids, tc.want) {
				t.Errorf("file %+v, ids %v, want %v read at %v", f, ids, tc.want, readAt)
			}
		})
	}
}

// A transfer without an id is not counted twice when the file is rewritten
// (#1096 review); a different one at another time stays.
func TestEvidenceTransfers_TransferFileKeepsANoIDTransferOnce(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "transfers.jsonl")
	t0 := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	noID := account.Transfer{At: t0.Add(time.Hour), Amount: 0.2, Kind: "transfer"}
	other := account.Transfer{At: t0.Add(2 * time.Hour), Amount: 0.2, Kind: "transfer"}
	for i, list := range [][]account.Transfer{{noID}, {noID}, {noID, other}} {
		if err := account.WriteTransferFile(path, "BTC", list, t0, t0.Add(time.Duration(3+i)*time.Hour)); err != nil {
			t.Fatal(err)
		}
	}
	f, err := account.ReadTransferFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(f.Transfers) != 2 || !f.Transfers[0].At.Equal(noID.At) || !f.Transfers[1].At.Equal(other.At) {
		t.Errorf("transfers %+v", f.Transfers)
	}
}

// The transfer file: written by the bot's transfer log, merged by id,
// read back oldest first; one that does not parse is an error.
func TestEvidenceTransfers_TransferFile(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "data", "transfers.jsonl")
	t0 := time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)
	if err := account.WriteTransferFile(path, "BTC", []account.Transfer{{At: t0.Add(time.Hour), Amount: 1, Kind: "deposit", ID: 1}}, t0, t0.Add(2*time.Hour)); err != nil {
		t.Fatal(err)
	}
	// A later read whose lookback no longer holds transfer 1 keeps it.
	later := t0.Add(48 * time.Hour)
	if err := account.WriteTransferFile(path, "BTC", []account.Transfer{{At: t0.Add(30 * time.Hour), Amount: -0.5, Kind: "withdrawal", ID: 2},
		{At: t0.Add(30 * time.Hour), Amount: -0.5, Kind: "withdrawal", ID: 2}}, t0.Add(24*time.Hour), later); err != nil {
		t.Fatal(err)
	}
	f, err := account.ReadTransferFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if f.Currency != "BTC" || !f.ReadAt.Equal(later) || !f.From.Equal(t0) || len(f.Transfers) != 2 ||
		f.Transfers[0].ID != 1 || f.Transfers[1].Amount != -0.5 {
		t.Errorf("file %+v", f)
	}
	if tr := evidence.LoadTransfers(path, func(string, ...any) {}); tr.File == nil || tr.Err != "" {
		t.Errorf("load %+v", tr)
	}

	if err := os.WriteFile(path, []byte("not json\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if tr := evidence.LoadTransfers(path, func(string, ...any) {}); tr.File != nil || tr.Err == "" {
		t.Errorf("an unreadable file is read: %+v", tr)
	}
	// The transfer log replaces an unreadable file rather than never writing again.
	if err := account.WriteTransferFile(path, "BTC", nil, t0, later); err != nil {
		t.Fatal(err)
	}
	if f, err := account.ReadTransferFile(path); err != nil || len(f.Transfers) != 0 {
		t.Errorf("replaced file %+v %v", f, err)
	}
}
