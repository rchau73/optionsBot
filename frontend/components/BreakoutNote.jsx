import { BREAKOUT_COLOR } from "@/lib/breakout";

/**
 * Under a price chart, the breakout hedge in words (#1036): its side, what
 * would flip it and how far spot is from it, or why its lines are not shown.
 * view: breakoutView's answer; null draws nothing (hedge off, delta method).
 */
export default function BreakoutNote({ view }) {
  if (!view) return null;
  if (view.unknown) {
    return (
      <p data-testid="breakout-note" className="text-xs text-muted">
        {view.unknown}
      </p>
    );
  }
  return (
    <p data-testid="breakout-note" className="flex gap-2 text-xs text-slate-200">
      <span aria-hidden="true" className="mt-1.5 inline-block w-4 shrink-0 border-t-2" style={{ borderColor: BREAKOUT_COLOR, borderTopStyle: "dashed" }} />
      <span>{view.text}</span>
    </p>
  );
}
