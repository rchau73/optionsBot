// Runs inside the page (page.evaluate): every function here must be
// self-contained — no imports, no module-level helpers. It measures only; the
// changes it makes (hiding a block to see whether the overflow goes, marking
// the keyboard pass's stops, #963) are undone at once.

/**
 * The page as it is now: horizontal overflow and what causes it, every
 * visible interactive control's box, every visible text's font size (#763),
 * the elements whose only explanation is a `title`, and the header's height.
 * Labels are raw: e2e/phone.js normalises them.
 */
export function measurePage() {
  const root = document.documentElement;
  const text = (el) => (el?.innerText ?? el?.textContent ?? "").replace(/\s+/g, " ").trim();

  // Where an element is: its panel's title, the top header, or a dialog.
  const panelOf = (el) => {
    // The assistant (a side panel on desktop, a dialog-sheet on a phone).
    const aside = el.closest("aside[aria-label]");
    if (aside) return `Panel: ${aside.getAttribute("aria-label")}`;
    const dialog = el.closest("[role=dialog]");
    if (dialog) return `Dialog: ${text(dialog.querySelector("h2")) || "untitled"}`;
    const section = el.closest("section");
    if (section) return text(section.querySelector("h2")) || "untitled panel";
    if (el.closest("header")) return "Header";
    return "Page";
  };
  const visible = (el) => {
    const r = el.getBoundingClientRect();
    if (r.width === 0 || r.height === 0) return false;
    const s = getComputedStyle(el);
    return s.visibility !== "hidden" && s.display !== "none";
  };

  // Overflow: hide each block in turn; a block whose absence lowers the
  // page's scroll width is a cause, narrowed to the table inside it if one is.
  const overflowPx = () => root.scrollWidth - root.clientWidth;
  const without = (el) => {
    const prev = el.style.display;
    el.style.display = "none";
    const px = overflowPx();
    el.style.display = prev;
    return px;
  };
  const header = [...document.querySelectorAll("header")].find((h) => !h.closest("section") && !h.closest("aside")) ?? null;
  const causes = [];
  const base = overflowPx();
  if (base > 0) {
    const blocks = [header, ...document.querySelectorAll("nav[aria-label=Main], main section, aside[aria-label]")].filter(Boolean);
    for (const block of blocks) {
      if (without(block) >= base) continue;
      const tables = [...block.querySelectorAll("table")].filter((t) => without(t) < base);
      const panel = panelOf(block);
      if (tables.length) for (const t of tables) causes.push({ panel, element: "table", width: t.getBoundingClientRect().width });
      else causes.push({ panel, element: block.tagName === "NAV" ? "menu bar" : "panel", width: block.scrollWidth });
    }
    // A page without panels: the block of <main> whose absence lowers it.
    if (!causes.length) {
      for (const block of document.querySelectorAll("main > *")) {
        if (without(block) < base) causes.push({ panel: panelOf(block), element: block.tagName.toLowerCase(), width: block.scrollWidth });
      }
    }
  }

  const CONTROLS = "a[href], button, input:not([type=hidden]), select, textarea, summary, [role=button], [role=tab], [role=menuitem], [tabindex]:not([tabindex='-1'])";
  // A <label> wrapping its control holds the control's text too (a select's
  // options, whose order follows the demo's prices, #896): its own text only.
  const labelText = (label) => {
    if (!label) return "";
    const own = label.cloneNode(true);
    own.querySelectorAll("select, input, textarea, button").forEach((c) => c.remove());
    return (own.textContent ?? "").replace(/\s+/g, " ").trim();
  };
  const labelOf = (el) => {
    const tag = el.tagName.toLowerCase();
    if (tag === "select" || tag === "input" || tag === "textarea") {
      return el.getAttribute("aria-label") || labelText(el.labels?.[0]) || el.name || el.type || tag;
    }
    return el.getAttribute("aria-label") || text(el.querySelector("h2")) || text(el) || el.getAttribute("title") || tag;
  };
  // A short CSS path to an element (#763): up to four steps, stopping at an id.
  const selectorOf = (el) => {
    const steps = [];
    for (let e = el; e && e !== document.body && steps.length < 4; e = e.parentElement) {
      const tag = e.tagName.toLowerCase();
      if (e.id) {
        steps.unshift(`${tag}#${e.id}`);
        break;
      }
      const same = e.parentElement ? [...e.parentElement.children].filter((c) => c.tagName === e.tagName) : [];
      steps.unshift(same.length > 1 ? `${tag}:nth-of-type(${same.indexOf(e) + 1})` : tag);
    }
    return steps.join(" > ");
  };
  const controls = [...document.querySelectorAll(CONTROLS)].filter(visible).map((el) => {
    const r = el.getBoundingClientRect();
    const role = el.getAttribute("role");
    return { panel: panelOf(el), kind: role ? `${el.tagName.toLowerCase()}[${role}]` : el.tagName.toLowerCase(), label: labelOf(el), width: r.width, height: r.height, selector: selectorOf(el) };
  });

  // Text and its size (#763): every visible element holding text of its own.
  // SVG text (#990) is drawn at its font size × the SVG's scale on screen (a
  // viewBox wider than the box shrinks it): the vertical scale of its
  // transform to the screen, the glyphs' height. Named by its chart: the outer
  // <svg>'s aria-label, its <title>, else the panel it is in.
  const ownText = (el) => [...el.childNodes].some((n) => n.nodeType === 3 && n.textContent.trim());
  const svgText = (el, fontPx) => {
    const svg = typeof SVGElement !== "undefined" && el instanceof SVGElement ? el.closest("svg") : null;
    if (!svg) return {};
    let outer = svg;
    for (let s = svg.parentElement?.closest("svg"); s; s = s.parentElement?.closest("svg")) outer = s;
    const chart = outer.getAttribute("aria-label") || text(outer.querySelector(":scope > title")) || panelOf(outer);
    const m = typeof el.getScreenCTM === "function" ? el.getScreenCTM() : null;
    if (!m) return { chart };
    return { chart, drawnPx: Math.round(fontPx * Math.hypot(m.c, m.d) * 10) / 10 };
  };
  const texts = [...document.querySelectorAll("body *")]
    .filter((el) => ownText(el) && visible(el))
    .map((el) => {
      const fontPx = parseFloat(getComputedStyle(el).fontSize) || 0;
      return { panel: panelOf(el), tag: el.tagName.toLowerCase(), text: text(el), fontPx, selector: selectorOf(el), ...svgText(el, fontPx) };
    });

  // A title whose words are not on screen and not otherwise described: hover-only.
  const titleOnly = [...document.querySelectorAll("[title]")]
    .filter((el) => visible(el) && el.getAttribute("title").trim() && !el.hasAttribute("aria-describedby"))
    .filter((el) => !text(el).includes(el.getAttribute("title").trim()))
    .map((el) => ({ panel: panelOf(el), label: text(el), tag: el.tagName.toLowerCase() }));

  return {
    overflow: { scrollWidth: root.scrollWidth, clientWidth: root.clientWidth, causes },
    controls,
    texts,
    titleOnly,
    headerHeight: header ? header.getBoundingClientRect().height : 0,
  };
}

/**
 * Text resize and reflow (#887): what the page loses when the text is enlarged
 * or the screen is very narrow. Measures only. Returns the page's horizontal
 * overflow in px, the elements whose own text is clipped by an `overflow:
 * hidden|clip` box (scroll size larger than client size), and the visible
 * controls pushed past the screen's edge (a control inside a box that scrolls
 * sideways by design is not counted). Labels are raw: e2e/phone.js normalises them.
 */
export function measureResize() {
  const root = document.documentElement;
  const text = (el) => (el?.innerText ?? el?.textContent ?? "").replace(/\s+/g, " ").trim();
  const visible = (el) => {
    const r = el.getBoundingClientRect();
    if (r.width === 0 || r.height === 0) return false;
    const s = getComputedStyle(el);
    return s.visibility !== "hidden" && s.display !== "none";
  };
  const selectorOf = (el) => {
    const steps = [];
    for (let e = el; e && e !== document.body && steps.length < 4; e = e.parentElement) {
      const tag = e.tagName.toLowerCase();
      if (e.id) {
        steps.unshift(`${tag}#${e.id}`);
        break;
      }
      const same = e.parentElement ? [...e.parentElement.children].filter((c) => c.tagName === e.tagName) : [];
      steps.unshift(same.length > 1 ? `${tag}:nth-of-type(${same.indexOf(e) + 1})` : tag);
    }
    return steps.join(" > ");
  };
  const ownText = (el) => [...el.childNodes].some((n) => n.nodeType === 3 && n.textContent.trim());
  const hides = (v) => v === "hidden" || v === "clip";

  const clipped = [...document.querySelectorAll("body *")]
    .filter((el) => {
      if (!ownText(el) || !visible(el)) return false;
      const s = getComputedStyle(el);
      if (!hides(s.overflowX) && !hides(s.overflowY)) return false;
      return (hides(s.overflowX) && el.scrollWidth > el.clientWidth + 1) || (hides(s.overflowY) && el.scrollHeight > el.clientHeight + 1);
    })
    .map((el) => {
      // Screen-reader-only text (`sr-only`: a 1 × 1 px box that hides its text on purpose) is marked, #1018.
      const r = el.getBoundingClientRect();
      return { tag: el.tagName.toLowerCase(), text: text(el), selector: selectorOf(el), srOnly: r.width <= 1 && r.height <= 1 };
    });

  const CONTROLS = "a[href], button, input:not([type=hidden]), select, textarea, summary, [role=button], [role=tab], [role=menuitem], [tabindex]:not([tabindex='-1'])";
  const scrollsSideways = (el) => {
    for (let e = el.parentElement; e && e !== document.body; e = e.parentElement) {
      const v = getComputedStyle(e).overflowX;
      if (v === "auto" || v === "scroll") return true;
    }
    return false;
  };
  const width = root.clientWidth;
  const offscreen = [...document.querySelectorAll(CONTROLS)]
    .filter((el) => {
      if (!visible(el) || scrollsSideways(el)) return false;
      const r = el.getBoundingClientRect();
      return r.right > width + 1 || r.left < -1;
    })
    .map((el) => ({ kind: el.tagName.toLowerCase(), label: el.getAttribute("aria-label") || text(el) || el.getAttribute("title") || el.tagName.toLowerCase(), selector: selectorOf(el) }));

  return { overflowPx: Math.max(0, root.scrollWidth - root.clientWidth), clipped, offscreen };
}

/**
 * The keyboard pass (#963), one Tab stop at a time: the focused element (its
 * place on the page, in document coordinates, and its outline and box-shadow
 * while focused) and the colour behind it (the first ancestor with a
 * background). It marks the element `data-kb-stop=<i>` so unfocusedStops can
 * read it again once focus has left; a stop already marked (focus wrapped
 * round) or the body (focus left the page) ends the walk: { end: true }.
 */
export function focusStep(i) {
  const el = document.activeElement;
  if (!el || el === document.body || el === document.documentElement) return { end: true, reason: "left the page" };
  if (el.hasAttribute("data-kb-stop")) return { end: true, reason: "wrapped" };
  el.setAttribute("data-kb-stop", String(i));
  const text = (e) => (e?.innerText ?? e?.textContent ?? "").replace(/\s+/g, " ").trim();
  const panelOf = (e) => {
    const aside = e.closest("aside[aria-label]");
    if (aside) return `Panel: ${aside.getAttribute("aria-label")}`;
    const dialog = e.closest("[role=dialog]");
    if (dialog) return `Dialog: ${text(dialog.querySelector("h2")) || "untitled"}`;
    const section = e.closest("section");
    if (section) return text(section.querySelector("h2")) || "untitled panel";
    if (e.closest("header")) return "Header";
    if (e.closest("nav")) return "Menu bar";
    return "Page";
  };
  const selectorOf = (e0) => {
    const steps = [];
    for (let e = e0; e && e !== document.body && steps.length < 4; e = e.parentElement) {
      const tag = e.tagName.toLowerCase();
      if (e.id) {
        steps.unshift(`${tag}#${e.id}`);
        break;
      }
      const same = e.parentElement ? [...e.parentElement.children].filter((c) => c.tagName === e.tagName) : [];
      steps.unshift(same.length > 1 ? `${tag}:nth-of-type(${same.indexOf(e) + 1})` : tag);
    }
    return steps.join(" > ");
  };
  const tag = el.tagName.toLowerCase();
  const field = tag === "select" || tag === "input" || tag === "textarea";
  const label = el.getAttribute("aria-label") || (field ? el.labels?.[0]?.textContent?.trim() || el.name || el.type : text(el)) || el.getAttribute("title") || tag;
  const role = el.getAttribute("role");
  const s = getComputedStyle(el);
  let background = "";
  for (let e = el.parentElement; e; e = e.parentElement) {
    const bg = getComputedStyle(e).backgroundColor;
    if (bg && bg !== "transparent" && bg !== "rgba(0, 0, 0, 0)") {
      background = bg;
      break;
    }
  }
  // Where the element is on the page, as laid out: a box that scrolls (a wide
  // table) moves to show the focused cell, so its scroll offset is added back.
  // A control fixed to the screen (the floating Ask button) has no place in the page's reading order.
  let dx = window.scrollX;
  let dy = window.scrollY;
  let fixed = getComputedStyle(el).position === "fixed";
  for (let e = el.parentElement; e && e !== document.body; e = e.parentElement) {
    const o = getComputedStyle(e);
    if (o.position === "fixed") fixed = true;
    if (o.overflowX === "auto" || o.overflowX === "scroll") dx += e.scrollLeft;
    if (o.overflowY === "auto" || o.overflowY === "scroll") dy += e.scrollTop;
  }
  const r = el.getBoundingClientRect();
  return {
    end: false,
    panel: panelOf(el),
    kind: role ? `${tag}[${role}]` : tag,
    label,
    selector: selectorOf(el),
    box: { top: r.top + dy, left: r.left + dx, bottom: r.bottom + dy, right: r.right + dx },
    fixed,
    focused: { outline: { style: s.outlineStyle, width: s.outlineWidth, color: s.outlineColor }, boxShadow: s.boxShadow },
    background,
  };
}

/**
 * After the keyboard pass (#963): focus is moved off the page, then each
 * stop's outline and box-shadow is read unfocused, by its `data-kb-stop`
 * index, and the marks are removed. A stop the page re-rendered since is null.
 */
export function unfocusedStops() {
  document.activeElement?.blur?.();
  const out = {};
  for (const el of document.querySelectorAll("[data-kb-stop]")) {
    const s = getComputedStyle(el);
    out[el.getAttribute("data-kb-stop")] = { outline: { style: s.outlineStyle, width: s.outlineWidth, color: s.outlineColor }, boxShadow: s.boxShadow };
    el.removeAttribute("data-kb-stop");
  }
  return out;
}

/**
 * Where keyboard focus is relative to the open dialog matched by `selector`
 * (#963): whether the dialog is open, whether focus is inside it, how many
 * controls it holds, whether focus is on the element marked
 * `data-kb-opener` (the control that opened it), and where focus is, in words.
 */
export function dialogFocus(selector) {
  const dialog = document.querySelector(selector);
  const active = document.activeElement;
  const FOCUSABLE = "a[href], button:not([disabled]), input:not([disabled]):not([type=hidden]), select:not([disabled]), textarea:not([disabled]), summary, [tabindex]:not([tabindex='-1'])";
  const name = (el) => {
    if (!el || el === document.body) return "the page (body)";
    const label = el.getAttribute("aria-label") || (el.innerText ?? el.textContent ?? "").replace(/\s+/g, " ").trim().slice(0, 40) || el.tagName.toLowerCase();
    return `${el.tagName.toLowerCase()} "${label}"`;
  };
  return {
    open: Boolean(dialog),
    inside: Boolean(dialog && active && dialog.contains(active)),
    focusables: dialog ? dialog.querySelectorAll(FOCUSABLE).length : 0,
    onOpener: Boolean(active?.hasAttribute?.("data-kb-opener")),
    focusOn: name(active),
  };
}

/**
 * The open dialog's box, or null: the card inside the overlay (a div or a
 * form); with `self` (#990), the element with role=dialog itself, for a
 * dialog that is its own box (the payoff modal, the bell's dropdown).
 */
export function measureDialog(self = false) {
  const dialog = document.querySelector("[role=dialog]");
  const box = self ? dialog : dialog?.firstElementChild;
  if (!box) return null;
  const r = box.getBoundingClientRect();
  return { width: r.width, height: r.height, top: r.top, bottom: r.bottom, left: r.left, right: r.right };
}

/**
 * The Overview's price chart (#1072), the <figure> at `selector`: its box
 * against the viewport, its frame's own overflow, the canvas pane (the widest
 * canvas the chart library drew: the candles' area, without the price axis),
 * the device scale, every visible button and link of the figure with its box
 * and group, the corner readout's text (the frame's aria-hidden child), and
 * how wide each of `labels` is drawn at `fontPx` in the library's default font
 * (a canvas text cannot be read back from the page). null when no such figure.
 */
export function measureChart({ selector, labels = [], fontPx = 11 }) {
  const fig = document.querySelector(selector);
  if (!fig) return null;
  const text = (el) => (el?.innerText ?? el?.textContent ?? "").replace(/\s+/g, " ").trim();
  const box = (el) => {
    const r = el.getBoundingClientRect();
    return { left: r.left, right: r.right, top: r.top, width: r.width, height: r.height };
  };
  const visible = (el) => {
    const r = el.getBoundingClientRect();
    if (r.width === 0 || r.height === 0) return false;
    const s = getComputedStyle(el);
    return s.visibility !== "hidden" && s.display !== "none";
  };
  const frame = fig.querySelector('[data-testid="price-chart-frame"]');
  const canvases = frame ? [...frame.querySelectorAll("canvas")].filter(visible).map(box) : [];
  const pane = canvases.reduce((best, c) => (!best || c.width > best.width ? c : best), null);
  const readout = frame ? [...frame.children].find((c) => c.getAttribute("aria-hidden") === "true") : null;
  let ctx = null;
  try {
    ctx = document.createElement("canvas").getContext("2d");
  } catch {
    ctx = null; // a page without canvas text (jsdom): widths unknown, 0
  }
  if (ctx) ctx.font = `${fontPx}px -apple-system, BlinkMacSystemFont, 'Trebuchet MS', Roboto, Ubuntu, sans-serif`;
  return {
    viewport: document.documentElement.clientWidth,
    candles: Number(fig.getAttribute("data-candles")) || 0,
    figure: box(fig),
    frame: frame ? { ...box(frame), overflow_px: frame.scrollWidth - frame.clientWidth } : null,
    pane,
    dpr: window.devicePixelRatio || 1,
    controls: [...fig.querySelectorAll("button, a[href]")].filter(visible).map((el) => ({
      group: el.closest("[role=group]")?.getAttribute("aria-label") ?? "",
      label: el.getAttribute("aria-label") || text(el),
      pressed: el.getAttribute("aria-pressed") === "true",
      width: el.getBoundingClientRect().width,
      height: el.getBoundingClientRect().height,
    })),
    readout: readout ? text(readout) : "",
    label_widths: labels.map((l) => (ctx ? ctx.measureText(l).width : 0)),
  };
}

/**
 * The form fields a person types or picks in (#1018): every visible text
 * input, select and textarea with its computed font size — iOS Safari zooms
 * the page when one under 16 px gets focus. Checkboxes, radios, buttons and
 * ranges hold no text, so they are left out. Labels are raw: e2e/phoneStates.js
 * normalises them.
 */
export function measureFields() {
  const text = (el) => (el?.innerText ?? el?.textContent ?? "").replace(/\s+/g, " ").trim();
  const visible = (el) => {
    const r = el.getBoundingClientRect();
    if (r.width === 0 || r.height === 0) return false;
    const s = getComputedStyle(el);
    return s.visibility !== "hidden" && s.display !== "none";
  };
  const panelOf = (el) => {
    const aside = el.closest("aside[aria-label]");
    if (aside) return `Panel: ${aside.getAttribute("aria-label")}`;
    const dialog = el.closest("[role=dialog]");
    if (dialog) return `Dialog: ${text(dialog.querySelector("h2")) || "untitled"}`;
    const section = el.closest("section");
    if (section) return text(section.querySelector("h2")) || section.getAttribute("aria-label") || "untitled panel";
    if (el.closest("header")) return "Header";
    return "Page";
  };
  const selectorOf = (el) => {
    const steps = [];
    for (let e = el; e && e !== document.body && steps.length < 4; e = e.parentElement) {
      const tag = e.tagName.toLowerCase();
      if (e.id) {
        steps.unshift(`${tag}#${e.id}`);
        break;
      }
      const same = e.parentElement ? [...e.parentElement.children].filter((c) => c.tagName === e.tagName) : [];
      steps.unshift(same.length > 1 ? `${tag}:nth-of-type(${same.indexOf(e) + 1})` : tag);
    }
    return steps.join(" > ");
  };
  const NO_TEXT = ["checkbox", "radio", "button", "submit", "reset", "range", "color", "file", "image", "hidden"];
  return [...document.querySelectorAll("input, select, textarea")]
    .filter((el) => visible(el) && !(el.tagName === "INPUT" && NO_TEXT.includes((el.type || "text").toLowerCase())))
    .map((el) => {
      const own = el.labels?.[0]?.cloneNode(true);
      own?.querySelectorAll("select, input, textarea, button").forEach((c) => c.remove());
      const label = el.getAttribute("aria-label") || (own?.textContent ?? "").replace(/\s+/g, " ").trim() || el.getAttribute("placeholder") || el.name || el.tagName.toLowerCase();
      return { panel: panelOf(el), kind: el.tagName.toLowerCase(), label, fontPx: parseFloat(getComputedStyle(el).fontSize) || 0, selector: selectorOf(el) };
    });
}
