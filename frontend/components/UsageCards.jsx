import ActivationCard from "./ActivationCard";
import Badge from "./Badge";
import Panel from "./Panel";
import {
  BELL_ABSENT,
  COHORT_NOT_JUDGED,
  COHORT_TOO_FEW,
  FIRST_ANSWERS_TARGET_MS,
  LAPSED_LOOKBACK_WEEKS,
  NPS_MIN_ANSWERS,
  SMALL_SAMPLE,
  attentionItems,
  bellView,
  cohortCaption,
  cohortView,
  countRows,
  lapsedView,
  minutesText,
  neverOpenedScreens,
  pctText,
  total,
} from "@/lib/analytics/usageView";
import { ENGAGEMENT_ABSENT, engagementView } from "@/lib/engagementAlert";
import { formatDateTime } from "@/lib/format";

// The admin Analytics page's body (#445): "Needs your attention", the eight
// cards of the event plan's questions (Q1–Q8) and the data behind them, all
// read from one weekly usage report (internal/usage/report.go). Counts of
// people and actions only: the report carries no id, name, amount or text.

const TAG_TONE = { DROP: "bad", FLAG: "warn", NEVER: "muted", OK: "good" };
// A cohort's curve (#607): the status is in words, the tone only repeats it.
const CURVE_TONE = { flattening: "good", falling: "bad", rising: "neutral", [COHORT_TOO_FEW]: "muted", [COHORT_NOT_JUDGED]: "muted" };

/** A text tag: colour is never the only signal. */
export function Tag({ tag }) {
  return <Badge tone={TAG_TONE[tag] ?? "neutral"}>{tag}</Badge>;
}

/** A small two-column table of a count map, most first; "none" when empty. */
function Counts({ caption, rows, head = "Count" }) {
  if (!rows.length) return <p className="text-sm text-muted">{caption}: none</p>;
  return (
    <table className="w-full text-sm">
      <caption className="text-left text-xs uppercase tracking-wide text-muted">{caption}</caption>
      <thead className="sr-only">
        <tr>
          <th scope="col">Value</th>
          <th scope="col">{head}</th>
        </tr>
      </thead>
      <tbody>
        {rows.map(([k, v]) => (
          <tr key={k} className="border-t border-line/60">
            <td className="py-0.5">{k}</td>
            <td className="py-0.5 text-right tabular-nums">{v}</td>
          </tr>
        ))}
      </tbody>
    </table>
  );
}

/** One figure with its label. */
function Figure({ label, value }) {
  return (
    <div>
      <div className="text-xs text-muted">{label}</div>
      <div className="text-lg font-semibold tabular-nums">{value}</div>
    </div>
  );
}

function Card({ q, title, children }) {
  return (
    <Panel title={`${q} · ${title}`}>
      <div className="space-y-3">{children}</div>
    </Panel>
  );
}

const ENGAGEMENT_TONE = { DROP: "bad", OK: "good", RECOVERED: "good", "TOO FEW": "muted" };

/**
 * "Alerts" (#1113): the report's engagement alerts, above everything else —
 * each metric tagged in words (DROP, RECOVERED, OK, TOO FEW) with its two
 * figures and the weeks, then the rule the report judged them on.
 */
export function EngagementAlerts({ report }) {
  const v = engagementView(report);
  return (
    <Panel title="Alerts">
      {!v ? (
        <p className="text-sm text-muted">{ENGAGEMENT_ABSENT}</p>
      ) : (
        <div className="space-y-2">
          <p className="text-sm">
            {v.alerts ? `${v.alerts} ${v.alerts === 1 ? "figure" : "figures"} fell past the threshold.` : "No figure fell past the threshold."}
            {v.recovered ? ` ${v.recovered} recovered since last week.` : ""}
          </p>
          <ul className="space-y-1 text-sm">
            {v.rows.map((r) => (
              <li key={r.metric} className="flex items-start gap-2">
                <Badge tone={ENGAGEMENT_TONE[r.tag] ?? "neutral"}>{r.tag}</Badge>
                <span>{r.text}</span>
              </li>
            ))}
          </ul>
          <p className="text-xs text-muted">Rule: {v.rule}</p>
        </div>
      )}
    </Panel>
  );
}

/** "Needs your attention": every item tagged, or one "Nothing dropped" line. */
export function Attention({ report }) {
  const items = attentionItems(report);
  return (
    <Panel title="Needs your attention">
      {items.length ? (
        <ul className="space-y-1 text-sm">
          {items.map((i) => (
            <li key={`${i.tag}:${i.text}`} className="flex items-start gap-2">
              <Tag tag={i.tag} />
              <span>{i.text}</span>
            </li>
          ))}
        </ul>
      ) : (
        <p className="flex items-center gap-2 text-sm">
          <Tag tag="OK" />
          Nothing dropped, nothing flagged, every screen and panel opened.
        </p>
      )}
    </Panel>
  );
}

/**
 * "Stopped coming back" (#569): people who visited in the weeks before and
 * not this week, by weeks away and role. DROP when the drop check raised the
 * lapsed share, OK otherwise; under SMALL_SAMPLE people in the base, a note
 * instead of a share. Absent from a report written before #569.
 */
export function Lapsed({ report }) {
  const v = lapsedView(report);
  const intro = `People who visited in the last ${LAPSED_LOOKBACK_WEEKS} weeks and did not visit this week.`;
  if (!v) {
    return (
      <Panel title="Stopped coming back">
        <p className="text-sm text-muted">Not in this report (written before #569).</p>
      </Panel>
    );
  }
  return (
    <Panel title="Stopped coming back">
      <div className="space-y-3">
        <p className="text-sm text-muted">{intro}</p>
        <div className="grid grid-cols-2 gap-3">
          <Figure label="Stopped coming back" value={`${v.users} of ${v.base}`} />
          <Figure label="Share" value={v.tooFew ? "—" : pctText(v.share)} />
        </div>
        {v.tooFew ? (
          <p className="text-sm">
            Small sample: {v.base} {v.base === 1 ? "person" : "people"} visited in those weeks, under {SMALL_SAMPLE}. No share is given and no drop is raised.
          </p>
        ) : (
          <p className="flex flex-wrap items-center gap-2 text-sm">
            <Tag tag={v.rising ? "DROP" : "OK"} />
            {v.rising ? "The share rose against the weeks before: see Needs your attention." : "The share did not rise against the weeks before."}
          </p>
        )}
        {v.users === 0 ? (
          <p className="text-sm text-muted">No one stopped coming back: everyone who visited in those weeks came back this week.</p>
        ) : (
          <>
            <Counts caption="By weeks since the last visit" rows={v.weeksAway} head="People" />
            <Counts caption="By role at the last visit" rows={v.byRole} head="People" />
          </>
        )}
      </div>
    </Panel>
  );
}

function Active({ a }) {
  const max = Math.max(1, ...a.days.map((d) => d.users));
  const summary = `Active people per day: ${a.days.map((d) => `${d.day} ${d.users}`).join(", ")}`;
  return (
    <Card q="Q1" title="Who is active">
      <div role="img" aria-label={summary} className="flex h-20 items-end gap-1">
        {a.days.map((d) => (
          <div key={d.day} className="flex flex-1 flex-col items-center justify-end gap-0.5">
            <span className="text-[10px] tabular-nums text-muted">{d.users}</span>
            <div className="w-full rounded-t bg-testnet/70" style={{ height: `${(60 * d.users) / max}px` }} />
            <span className="text-[10px] text-muted">{d.day.slice(5)}</span>
          </div>
        ))}
      </div>
      <div className="grid grid-cols-2 gap-3">
        <Figure label="This week" value={a.week.users} />
        <Figure label="Last 30 days" value={a.month.users} />
      </div>
      <Counts caption="This week by role" rows={countRows(a.week.by_role)} head="People" />
    </Card>
  );
}

function Cohorts({ cohorts }) {
  const { rows, offsets, empty } = cohortView(cohorts);
  if (!rows.length) {
    return (
      <Card q="Q2" title="Do they come back">
        <p className="text-sm text-muted">No one had a first session in these weeks.</p>
      </Card>
    );
  }
  return (
    <Card q="Q2" title="Do they come back">
      {/* Below 480 px the 12 weeks scroll inside this box, never the page (E12). */}
      <div className="max-w-full overflow-x-auto">
        <table className="w-full text-sm">
          <caption className="sr-only">{cohortCaption(rows)}</caption>
          <thead>
            <tr className="text-xs text-muted">
              <th scope="col" className="text-left font-normal">
                First week
              </th>
              <th scope="col" className="text-right font-normal">
                People
              </th>
              {offsets.map((o) => (
                <th key={o} scope="col" className="text-right font-normal">
                  +{o}
                </th>
              ))}
              <th scope="col" className="pl-2 text-left font-normal">
                Curve
              </th>
            </tr>
          </thead>
          <tbody>
            {rows.map((c) => (
              <tr key={c.week} className="border-t border-line/60">
                <th scope="row" className="whitespace-nowrap py-0.5 pr-2 text-left font-normal">
                  {c.week}
                </th>
                <td className="text-right tabular-nums">{c.users}</td>
                {offsets.map((o) => {
                  const r = (c.retained ?? []).find((x) => x.offset === o);
                  const pct = r?.pct;
                  return (
                    <td
                      key={o}
                      className="whitespace-nowrap pl-2 text-right tabular-nums"
                      style={typeof pct === "number" ? { backgroundColor: `rgb(56 189 248 / ${(0.05 + (0.45 * pct) / 100).toFixed(2)})` } : undefined}
                    >
                      {r ? `${pctText(pct)} (${r.users})` : "—"}
                    </td>
                  );
                })}
                <td className="whitespace-nowrap pl-2">
                  <Badge tone={CURVE_TONE[c.status] ?? "muted"}>{c.status}</Badge>
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
      {empty.length ? <p className="text-xs text-muted">Weeks with no first session, left out: {empty.join(", ")}</p> : null}
    </Card>
  );
}

function Panels({ p, report }) {
  const never = neverOpenedScreens(report);
  return (
    <Card q="Q3" title="What is opened">
      <Counts caption="Views per screen" rows={countRows(p.screens).filter(([k]) => k !== "login")} head="Views" />
      {never.length ? (
        <p className="flex flex-wrap items-center gap-2 text-sm">
          <Tag tag="NEVER" /> screens: {never.join(", ")}
        </p>
      ) : null}
      <Counts caption="Panels expanded" rows={countRows(p.opens)} head="Opens" />
      {p.never_opened?.length ? (
        <p className="flex flex-wrap items-center gap-2 text-sm">
          <Tag tag="NEVER" /> panels: {p.never_opened.join(", ")}
        </p>
      ) : null}
      <Bell report={report} />
    </Card>
  );
}

/** The notification bell inside Q3 (#1005): one line per week as the report wrote its figures. */
function Bell({ report }) {
  const v = bellView(report);
  const caption = <h3 className="text-xs uppercase tracking-wide text-muted">Notification bell</h3>;
  if (!v) {
    return (
      <div>
        {caption}
        <p className="text-sm text-muted">{BELL_ABSENT}</p>
      </div>
    );
  }
  return (
    <div>
      {caption}
      <ul className="space-y-1 text-sm">
        {v.weeks.map((w) => (
          <li key={w.week}>
            <strong className="font-medium">{w.week}</strong>: {w.text}
            {w.tooFew ? (
              <>
                {" "}
                <Badge tone="muted">too few to judge</Badge> under {v.minUsers} active people: counts only, no shares
              </>
            ) : null}
          </li>
        ))}
      </ul>
      {v.needsYou ? <p className="text-sm text-muted">Needs you items acted on within 7 days: {v.needsYou}</p> : null}
    </div>
  );
}

function FirstAnswers({ f }) {
  const median = f.median_elapsed_ms;
  const within = typeof median === "number" ? median <= FIRST_ANSWERS_TARGET_MS : null;
  return (
    <Card q="Q4" title="First answers">
      <div className="grid grid-cols-2 gap-3">
        <Figure label="Found in the first session" value={`${f.with_answers} of ${f.first_sessions}`} />
        <Figure label="Share" value={pctText(f.pct)} />
      </div>
      <p className="flex flex-wrap items-center gap-2 text-sm">
        Median time {minutesText(median)} against the {FIRST_ANSWERS_TARGET_MS / 60000}-minute target
        {within === null ? null : <Tag tag={within ? "OK" : "DROP"} />}
        {within === false ? <span>over the target</span> : null}
      </p>
    </Card>
  );
}

function Help({ h, a }) {
  return (
    <Card q="Q5" title="Help and the assistant">
      <div className="grid grid-cols-3 gap-3">
        <Figure label="Tips opened" value={total(h?.tips)} />
        <Figure label="Videos played" value={total(h?.videos_played)} />
        <Figure label="Helped" value={h ? `${pctText(h.helped_pct)} (${h.helped} of ${h.answers})` : "—"} />
      </div>
      {a ? (
        <>
          <Counts caption="Assistant replies by kind" rows={countRows(a.answers)} head="Replies" />
          <p className="flex items-center gap-2 text-sm">
            {a.flagged > 0 ? <Tag tag="FLAG" /> : null}
            Flagged answers: {a.flagged}
          </p>
        </>
      ) : (
        <p className="text-sm text-muted">The assistant is not in this report.</p>
      )}
    </Card>
  );
}

function Funnels({ mc, rb }) {
  return (
    <Card q="Q6" title="Manual close and rebalance">
      <table className="w-full text-sm">
        <caption className="text-left text-xs uppercase tracking-wide text-muted">Manual close</caption>
        <thead className="sr-only">
          <tr>
            <th scope="col">Step</th>
            <th scope="col">Count</th>
          </tr>
        </thead>
        <tbody>
          {[
            ["Dialog opened", mc.opened],
            ["… allowed", mc.opened_allowed],
            ["Cancelled", mc.cancelled],
            ["Confirmed", mc.confirmed],
            ["… last leg", mc.confirmed_last_leg],
          ].map(([k, v]) => (
            <tr key={k} className="border-t border-line/60">
              <td className="py-0.5">{k}</td>
              <td className="text-right tabular-nums">{v}</td>
            </tr>
          ))}
        </tbody>
      </table>
      <Counts caption="Manual-close results" rows={countRows(mc.results)} />
      <Counts caption="Rebalance previewed" rows={countRows(rb.previewed)} />
      <Counts caption="Rebalance confirmed" rows={countRows(rb.confirmed)} />
    </Card>
  );
}

function Trust({ t }) {
  return (
    <Card q="Q7" title="Trust">
      <Counts caption="Stale data shown, per source" rows={countRows(t.stale)} />
      <Counts caption="Signed out, per reason" rows={countRows(t.signed_out)} />
    </Card>
  );
}

function Survey({ s }) {
  if (!s) {
    return (
      <Card q="Q8" title="Why they stay or leave">
        <p className="text-sm text-muted">No survey answers yet.</p>
      </Card>
    );
  }
  const n = s.nps;
  const absent = (m) => (m === undefined ? <p className="text-sm text-muted">Not in this report (written before #445).</p> : null);
  return (
    <Card q="Q8" title="Why they stay or leave">
      <div className="grid grid-cols-2 gap-3">
        <Figure
          label="NPS"
          value={typeof n.score === "number" ? Math.round(n.score) : `Not scored: ${n.answers} of ${NPS_MIN_ANSWERS} answers`}
        />
        <Figure label="Promoters · passives · detractors" value={`${n.promoters} · ${n.passives} · ${n.detractors}`} />
      </div>
      {absent(s.why_best) ?? <Counts caption="What we do best (9–10)" rows={countRows(s.why_best)} head="Answers" />}
      {absent(s.why_improve) ?? <Counts caption="What to improve first (0–8)" rows={countRows(s.why_improve)} head="Answers" />}
      <Counts caption="Exit reasons" rows={countRows(s.exit_reasons)} head="Answers" />
    </Card>
  );
}

/**
 * The eight cards and "Stopped coming back", two columns on a desktop and one
 * on a phone. While the lapsed share rises that card sits under "Needs your
 * attention" instead (UsageAnalytics), so it is not repeated here.
 */
export function QuestionCards({ report }) {
  const rising = lapsedView(report)?.rising;
  return (
    <div className="grid grid-cols-1 gap-4 lg:grid-cols-2">
      <Active a={report.active} />
      <Cohorts cohorts={report.cohorts ?? []} />
      {rising ? null : <Lapsed report={report} />}
      <ActivationCard report={report} />
      <Panels p={report.panels} report={report} />
      <FirstAnswers f={report.first_answers} />
      <Help h={report.help} a={report.assistant} />
      <Funnels mc={report.manual_close} rb={report.rebalance} />
      <Trust t={report.trust} />
      <Survey s={report.survey} />
    </div>
  );
}

/** "Data behind this page": the report file and time, accepted and rejected events, consent counts, the week not reported yet. */
export function DataBehind({ data }) {
  const r = data.report;
  const src = r?.source;
  const c = data.consent;
  return (
    <Panel title="Data behind this page">
      <ul className="space-y-1 text-sm">
        {data.file ? (
          <li>
            Report <code>{data.file}</code>, written {formatDateTime(data.written_at)} from <code>{src?.file?.split("/").pop() || "events.jsonl"}</code>.
          </li>
        ) : null}
        {src ? (
          <li>
            Events accepted: {src.accepted} ({r.events_in_week} in the week); lines rejected: {src.rejected_total}.
          </li>
        ) : null}
        <li>
          {c
            ? `Analytics answers: ${c.yes} yes, ${c.no} no, ${c.unasked} not asked yet.`
            : "Analytics answers: counted from this monitor's own users only; open the other environment's monitor to see its own."}
        </li>
        {data.current_week && !data.weeks?.includes(data.current_week) ? (
          <li>This week ({data.current_week}) isn&apos;t in a report yet: the report is written on Monday for the week before.</li>
        ) : null}
      </ul>
    </Panel>
  );
}
