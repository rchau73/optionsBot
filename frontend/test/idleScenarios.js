import fs from "fs";
import path from "path";
import { IDLE_WORDS } from "@/lib/idleWords";

// #975 (epic E3): the frozen demo scenario idle for each reason the API can
// give. /api/summary's idle (internal/api/idle.go IdleOf) is any reason of
// IDLE_WORDS except the skips IdleOf never reports (notIdleSkips), read from
// the Go source so a reason moved in or out there moves here too.

/** The strategy.Skip* constant names of internal/api/idle.go's notIdleSkips, as their journal words. */
export function notIdleReasons() {
  const root = path.join(process.cwd(), "..");
  const idleGo = fs.readFileSync(path.join(root, "internal", "api", "idle.go"), "utf8");
  const block = idleGo.match(/var notIdleSkips = map\[string\]bool\{([\s\S]*?)\n\}/);
  if (!block) throw new Error("internal/api/idle.go: notIdleSkips not found");
  const names = [...block[1].matchAll(/strategy\.(Skip\w+)/g)].map((m) => m[1]);
  const words = {};
  const dir = path.join(root, "internal", "strategy");
  for (const f of fs.readdirSync(dir).filter((n) => n.endsWith(".go"))) {
    for (const m of fs.readFileSync(path.join(dir, f), "utf8").matchAll(/^\s*(?:const\s+)?(Skip[A-Z]\w*)\s*=\s*"(\w+)"/gm)) words[m[1]] = m[2];
  }
  return names.map((n) => {
    if (!words[n]) throw new Error(`strategy.${n} has no value in internal/strategy`);
    return words[n];
  });
}

/** Every reason /api/summary may give as idle, sorted. */
export function idleReasons() {
  const not = new Set(notIdleReasons());
  return Object.keys(IDLE_WORDS)
    .filter((r) => !not.has(r))
    .sort();
}

/** A bot whose summary is idle for reason, with a journal line behind it (so Why? is offered). */
export function withIdle(bot, reason) {
  const idle = { ...bot.summary.idle, reason, blocked: reason === "halted" || Boolean(bot.summary.idle?.blocked), plain: "No new strangle.", detail: `${reason} (demo)` };
  return { ...bot, summary: { ...bot.summary, idle } };
}
