// The deck console: type a little Python under the slide and it draws.
//
//   for i in range(10):
//       for x in range(10):
//           box(200 + i * 40, 150 + x * 40, 32)
//
// A run leaves ordinary objects on the slide and nothing else. The code is
// never saved: not in the scene, not on the server, not in the browser. The
// ↑ history, the variables and Undo live in memory until the page closes.
//
// dsl.js is the language, drawing() the functions a program draws with, Run
// the record that lets a run be undone, and mountConsole the prompt.

import { THEMES, EASES, ENTERS, W, H, flipY, lerpColor, slideId } from "./engine.js";
import { Interpreter, DslError, Handle, builtin, closest, incomplete, items, num, int, text, repr, typeName } from "./dsl.js";

const MAX_OBJECTS = 20000;     // in one run
const MANY_OBJECTS = 2500;     // on one slide, before morphs get heavy
const MAX_LINES = 500;         // printed by one run

const fail = (kind, msg) => { throw new DslError(kind, msg); };

// ---------- properties ----------

const COLOURS = {
  black: "#000000", white: "#ffffff", grey: "#808080", gray: "#808080", red: "#d62728", orange: "#ff7f0e", yellow: "#f2c118",
  green: "#2ca02c", teal: "#17a2a2", blue: "#1f77b4", navy: "#1f3a68", purple: "#9467bd", pink: "#e377c2", brown: "#8c564b",
};
const hex2 = v => Math.round(Math.max(0, Math.min(255, v))).toString(16).padStart(2, "0");
const rgbHex = (r, g, b) => "#" + hex2(r) + hex2(g) + hex2(b);

// colour reads "#a83a2a", "#abc", a common name, or one of the theme's own:
// ink, muted, accent and bg.
function colour(v, theme) {
  if (typeof v !== "string") fail("TypeError", `a colour is text such as "accent" or "#a83a2a", not ${typeName(v)}`);
  const s = v.trim().toLowerCase();
  if (/^#[0-9a-f]{6}$/.test(s)) return s;
  if (/^#[0-9a-f]{3}$/.test(s)) return "#" + [...s.slice(1)].map(c => c + c).join("");
  const own = { ink: theme.ink, muted: theme.muted, accent: theme.accent, bg: theme.bg };
  const known = { ...COLOURS, ...own };
  return Object.hasOwn(known, s) ? known[s] : fail("ValueError", `'${v}' is not a colour this console knows${closest(s, Object.keys(known))}`);
}

const finite = (v, key) => { const n = num(v, key); return Number.isFinite(n) ? n : fail("ValueError", `${key} must be a finite number`); };
const from = (lo, hi) => (v, key) => {
  const n = finite(v, key);
  return n >= lo && n <= hi ? n : fail("ValueError", hi === Infinity ? `${key} must be at least ${lo}, not ${n}` : `${key} must be between ${lo} and ${hi}, not ${n}`);
};
const oneOf = list => (v, key) => (list.includes(v) ? v : fail("ValueError", `${key} is one of ${list.join(", ")}, not ${repr(v)}`));
const size = from(0, Infinity);
const whole = (v, key) => { const n = int(v, key); return n >= 0 ? n : fail("ValueError", `${key} cannot be negative`); };

// How each property is checked. A value that passes is one the engine draws.
const CHECK = {
  x: finite, y: finite, w: size, h: size, rot: finite, ax: finite, ay: finite, bend: finite,
  opacity: from(0, 1), round: from(0, 1), sweep: from(0, 1), inner: from(0, 0.95),
  size: from(1, 2000), width: from(0.1, 2000), step: whole, exit: whole, delay: (v, key) => Math.min(0.9, size(v, key)),
  enter: oneOf(ENTERS), ease: oneOf(Object.keys(EASES)), arrow: oneOf(["end", "start", "both", "none"]),
  font: oneOf(["sans", "serif"]), align: oneOf(["left", "center", "right"]),
  fill: (v, key, theme) => colour(v, theme),
  colors: (v, key, theme) => items(v).map(c => colour(c, theme)),
  values: (v, key) => items(v).map(n => from(0, Infinity)(n, "each value")),
  text: v => text(v),
  keys: v => (typeof v === "string" ? v.split(/[\s,;]+/) : items(v).map(text)).map(k => k.replace(/^@/, "")).filter(Boolean),
};
const ANY = ["x", "y", "rot", "opacity", "ax", "ay", "step", "exit", "enter", "ease", "delay"];
const PROPS = {
  box: [...ANY, "w", "h", "fill", "round"],
  line: [...ANY, "w", "h", "fill", "width", "arrow", "bend", "sweep"],
  textbox: [...ANY, "w", "fill", "text", "size", "font", "align"],
  pie: [...ANY, "w", "h", "values", "colors", "inner", "sweep"],
  bar: [...ANY, "w", "h", "values", "colors", "sweep"],
  cite: [...ANY, "fill", "keys", "size"],
};
const LABEL = { textbox: "text" };
// What the engine takes a missing property to be.
const DEFAULTS = { step: 0, exit: 0, enter: "fade", ease: "inOut", delay: 0, round: 0, bend: 0, sweep: 1, inner: 0 };

// ---------- one run ----------

// A Run changes the scene and remembers how to put it back. Only what the run
// itself did is undone, so later edits by hand stay.
export class Run {
  constructor(scene, cur) {
    Object.assign(this, { scene, cur, from: cur });
    this.added = new Map();         // object → its slide
    this.replaced = [];             // {slide, old, now}
    this.before = new Map();        // object → copy, for objects that were changed
    this.slides = new Set();        // slides the run made
    this.counts = new Map();        // slide → objects drawn on it
    this.index = new Map();         // slide → Map(id → object)
    this.live = new Set(scene.slides.flatMap(s => s.objects));
    this.ids = new Set([...this.live].map(o => o.id));
    this.next = new Map();
  }
  get slide() { return this.scene.slides[this.cur]; }
  get theme() { return THEMES[this.scene.theme] || THEMES.paper; }
  get drew() { return this.added.size; }
  get changedAnything() { return !!(this.added.size || this.before.size || this.slides.size); }

  newId(prefix) {
    let n = this.next.get(prefix) || 1;
    while (this.ids.has(prefix + n)) n++;
    this.next.set(prefix, n + 1);
    return prefix + n;
  }
  byId(slide = this.slide) {
    if (!this.index.has(slide)) this.index.set(slide, new Map(slide.objects.map(o => [o.id, o])));
    return this.index.get(slide);
  }
  // add puts an object on the slide. An id the slide already has is replaced
  // where it stands, so a program can be run again to change what it drew.
  add(o, prefix) {
    if (this.added.size >= MAX_OBJECTS) fail("MemoryError", `one run can draw ${MAX_OBJECTS.toLocaleString("en")} objects at most`);
    const slide = this.slide, ids = this.byId(slide);
    o.id ??= this.newId(prefix);
    const old = ids.get(o.id);
    if (old && this.added.has(old)) fail("ValueError", `id ${repr(o.id)} is used twice on this slide: include the loop variable, as in id=f"box{i}"`);
    if (old) {
      slide.objects[slide.objects.indexOf(old)] = o;
      this.replaced.push({ slide, old, now: o });
      this.live.delete(old);
    } else slide.objects.push(o);
    ids.set(o.id, o);
    this.ids.add(o.id);
    this.live.add(o);
    this.added.set(o, slide);
    this.counts.set(slide, (this.counts.get(slide) || 0) + 1);
    return o;
  }
  touch(o) {
    if (!this.live.has(o)) fail("ValueError", `${o.id} is no longer in the deck`);
    if (!this.added.has(o) && !this.before.has(o)) this.before.set(o, { ...o });
  }
  addSlide(copy) {
    const s = this.slide;
    const made = {
      id: slideId(), hold: s.hold, transition: s.transition, stepTime: s.stepTime, advance: s.advance, notes: "",
      objects: copy ? structuredClone(s.objects) : [],
    };
    if (this.added.size + made.objects.length > MAX_OBJECTS) fail("MemoryError", `one run can draw ${MAX_OBJECTS.toLocaleString("en")} objects at most`);
    this.scene.slides.splice(++this.cur, 0, made);
    this.slides.add(made);
    for (const o of made.objects) this.live.add(o);
  }
  undo() {
    for (const [o, b] of this.before) { for (const k of Object.keys(o)) if (!(k in b)) delete o[k]; Object.assign(o, b); }
    for (const { slide, old, now } of this.replaced) {
      const i = slide.objects.indexOf(now);
      if (i >= 0) { slide.objects[i] = old; this.live.add(old); }
    }
    for (const slide of new Set(this.added.values())) slide.objects = slide.objects.filter(o => !this.added.has(o));
    // A slide the run made goes too, unless something was put on it by hand.
    const keep = this.scene.slides.filter(s => !this.slides.has(s) || s.objects.some(o => !this.live.has(o)));
    if (keep.length) this.scene.slides.splice(0, Infinity, ...keep);
  }
}

// ---------- what a program can call ----------

const STYLE = "fill? rot? opacity? step? exit? enter? ease? delay? id?";
const STYLE_KEYS = STYLE.replaceAll("?", "").split(" ");

const HELP = `(0, 0) is the bottom left of the slide and (W, H) = (${W}, ${H}) the top right.
x and y place an object's centre.
  box(x, y, w=40, h=w, round=0)
  circle(x, y, r=20)
  line(x1, y1, x2, y2, width=3)      arrow(…) has a head; bend=0.3 curves it
  text(x, y, "words", size=32)       w=400 wraps it; **bold**, - bullets, [@key]
  bar(x, y, [3, 5, 2], w=420, h=260) pie(x, y, [45, 30, 25], w=300)
  cite(x, y, "Smith2020")
Any of them also takes: ${STYLE_KEYS.join(", ")}
  fill   "accent", "muted", "ink", "blue", "#a83a2a", palette[0],
         mix(a, b, t), hsl(h, s, l), rgb(r, g, b)
  step   the click it appears on    delay  0 to 0.9, for a stagger
  id     the same id on the next slide morphs; run again to replace
Slides: slide(n) goes to one, new_slide(), copy_slide() (its objects morph),
  get(id) is an object on this slide.
Change what you drew: b = box(100, 100), then b.x += 50 or b.fill = "accent"
Python: for, while, if, def, lists, dicts, comprehensions, f-strings, math, random
Nothing you type is saved, only what it draws.`;

// drawing makes the names a program can use. run() answers the current Run;
// textWidth(o) measures a text object's longest line.
export function drawing({ run, print, textWidth }) {
  const handle = o => new Handle(LABEL[o.type] || o.type, name => {
    if (name === "id") return o.id;
    known(o, name);
    if (name === "y") return flipY(o.y);
    return Array.isArray(o[name]) ? o[name].slice() : o[name] ?? DEFAULTS[name] ?? null;
  }, (name, v) => {
    if (name === "id") fail("AttributeError", "an id is given when the object is drawn: box(…, id=\"name\")");
    known(o, name);
    v = CHECK[name](v, name, run().theme);
    run().touch(o);
    o[name] = name === "y" ? flipY(v) : v;
  });
  const known = (o, name) => {
    const list = PROPS[o.type] || ANY;
    if (!list.includes(name)) fail("AttributeError", `a ${LABEL[o.type] || o.type} has no '${name}'${closest(name, list)}`);
  };

  // shape declares one drawing function: its own parameters, then the style
  // ones every object shares. build turns the arguments into the object.
  const shape = (name, params, prefix, build) => {
    const own = params.replaceAll("?", "").split(" ");
    return builtin(name, params + " " + STYLE, (...args) => {
      const r = run(), given = {};
      [...own, ...STYLE_KEYS].forEach((k, i) => { if (args[i] !== undefined && args[i] !== null) given[k] = args[i]; });
      const o = { x: W / 2, y: H / 2, rot: 0, opacity: 1, ax: 0, ay: 0, ...build(given, r.theme) };
      for (const k of STYLE_KEYS) if (given[k] !== undefined) o[k] = given[k];
      if (o.id !== undefined) { o.id = text(o.id).trim(); if (!o.id) fail("ValueError", "an id cannot be empty"); }
      for (const k of Object.keys(o)) {
        if (k === "type" || k === "id" || k === "points" || o[k] === undefined) continue;
        if (!PROPS[o.type].includes(k)) fail("TypeError", `${name}() has no '${k}'`);
        o[k] = CHECK[k](o[k], k, r.theme);
      }
      o.y = flipY(o.y);
      for (const k of ["step", "exit", "delay"]) if (!o[k]) delete o[k];
      if (o.type === "textbox") { o.w ??= Math.min(1200, Math.max(20, Math.ceil(textWidth(o)) + 4)); o.h = 0; }
      if (o.type === "cite") { o.w = 0; o.h = 0; }
      return handle(r.add(o, prefix));
    });
  };
  const stroke = (name, head) => shape(name, "x1 y1 x2 y2 width? arrow? bend?", name, (g, t) => {
    const [x1, y1, x2, y2] = ["x1", "y1", "x2", "y2"].map(k => finite(g[k], k));
    const sx = Math.sign(x2 - x1) / 2, sy = Math.sign(y1 - y2) / 2;   // points are in scene units: y down
    return {
      type: "line", x: (x1 + x2) / 2, y: (y1 + y2) / 2, w: Math.abs(x2 - x1), h: Math.abs(y2 - y1),
      points: [[-sx, -sy], [sx, sy]], width: g.width ?? 3, arrow: g.arrow ?? head, bend: g.bend ?? 0, sweep: 1, fill: t.ink,
    };
  });
  const chart = (name, w, h, extra) => shape(name, "x y values w? h? colors?" + extra, name, g => {
    const o = { type: name, x: g.x, y: g.y, values: g.values, w: g.w ?? w, h: g.h ?? h ?? g.w ?? w, sweep: 1, colors: g.colors, inner: g.inner };
    for (const k of ["colors", "inner"]) if (o[k] === undefined) delete o[k];
    return o;
  });
  const box = shape("box", "x? y? w? h? round?", "box", (g, t) => ({ type: "box", x: g.x ?? W / 2, y: g.y ?? H / 2, w: g.w ?? 40, h: g.h ?? g.w ?? 40, round: g.round ?? 0, fill: t.palette[2] }));

  return {
    W, H, box, rect: box,
    circle: shape("circle", "x? y? r?", "circle", (g, t) => { const d = size(g.r ?? 20, "r") * 2; return { type: "box", x: g.x ?? W / 2, y: g.y ?? H / 2, w: d, h: d, round: 1, fill: t.palette[1] }; }),
    line: stroke("line", "none"),
    arrow: stroke("arrow", "end"),
    text: shape("text", "x y text size? w? font? align?", "text", (g, t) => ({ type: "textbox", x: g.x, y: g.y, text: g.text, size: g.size ?? 32, w: g.w, font: g.font ?? "sans", align: g.align ?? "center", fill: t.ink })),
    bar: chart("bar", 420, 260, ""),
    pie: chart("pie", 300, undefined, " inner?"),
    cite: shape("cite", "x y keys size?", "cite", (g, t) => ({ type: "cite", x: g.x, y: g.y, keys: g.keys, size: g.size ?? 20, fill: t.muted })),

    mix: builtin("mix", "a b t", (a, b, t) => lerpColor(colour(a, run().theme), colour(b, run().theme), Math.max(0, Math.min(1, finite(t, "t"))))),
    rgb: builtin("rgb", "r g b", (r, g, b) => rgbHex(finite(r, "r"), finite(g, "g"), finite(b, "b"))),
    hsl: builtin("hsl", "h s? l?", (h, s = 60, l = 50) => {
      const [hh, ss, ll] = [finite(h, "h"), from(0, 100)(s, "s") / 100, from(0, 100)(l, "l") / 100];
      const f = n => { const k = (((n + hh / 30) % 12) + 12) % 12; return 255 * (ll - ss * Math.min(ll, 1 - ll) * Math.max(-1, Math.min(k - 3, 9 - k, 1))); };
      return rgbHex(f(0), f(8), f(4));
    }),

    slide: builtin("slide", "n?", n => {
      const r = run(), last = r.scene.slides.length;
      if (n === undefined || n === null) return r.cur + 1;
      if (int(n, "the slide number") < 1 || n > last) fail("IndexError", `there is no slide ${n}: the deck has ${last}`);
      r.cur = n - 1;
      return null;
    }),
    new_slide: builtin("new_slide", "", () => { run().addSlide(false); return null; }),
    copy_slide: builtin("copy_slide", "", () => { run().addSlide(true); return null; }),
    get: builtin("get", "id", id => {
      const o = run().byId().get(text(id));
      return o ? handle(o) : fail("KeyError", `slide ${run().cur + 1} has no object called ${repr(id)}`);
    }),
    help: builtin("help", "", () => { print(HELP); return null; }),
  };
}

// Deck runs programs against a scene. The page uses it through mountConsole;
// the tests call it directly.
export class Deck {
  constructor(scene, { print = () => {}, textWidth = o => o.text.length * o.size * 0.6, seconds } = {}) {
    this.scene = scene;
    this.run = null;
    const out = s => print(s);
    this.names = drawing({ run: () => this.run, print: out, textWidth });
    this.python = new Interpreter({ ...this.names, palette: [] }, { print: out, seconds });
  }
  // execute runs a program on slide cur and answers {run, value}. If it
  // fails, everything it drew is taken back and the error is thrown.
  execute(src, cur) {
    const run = (this.run = new Run(this.scene, cur));
    this.python.builtins.vars.set("palette", run.theme.palette.slice());
    try {
      return { run, value: this.python.run(src) };
    } catch (e) {
      run.undo();
      throw e;
    }
  }
}

// ---------- the prompt ----------

// report says what a run did, in a line.
export function report(run) {
  const slides = run.slides.size, n = run.drew;
  const parts = [];
  if (n) parts.push(`${n.toLocaleString("en")} object${n === 1 ? "" : "s"}` + (run.counts.size === 1 ? ` on slide ${run.scene.slides.indexOf([...run.counts.keys()][0]) + 1}` : ` across ${run.counts.size} slides`));
  if (slides) parts.push(`${slides} new slide${slides === 1 ? "" : "s"}`);
  if (run.before.size) parts.push(`${run.before.size.toLocaleString("en")} changed`);
  return parts.join(", ");
}

// mountConsole wires the prompt under the slide. host:
//   scene, cur()          the deck and the slide being edited
//   busy()                true while the deck is playing
//   textWidth(o)          measures a text object
//   done(cur, moved)      after a run or an undo: draw and save
export function mountConsole(root, host) {
  const input = root.querySelector("textarea"), log = root.querySelector(".con-log");
  const undoBtn = root.querySelector("[data-undo]"), hideBtn = root.querySelector("[data-hide]");
  const history = [], undos = [];
  let at = 0, draft = "", printed = 0;

  const show = (kind, s) => {
    const line = document.createElement("div");
    line.className = "con-" + kind;
    line.textContent = s;
    log.append(line);
    while (log.children.length > 1000) log.firstChild.remove();
    log.hidden = hideBtn.hidden = false;
    // The end of the output, or the start of an entry too long to fit (help()).
    log.scrollTop = line.offsetHeight > log.clientHeight ? line.offsetTop : log.scrollHeight;
  };
  const deck = new Deck(host.scene, {
    textWidth: host.textWidth,
    print: s => { if (++printed <= MAX_LINES) show("out", s); else if (printed === MAX_LINES + 1) show("note", `… only the first ${MAX_LINES} printed lines are shown`); },
  });

  const fit = () => { input.style.height = "auto"; input.style.height = input.scrollHeight + 2 + "px"; };
  const set = s => { input.value = s; fit(); input.setSelectionRange(s.length, s.length); };

  function execute() {
    const src = input.value.replace(/\s+$/, "");
    if (!src.trim()) return;
    if (host.busy()) { show("note", "Stop the preview first (Esc)"); return; }
    if (history.at(-1) !== src) history.push(src);
    at = history.length;
    draft = "";
    show("in", src.split("\n").map((l, i) => (i ? "... " : ">>> ") + l).join("\n"));
    printed = 0;
    const cur = host.cur();
    let done;
    try { done = deck.execute(src, cur); }
    catch (e) {
      show("err", e instanceof DslError ? String(e) : "The console broke: " + (e?.message || e));
      if (!(e instanceof DslError)) console.error(e);
      return;                      // the code stays in the box, to be fixed
    }
    set("");
    const { run, value } = done;
    if (value !== undefined && value !== null && !(value instanceof Handle)) show("out", repr(value));
    if (run.changedAnything) {
      undos.push(run);
      undoBtn.disabled = false;
      show("note", report(run));
      if ([...run.counts.keys()].some(s => s.objects.length > MANY_OBJECTS)) show("note", `More than ${MANY_OBJECTS.toLocaleString("en")} objects on one slide: morphs and the PowerPoint export will be slow`);
    }
    if (run.changedAnything || run.cur !== cur) host.done(run.cur, run.cur !== cur, run.changedAnything);
  }
  function undo() {
    const run = undos.pop();
    undoBtn.disabled = !undos.length;
    if (!run || host.busy()) { if (run) { undos.push(run); undoBtn.disabled = false; } return; }
    const here = host.scene.slides[host.cur()];
    run.undo();
    const i = host.scene.slides.indexOf(here);
    host.done(i >= 0 ? i : Math.min(run.from, host.scene.slides.length - 1), i < 0, true);
    show("note", "Undone: " + report(run).replace(/ on slide \d+/, ""));
  }

  // Python's own prompt rules: Enter runs a finished line, starts a new one
  // inside a block, and an empty line ends the block.
  function enter() {
    const v = input.value, before = v.slice(0, input.selectionStart), after = v.slice(input.selectionEnd);
    const line = before.split("\n").at(-1);
    const block = v.trimEnd().includes("\n") || incomplete(before);
    if (!after.trim() && (!block || (!line.trim() && !incomplete(before.trimEnd())))) return execute();
    const indent = /^\s*/.exec(line)[0] + (/:\s*(#.*)?$/.test(line) ? "    " : "");
    insert("\n" + indent);
  }
  function insert(s) { input.setRangeText(s, input.selectionStart, input.selectionEnd, "end"); fit(); input.scrollTop = input.scrollHeight; }
  function recall(dir) {
    const to = at + dir;
    if (to < 0 || to > history.length) return;
    if (at === history.length) draft = input.value;
    at = to;
    set(at === history.length ? draft : history[at]);
  }

  input.addEventListener("input", fit);
  input.addEventListener("keydown", e => {
    if (e.isComposing) return;
    const { selectionStart: a, selectionEnd: b, value: v } = input;
    if (e.key === "Enter") { e.preventDefault(); if (e.ctrlKey || e.metaKey) execute(); else if (e.shiftKey) insert("\n"); else enter(); }
    else if (e.key === "Escape") { e.preventDefault(); input.blur(); }
    // Tab indents while there is text, and moves on from an empty prompt.
    else if (e.key === "Tab" && !e.shiftKey && v.trim()) { e.preventDefault(); insert("    "); }
    else if (e.key === "Backspace" && a === b && !e.ctrlKey && !e.altKey && !e.metaKey) {
      const line = v.slice(0, a).split("\n").at(-1);
      if (line && !line.trim() && line.length % 4 === 0) { e.preventDefault(); input.setSelectionRange(a - 4, a); insert(""); }
    }
    else if (e.key === "ArrowUp" && a === b && !v.slice(0, a).includes("\n") && !e.shiftKey) { e.preventDefault(); recall(-1); }
    else if (e.key === "ArrowDown" && a === b && !v.slice(a).includes("\n") && !e.shiftKey) { e.preventDefault(); recall(+1); }
  });
  root.querySelector("[data-run]").onclick = () => { execute(); input.focus(); };
  undoBtn.onclick = undo;
  hideBtn.onclick = () => { log.replaceChildren(); log.hidden = hideBtn.hidden = true; input.focus(); };
  window.addEventListener("keydown", e => {
    if ((e.ctrlKey || e.metaKey) && e.key === "`") { e.preventDefault(); input.focus(); }
  });
}
