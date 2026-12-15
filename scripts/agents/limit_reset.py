"""limit_reset.py — when a Claude usage limit resets, read from the run's output (#943).

    python3 limit_reset.py <output file>   → prints the reset time (epoch seconds), or nothing

limit_lib.sh note_limit calls it and, when it prints a time, pauses new Claude
runs until then instead of the fixed 30 minutes. 2026-11-24: a limit lasted
~7 h, and the fixed pause let one Reviewer run every ~34 min hit it again —
15 `skipped_limit` runs, 33 % of the review agent's week (#943).

Wordings read (any case; the first one found wins):
    You've hit your weekly limit · resets 11pm (America/Sao_Paulo)
    5-hour limit reached ∙ resets 3:30am
    Your limit will reset at 10am (Europe/London)
    … resets Nov 25, 9am (America/Sao_Paulo)
    Claude AI usage limit reached|1764000000          (the older CLI: an epoch)

A time without a date is its next occurrence after now; without a time zone it
is the Mac's local time (the CLI prints local times). A time more than 8 days
away is not trusted (nothing printed: the fixed pause applies). The reset gets
RESET_MARGIN_SEC more, so the first run after it does not race the reset.
Pure: `reset_at` takes `now`.
"""
import datetime as dt
import re
import sys

try:
    from zoneinfo import ZoneInfo, ZoneInfoNotFoundError
except ImportError:  # Python < 3.9: only the zone-less forms are read
    ZoneInfo = None
    ZoneInfoNotFoundError = Exception

RESET_MARGIN_SEC = 120
MAX_AHEAD = dt.timedelta(days=8)

MONTHS = ("jan", "feb", "mar", "apr", "may", "jun", "jul", "aug", "sep", "oct", "nov", "dec")

_RESET = re.compile(
    r"resets?\s+(?:at\s+)?"
    r"(?:(?P<mon>jan|feb|mar|apr|may|jun|jul|aug|sep|oct|nov|dec)[a-z]*\.?\s+(?P<day>\d{1,2})(?:st|nd|rd|th)?,?\s+(?:at\s+)?)?"
    # a time needs am/pm or minutes, so "resets 5 cards" is not a time
    r"(?P<h>\d{1,2})(?::(?P<m>\d{2}))?\s*(?P<ap>am|pm)?\b"
    r"(?:\s*\((?P<tz>[A-Za-z_]+(?:/[A-Za-z0-9_+\-]+)*)\))?",
    re.I)
_EPOCH = re.compile(r"limit reached\|(\d{10})\b", re.I)


def _zone(name, default_tz):
    if name and ZoneInfo is not None:
        try:
            return ZoneInfo(name)
        except (ZoneInfoNotFoundError, ValueError):
            pass
    return default_tz


def _wall_time(m, now, default_tz):
    """The reset of one `resets …` match as an aware datetime, or None."""
    h, minute, ap = int(m["h"]), int(m["m"] or 0), (m["ap"] or "").lower()
    if not ap and m["m"] is None:
        return None
    if ap:
        if not 1 <= h <= 12:
            return None
        h = h % 12 + (12 if ap == "pm" else 0)
    if h > 23 or minute > 59:
        return None
    tz = _zone(m["tz"], default_tz)
    local_now = now.astimezone(tz)
    if m["mon"]:
        month = MONTHS.index(m["mon"].lower()[:3]) + 1
        try:
            at = local_now.replace(month=month, day=int(m["day"]), hour=h, minute=minute, second=0, microsecond=0)
            if at < local_now - dt.timedelta(days=1):  # "Jan 2" read on Dec 30
                at = at.replace(year=at.year + 1)
        except ValueError:
            return None
        return at
    at = local_now.replace(hour=h, minute=minute, second=0, microsecond=0)
    if at <= local_now:
        at += dt.timedelta(days=1)
    return at


def reset_at(text, now, default_tz=None):
    """The epoch (int) at which the limit in `text` resets, plus the margin; None when unknown.

    `now` is an aware datetime; `default_tz` the zone of a time printed without
    one (None: `now`'s own zone).
    """
    default_tz = default_tz or now.tzinfo
    at = None
    e = _EPOCH.search(text)
    if e:
        at = dt.datetime.fromtimestamp(int(e.group(1)), dt.timezone.utc)
    else:
        for m in _RESET.finditer(text):
            at = _wall_time(m, now, default_tz)
            if at is not None:
                break
    if at is None or at <= now or at - now > MAX_AHEAD:
        return None
    return int(at.timestamp()) + RESET_MARGIN_SEC


def main(argv):
    if len(argv) != 2:
        print(__doc__.strip().splitlines()[2].strip(), file=sys.stderr)
        return 2
    try:
        text = open(argv[1], encoding="utf-8", errors="replace").read()
    except OSError:
        return 0
    now = dt.datetime.now().astimezone()
    epoch = reset_at(text, now)
    if epoch is not None:
        print(epoch)
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv))
