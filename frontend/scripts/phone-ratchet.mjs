#!/usr/bin/env node
// The phone ratchet (#1116): compares the figures of the last `npm run
// test:phone` with the `ratchet` section of e2e/phone-baseline.json and fails
// when a screen got worse. Run it through scripts/phone_ratchet.sh:
//
//   bash scripts/phone_ratchet.sh            check (CI runs it after the phone check)
//   bash scripts/phone_ratchet.sh --update   write better values and new screens (locally only)
//
// The rules live in e2e/ratchet.js (tested there); this only reads and writes files.
import fs from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";

// lib/ and e2e/ have no "type": "module" (Next.js and Playwright resolve them), so node
// warns once per file that it parsed ES module syntax there: harmless, kept off the output.
process.removeAllListeners("warning");
process.on("warning", (w) => {
  if (w.code !== "MODULE_TYPELESS_PACKAGE_JSON") console.error(w.toString());
});
const { RATCHET_REPORTS, runRatchet } = await import("../e2e/ratchet.js");

const frontend = path.resolve(path.dirname(fileURLToPath(import.meta.url)), "..");
const args = process.argv.slice(2);
const unknown = args.filter((a) => a !== "--update");
if (unknown.length) {
  console.error(`phone ratchet: unknown argument ${unknown.join(" ")} (use --update)`);
  process.exit(2);
}

const readJSON = (file) => (fs.existsSync(file) ? JSON.parse(fs.readFileSync(file, "utf8")) : undefined);
const reports = Object.fromEntries(Object.entries(RATCHET_REPORTS).map(([key, file]) => [key, readJSON(path.join(frontend, file))]));
const baselineFile = path.join(frontend, "e2e", "phone-baseline.json");
const baseline = readJSON(baselineFile) ?? {};

const { code, out, baseline: next } = runRatchet({ reports, baseline, update: args.includes("--update"), ci: Boolean(process.env.CI) });
if (next) fs.writeFileSync(baselineFile, `${JSON.stringify(next, null, 2)}\n`);
for (const line of out) (code === 0 ? console.log : console.error)(line);
process.exitCode = code;
