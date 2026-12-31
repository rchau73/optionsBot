import { hedgeTradeDays, tradingDayOf } from "@/lib/priceChart";

// The chart's day is Deribit's: from 08:00 UTC (05:00 BRT), named by the date
// it starts — the same day the bot's daily rules and candles use.
describe("trading day", () => {
  test.each([
    ["2026-12-31T07:59:00Z", "2026-12-30"],
    ["2026-12-31T08:00:00Z", "2026-12-31"],
    ["2026-12-31T21:00:00-03:00", "2026-12-31"], // 00:00 UTC Jan 1
    ["2027-01-01T04:59:00-03:00", "2026-12-31"],
    ["2027-01-01T05:00:00-03:00", "2027-01-01"],
  ])("%s is in the trading day %s", (at, day) => {
    expect(tradingDayOf(at)).toBe(day);
  });

  test("an unreadable or zero time has no day", () => {
    expect(tradingDayOf("0001-01-01T00:00:00Z")).toBeNull();
    expect(tradingDayOf("soon")).toBeNull();
    expect(tradingDayOf(undefined)).toBeNull();
  });

  test("a trade at 22:00 BRT sits on that day's candle, one before 05:00 BRT on the day before", () => {
    const days = hedgeTradeDays([
      { at: "2026-12-30T22:00:00-03:00", side: "sell", filled_usd: 1000, price: 51000 },
      { at: "2026-12-31T04:00:00-03:00", side: "sell", filled_usd: 500, price: 51200 },
      { at: "2026-12-31T06:00:00-03:00", side: "buy", filled_usd: 200, price: 50900 },
    ]);
    expect(days.map((d) => [d.date, d.netUSD])).toEqual([
      ["2026-12-30", -1500],
      ["2026-12-31", 200],
    ]);
  });
});
