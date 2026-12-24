// Deck engine: draws slides on a canvas and animates between them.
//
// It began as ryusei (流星), a Morph-style animation editor, and now lives in
// kenrei. A deck is a list of slides; a slide is a list of objects with ids.
// Between two keyframes, objects with the same id interpolate; the rest fade
// (or enter and leave with their own effect).
//
// On top of ryusei's model it adds:
//   - build steps: an object with step 2 appears on the slide's third click,
//     so one slide compiles to several keyframes (keyframes())
//   - per-object timing: delay staggers objects inside a transition, ease
//     picks the curve, enter picks how an arriving object comes in
//   - a camera per slide, which morphs like an object
//   - rich text boxes with Markdown emphasis and [@citekey] citations,
//     citation chips, reference lists, images, flow figures and lines
//
// Citations are formatted by the server (package cite). The engine only
// collects them (citationGroups) and draws the strings it is given (setCites).
//
// No imports and no DOM lookups: the editor, the presenter and the exported
// HTML page all use this file as it is.

export const W = 1280, H = 720, MIN = 10;
// People count y up from the slide's bottom-left corner, as on a graph; a
// scene counts it down from the top, as a canvas does. flipY turns either into
// the other, for the console and the properties panel. Scenes do not change.
export const flipY = y => H - y;

export const THEMES = {
  paper: {
    name: "Paper", bg: "#fbf9f4", ink: "#2b2925", muted: "#7c766b", accent: "#a83a2a",
    serif: '"Iowan Old Style", Charter, "Source Serif 4", Cambria, Georgia, serif',
    sans: 'system-ui, -apple-system, "Segoe UI", sans-serif',
    palette: ["#a83a2a", "#3e7a50", "#a6741f", "#4a6a8f", "#94406a", "#6b7a3a", "#c4823c", "#5d5a8c"],
  },
  night: {
    name: "Night", bg: "#0f1115", ink: "#ffffff", muted: "#8a909c", accent: "#7aa2ff",
    serif: 'Georgia, "Source Serif 4", serif',
    sans: "system-ui, sans-serif",
    palette: ["#7aa2ff", "#ff9e64", "#7ee0a0", "#e6b450", "#f7768e", "#bb9af7", "#2ac3de", "#c0caf5"],
  },
};

export const EASES = {
  inOut: t => (t < 0.5 ? 4 * t * t * t : 1 - Math.pow(-2 * t + 2, 3) / 2),
  out: t => 1 - Math.pow(1 - t, 3),
  linear: t => t,
  // A light overshoot that settles: things landing in place.
  spring: t => (t >= 1 ? 1 : 1 - Math.exp(-6 * t) * Math.cos(9 * t) * (1 - t)),
};
export const ENTERS = ["fade", "draw", "grow", "rise", "count"];

const NUM_PROPS = ["x", "y", "w", "h", "rot", "round", "opacity", "size", "ax", "ay", "inner", "sweep", "width", "bend"];
const CITE_RE = /\[((?:-?@[^\]\s;]+[^\];]*;?\s*)+)\]/g;      // [@a; @b] → "@a; @b"
const clamp = (v, a = 0, b = 1) => Math.max(a, Math.min(b, v));
export const rad = o => ((o.rot || 0) * Math.PI) / 180;

// ---------- scenes ----------

let idCounter = 0;
export const slideId = () => "s" + Date.now().toString(36) + (idCounter++).toString(36);

export function newScene(theme = "paper") {
  const t = THEMES[theme] || THEMES.paper;
  return normalize({
    version: 2, theme, slides: [{
      hold: 1, transition: 1, objects: [
        { id: "title", type: "textbox", x: 640, y: 300, w: 1000, h: 0, text: "# Title of the talk", size: 64, font: "serif", align: "center", fill: t.ink },
        { id: "subtitle", type: "textbox", x: 640, y: 420, w: 900, h: 0, text: "Your name · venue", size: 30, font: "sans", align: "center", fill: t.muted },
      ],
    }],
  });
}

// normalize upgrades any scene, ryusei's version 1 included, in place:
// every field the engine reads gets its default.
export function normalize(scene, { theme } = {}) {
  scene.version = 2;
  scene.theme = THEMES[scene.theme] ? scene.theme : theme || (scene.background ? "night" : "paper");
  if (!Array.isArray(scene.slides) || !scene.slides.length) scene.slides = [{ objects: [] }];
  const seen = new Set();
  for (const s of scene.slides) {
    if (!s.id || seen.has(s.id)) s.id = slideId();
    seen.add(s.id);
    s.hold ??= scene.hold ?? 0.6;
    s.transition ??= scene.transition ?? 1;
    s.stepTime ??= 0.4;
    s.advance ??= "click";
    s.notes ??= "";
    s.objects ??= [];
    for (const o of s.objects) {
      o.ax ??= 0; o.ay ??= 0; o.rot ??= 0; o.opacity ??= 1;
      o.x ??= W / 2; o.y ??= H / 2; o.w ??= 0; o.h ??= 0;
      if (o.type === "line") { o.points ??= [[-0.5, 0], [0.5, 0]]; o.width ??= 6; o.arrow ??= "end"; o.bend ??= 0; o.sweep ??= 1; }
    }
  }
  delete scene.hold;
  delete scene.transition;
  return scene;
}

export const themeOf = scene => THEMES[scene.theme] || THEMES.paper;
export const bgOf = scene => scene.background || themeOf(scene).bg;

// ---------- build steps → keyframes ----------

// Last step of a slide: the highest step any object appears or leaves on.
export function stepsOf(slide) {
  let k = 0;
  for (const o of slide.objects) k = Math.max(k, o.step || 0, o.exit || 0);
  return k;
}
const shownAt = (o, j) => (o.step || 0) <= j && !(o.exit > 0 && o.exit <= j);

// keyframes turns slides into the frames a presentation steps through:
// [{slide, si, step, objects, hold, next}] where next is the time to
// animate into the following keyframe.
export function keyframes(scene) {
  const out = [];
  scene.slides.forEach((s, si) => {
    const k = stepsOf(s);
    for (let j = 0; j <= k; j++) {
      const last = j === k;
      out.push({
        slide: s, si, step: j, objects: s.objects.filter(o => shownAt(o, j)),
        hold: s.hold, next: last ? s.transition : s.stepTime, camera: s.camera,
        advance: s.advance,
      });
    }
  });
  return out;
}

// Timed playback (preview, video and GIF export): every keyframe holds for
// its slide's hold; slides that wait for a click hold at least 1.5 s.
const holdOf = kf => (kf.advance === "click" ? Math.max(kf.hold, 1.5) : kf.hold);
export function timeline(kfs) {
  return kfs.reduce((t, kf, i) => t + holdOf(kf) + (i < kfs.length - 1 ? kf.next : 0), 0);
}
// frameAt answers the frame at a time: {objects, camera, still} where still
// is the keyframe when nothing moves (so exports can merge held frames).
export function frameAt(kfs, time, palette) {
  for (let i = 0; i < kfs.length; i++) {
    const kf = kfs[i], h = holdOf(kf);
    if (time < h || i === kfs.length - 1) return { objects: kf.objects, camera: kf.camera, still: kf };
    time -= h;
    if (time < kf.next) return transition(kf, kfs[i + 1], time / kf.next, palette);
    time -= kf.next;
  }
  const kf = kfs[kfs.length - 1];
  return { objects: kf.objects, camera: kf.camera, still: kf };
}
// palette: the theme's chart colours, for charts that leave colours unset.
export function transition(a, b, t, palette) {
  return { objects: between(a.objects, b.objects, t, palette), camera: lerpCamera(a.camera, b.camera, EASES.inOut(clamp(t))) };
}

// ---------- morphing ----------

function hexToRgb(h) {
  const n = parseInt(String(h).slice(1, 7), 16) || 0;
  return [(n >> 16) & 255, (n >> 8) & 255, n & 255];
}
export function lerpColor(a, b, t) {
  if (!a || !b || a === b) return b || a;
  const A = hexToRgb(a), B = hexToRgb(b);
  return "#" + A.map((v, i) => Math.round(v + (B[i] - v) * t).toString(16).padStart(2, "0")).join("");
}
export const anchorOf = o => toWorld(o, (o.ax || 0) * o.w, (o.ay || 0) * o.h);

export function lerpObj(a, b, t, palette) {
  const o = { ...b };
  for (const k of NUM_PROPS) {
    if (typeof a[k] === "number" && typeof b[k] === "number") o[k] = a[k] + (b[k] - a[k]) * t;
  }
  if (a.fill && b.fill) o.fill = lerpColor(a.fill, b.fill, t);
  // Charts: values and colours morph slice by slice / bar by bar. Missing
  // entries count as 0, so added slices grow in and removed ones shrink away.
  if (Array.isArray(a.values) && Array.isArray(b.values)) {
    const n = Math.max(a.values.length, b.values.length);
    o.values = Array.from({ length: n }, (_, i) => (a.values[i] ?? 0) + ((b.values[i] ?? 0) - (a.values[i] ?? 0)) * t);
    o.colors = Array.from({ length: n }, (_, i) => lerpColor(colorAt(a, i, palette), colorAt(b, i, palette), t));
  }
  if (Array.isArray(a.points) && Array.isArray(b.points) && a.points.length === b.points.length) {
    o.points = a.points.map((p, i) => [p[0] + (b.points[i][0] - p[0]) * t, p[1] + (b.points[i][1] - p[1]) * t]);
  }
  // Move the anchor in a straight line and rebuild the centre from it, so
  // an object rotating about an off-centre anchor swings in an arc.
  const A = anchorOf(a), B = anchorOf(b);
  const P = { x: A.x + (B.x - A.x) * t, y: A.y + (B.y - A.y) * t };
  const r = rad(o), lx = (o.ax || 0) * o.w, ly = (o.ay || 0) * o.h;
  o.x = P.x - (lx * Math.cos(r) - ly * Math.sin(r));
  o.y = P.y - (lx * Math.sin(r) + ly * Math.cos(r));
  return o;
}

// What an object shows, apart from where it is: when it differs between two
// keyframes the object crossfades along its morph path instead of morphing.
const content = o => o.type + "\u0000" + (o.text ?? "") + "\u0000" + (o.src ?? "") + "\u0000" + (o.keys ?? []).join(";") + "\u0000" + (o.scope ?? "");

// Local progress of one object inside a transition: delay shifts its start,
// ease shapes it.
function local(o, t) {
  const d = clamp(o.delay || 0, 0, 0.95);
  return (EASES[o.ease] || EASES.inOut)(clamp((t - d) / (1 - d)));
}

// The look of an object before it arrives (or after it leaves), by its enter
// effect; t is how far in it is (0 = not yet, 1 = there).
function entering(o, t) {
  switch (o.enter) {
    case "draw":
      if (o.type === "line") return { ...o, sweep: (o.sweep ?? 1) * t };
      if (o.type === "pie" || o.type === "bar") return { ...o, sweep: (o.sweep ?? 1) * t };
      return { ...o, alpha: t };
    case "grow": {
      const s = { ...o, w: o.w * t, h: o.h * t, size: o.size ? o.size * t : o.size, alpha: Math.min(1, t * 3) };
      const A = anchorOf(o);             // grow about the anchor
      const r = rad(o), lx = (o.ax || 0) * s.w, ly = (o.ay || 0) * s.h;
      s.x = A.x - (lx * Math.cos(r) - ly * Math.sin(r));
      s.y = A.y - (lx * Math.sin(r) + ly * Math.cos(r));
      s.scale = t;
      return s;
    }
    case "rise":
      return { ...o, y: o.y + 40 * (1 - t), alpha: t };
    case "count":
      return Array.isArray(o.values) ? { ...o, values: o.values.map(v => v * t), alpha: Math.min(1, t * 4) } : { ...o, alpha: t };
    default:
      return { ...o, alpha: t };
  }
}

// Objects to draw partway (t in 0..1, not yet eased) from keyframe A to B.
export function between(A, B, t, palette) {
  const inA = new Map(A.map(o => [o.id, o]));
  const inB = new Set(B.map(o => o.id));
  const out = [];
  for (const a of A) if (!inB.has(a.id)) out.push(entering(a, 1 - local(a, t)));    // leaving
  for (const b of B) {
    const a = inA.get(b.id), u = local(b, t);
    if (!a) { out.push(entering(b, u)); continue; }                                    // arriving
    const mid = lerpObj(a, b, u, palette);
    if (content(a) === content(b)) out.push(mid);                                     // pure morph
    else {                                                                            // crossfade along the same path
      out.push({ ...a, ...pick(mid, ["x", "y", "w", "h", "rot", "opacity"]), alpha: 1 - u });
      out.push({ ...mid, alpha: u });
    }
  }
  return out;
}
const pick = (o, ks) => Object.fromEntries(ks.map(k => [k, o[k]]));

export const CAMERA0 = { x: W / 2, y: H / 2, zoom: 1 };
export function lerpCamera(a, b, t) {
  const A = a || CAMERA0, B = b || CAMERA0;
  if (A === B) return a;
  // Interpolate zoom geometrically so a fly-in feels even.
  const z = Math.exp(Math.log(A.zoom) + (Math.log(B.zoom) - Math.log(A.zoom)) * t);
  return { x: A.x + (B.x - A.x) * t, y: A.y + (B.y - A.y) * t, zoom: z };
}

// ---------- geometry ----------

export function toWorld(o, lx, ly) {
  const r = rad(o), c = Math.cos(r), s = Math.sin(r);
  return { x: o.x + lx * c - ly * s, y: o.y + lx * s + ly * c };
}
export function toLocal(o, p) {
  const r = -rad(o), c = Math.cos(r), s = Math.sin(r), dx = p.x - o.x, dy = p.y - o.y;
  return { x: dx * c - dy * s, y: dx * s + dy * c };
}
export function colorAt(o, i, palette) {
  const p = palette || THEMES.night.palette;
  return o.colors?.[i] ?? p[i % p.length];
}

// ---------- citations ----------

// citationGroups lists every citation the audience sees, in reading order:
// slide by slide, objects in stacking order, then position in the text.
// Speaker notes are left out, so numeric styles count only what is shown.
export function citationGroups(scene) {
  const out = [];
  for (const s of scene.slides) for (const o of s.objects) out.push(...groupsIn(o));
  return out;
}
export function groupsIn(o) {
  if (o.type === "cite") return o.keys?.length ? [o.keys.map(k => "@" + k).join("; ")] : [];
  if (o.type !== "textbox" && o.type !== "text") return [];
  return [...String(o.text || "").matchAll(CITE_RE)].map(m => m[1].trim());
}
export function keysIn(group) {
  return [...group.matchAll(/-?@([^\s;\]]+)/g)].map(m => m[1].replace(/[.,]$/, ""));
}

// ---------- the renderer ----------

// A Renderer draws one scene. host options:
//   image(src)  → an HTMLImageElement or ImageBitmap for an image or figure
//                 (the editor loads /images and /fig URLs; the exported page
//                 passes data URLs); optional
//   onLoad()    → called when a picture finishes loading, to redraw
//   editing     → mark missing citations and empty boxes
export class Renderer {
  constructor(scene, host = {}) {
    this.scene = scene;
    this.host = host;
    this.cites = { inText: new Map(), refs: {}, order: [], missing: new Set(), numeric: false };
    this.images = new Map();
    const c = (typeof OffscreenCanvas !== "undefined") ? new OffscreenCanvas(8, 8) : document.createElement("canvas");
    this.mctx = c.getContext("2d");
  }

  get theme() { return themeOf(this.scene); }

  // setCites takes the server's answer for citationGroups(scene) (see
  // cite.Rendered): groups[i] formats as rendered.inText[i].
  setCites(groups, rendered) {
    const m = new Map();
    groups.forEach((g, i) => m.set(g, rendered?.inText?.[i] ?? "[" + g + "]"));
    this.cites = {
      inText: m, refs: rendered?.refs || {}, order: rendered?.order || [],
      missing: new Set(rendered?.missing || []), numeric: !!rendered?.style?.numeric,
    };
  }
  citeText(group) { return this.cites.inText.get(group) ?? "[" + group + "]"; }
  citeMissing(group) { return keysIn(group).some(k => this.cites.missing.has(k)); }

  // ---------- pictures ----------
  picture(src) {
    if (!src) return null;
    let e = this.images.get(src);
    if (!e) {
      const img = this.host.image ? this.host.image(src) : Object.assign(new Image(), { src });
      e = { img, ok: !!(img && img.complete && img.naturalWidth) };
      if (img && !e.ok) {
        img.addEventListener?.("load", () => { e.ok = true; this.host.onLoad?.(); });
        img.addEventListener?.("error", () => { e.failed = true; this.host.onLoad?.(); });
      }
      this.images.set(src, e);
    }
    return e;
  }
  // ready resolves once every picture the scene uses has loaded (or failed),
  // so frames and exports never catch one half-drawn.
  async ready() {
    const srcs = new Set();
    for (const s of this.scene.slides) for (const o of s.objects) if (o.src) srcs.add(o.src);
    await Promise.all([...srcs].map(src => {
      const e = this.picture(src);
      if (!e?.img || e.ok || e.failed) return null;
      return new Promise(r => { e.img.addEventListener("load", r, { once: true }); e.img.addEventListener("error", r, { once: true }); setTimeout(r, 8000); });
    }));
  }
  forget(src) { this.images.delete(src); }

  // ---------- measuring ----------
  // measure sets w and h for objects whose size comes from their content:
  // text, text boxes (height), citation chips and reference lists (layout).
  measure(o, slide) {
    const th = this.theme;
    if (o.type === "text") {
      this.mctx.font = `600 ${o.size}px ${th.sans}`;
      o.w = Math.ceil(this.mctx.measureText(o.text || "").width);
      o.h = Math.ceil(o.size * 1.2);
    } else if (o.type === "textbox") {
      const lay = this.layoutText(o);
      o.h = Math.max(o.size * 1.3, lay.height);
      o._lay = lay;
    } else if (o.type === "cite") {
      const g = groupsIn(o)[0] || "";
      this.mctx.font = `${o.size || 20}px ${th.sans}`;
      o.w = Math.ceil(this.mctx.measureText(g ? this.citeText(g) : "[cite]").width) + 2;
      o.h = Math.ceil((o.size || 20) * 1.3);
    } else if (o.type === "refs") {
      o._lay = this.layoutRefs(o, slide);
    } else if ((o.type === "image" || o.type === "figure") && o.h === 0) {
      const e = this.picture(o.src);
      if (e?.ok) o.h = Math.round(o.w * (e.img.naturalHeight / e.img.naturalWidth));
    }
  }
  measureSlide(s) { s.objects.forEach(o => this.measure(o, s)); }
  measureAll() { this.scene.slides.forEach(s => this.measureSlide(s)); }

  // ---------- rich text ----------
  // A text box holds a little Markdown: "# " for a heading line, "- " for a
  // bullet, **bold**, *italic* and [@key] citations. layoutText wraps it to
  // the box's width.
  fontFor(o, run, size) {
    const th = this.theme;
    const family = (o.font === "serif" || run.heading) ? th.serif : th.sans;
    return `${run.italic ? "italic " : ""}${run.bold || run.heading ? "600 " : ""}${size}px ${family}`;
  }
  layoutText(o) {
    const size = o.size || 32, lh = 1.3, width = Math.max(20, o.w), ctx = this.mctx;
    const lines = [];
    let y = 0;
    for (const raw of String(o.text ?? "").split("\n")) {
      let text = raw, heading = false, bullet = false, s = size;
      if (/^#\s+/.test(text)) { heading = true; text = text.replace(/^#\s+/, ""); s = size * 1.25; }
      else if (/^[-*]\s+/.test(text)) { bullet = true; text = text.replace(/^[-*]\s+/, ""); }
      const indent = bullet ? s * 1.1 : 0;
      const runs = this.inline(text).map(r => ({ ...r, heading }));
      // Words keep their run's style; a citation never splits.
      const words = [];
      for (const r of runs) {
        const parts = r.cite ? [r.text] : r.text.split(/(\s+)/);
        for (const p of parts) if (p) words.push({ ...r, text: p, space: /^\s+$/.test(p) });
      }
      let line = { runs: [], width: 0, size: s, bullet, indent, y: 0 }, first = true;
      const flush = () => {
        while (line.runs.length && line.runs[line.runs.length - 1].space) line.width -= line.runs.pop().w;
        line.y = y + s * lh * 0.5 + (first ? 0 : 0);
        lines.push(line);
        y += s * lh;
        first = false;
        line = { runs: [], width: 0, size: s, bullet: false, indent, y: 0 };
      };
      for (const wd of words) {
        ctx.font = this.fontFor(o, wd, s);
        const w = ctx.measureText(wd.text).width;
        if (wd.space && !line.runs.length) continue;
        if (!wd.space && line.width + w > width - indent && line.runs.length) flush();
        line.runs.push({ ...wd, w });
        line.width += w;
      }
      flush();
      if (heading) y += s * 0.15;
    }
    return { lines, height: Math.ceil(y) };
  }
  // inline splits a line into runs: plain, bold, italic, and citations.
  inline(text) {
    const out = [];
    let bold = false, italic = false, i = 0, buf = "";
    const push = extra => { if (buf) out.push({ text: buf, bold, italic, ...extra }); buf = ""; };
    while (i < text.length) {
      if (text[i] === "[" && text[i + 1] === "@" || text.startsWith("[-@", i)) {
        const end = text.indexOf("]", i);
        if (end > 0) {
          push();
          const g = text.slice(i + 1, end).trim();
          out.push({ text: this.citeText(g), bold: false, italic: false, cite: g, missing: this.citeMissing(g) });
          i = end + 1;
          continue;
        }
      }
      if (text.startsWith("**", i)) { push(); bold = !bold; i += 2; continue; }
      if (text[i] === "*" || text[i] === "_" && (i === 0 || /\W/.test(text[i - 1]))) { push(); italic = !italic; i += 1; continue; }
      buf += text[i++];
    }
    push();
    return out;
  }

  // ---------- reference lists ----------
  // The keys a reference list shows: those cited on its slide, or in the
  // whole deck, in the style's reference-list order.
  refKeys(o, slide) {
    let keys = this.cites.order;
    if ((o.scope || "slide") === "slide" && slide) {
      const on = new Set();
      for (const x of slide.objects) for (const g of groupsIn(x)) keysIn(g).forEach(k => on.add(k));
      keys = keys.filter(k => on.has(k));
    }
    return keys.slice(o.from || 0);
  }
  layoutRefs(o, slide) {
    const keys = this.refKeys(o, slide);
    const width = Math.max(40, o.w), ctx = this.mctx, th = this.theme;
    const fit = size => {
      const lh = size * 1.3, lines = [];
      let y = 0, shown = 0;
      for (const k of keys) {
        const ref = this.cites.refs[k];
        if (!ref) continue;
        const runs = [...(this.cites.numeric && ref.num ? [{ text: ref.num + ". " }] : []), ...ref.runs];
        const words = [];
        for (const r of runs) for (const p of r.text.split(/(\s+)/)) if (p) words.push({ text: p, italic: !!r.italic, space: /^\s+$/.test(p) });
        let line = { runs: [], width: 0 }, firstLine = true;
        const hang = size * 1.2;
        const start = y;
        const flush = () => { line.y = y + lh / 2; line.indent = firstLine ? 0 : hang; lines.push(line); y += lh; firstLine = false; line = { runs: [], width: 0 }; };
        for (const wd of words) {
          ctx.font = `${wd.italic ? "italic " : ""}${size}px ${th.sans}`;
          const w = ctx.measureText(wd.text).width;
          if (wd.space && !line.runs.length) continue;
          if (!wd.space && line.width + w > width - (firstLine ? 0 : hang) && line.runs.length) flush();
          line.runs.push({ ...wd, w }); line.width += w;
        }
        if (line.runs.length) flush();
        y += size * 0.35;
        if (o.h && y > o.h) { lines.splice(lines.findIndex(l => l.y > start), Infinity); y = start; break; }
        shown++;
      }
      return { lines, height: y, size, shown, total: keys.length };
    };
    let size = o.size || 18;
    let lay = fit(size);
    while (o.h && lay.shown < lay.total && size > 12) lay = fit(--size);
    lay.overflow = lay.total - lay.shown;
    return lay;
  }

  // ---------- drawing ----------
  drawFrame(c, frame, { scale = 1, camera = undefined, background = true } = {}) {
    const objects = Array.isArray(frame) ? frame : frame.objects;
    const cam = camera === undefined ? (Array.isArray(frame) ? null : frame.camera) : camera;
    c.save();
    c.setTransform(scale, 0, 0, scale, 0, 0);
    if (background) { c.fillStyle = bgOf(this.scene); c.fillRect(0, 0, W, H); }
    if (cam) { c.translate(W / 2, H / 2); c.scale(cam.zoom, cam.zoom); c.translate(-cam.x, -cam.y); }
    for (const o of objects) this.drawObject(c, o);
    c.restore();
  }

  drawObject(c, o) {
    const a = (o.opacity ?? 1) * (o.alpha ?? 1);
    if (a <= 0.001) return;
    const th = this.theme;
    c.save();
    c.translate(o.x, o.y);
    c.rotate(rad(o));
    c.globalAlpha = clamp(a);
    c.fillStyle = o.fill || th.ink;
    switch (o.type) {
      case "box": {
        const r = clamp(o.round || 0) * Math.min(Math.abs(o.w), Math.abs(o.h)) / 2;
        c.beginPath(); c.roundRect(-o.w / 2, -o.h / 2, Math.abs(o.w), Math.abs(o.h), r); c.fill();
        break;
      }
      case "pie": this.drawPie(c, o); break;
      case "bar": this.drawBars(c, o); break;
      case "text":
        c.font = `600 ${o.size}px ${th.sans}`;
        c.textAlign = "center"; c.textBaseline = "middle";
        c.fillText(o.text || "", 0, 0);
        break;
      case "textbox": this.drawText(c, o); break;
      case "cite": {
        const g = groupsIn(o)[0];
        c.font = `${o.size || 20}px ${th.sans}`;
        c.textAlign = "left"; c.textBaseline = "middle";
        if (this.host.editing && g && this.citeMissing(g)) c.fillStyle = th.accent;
        c.fillText(g ? this.citeText(g) : "[cite]", -o.w / 2, 0);
        break;
      }
      case "refs": this.drawRefs(c, o); break;
      case "image": case "figure": this.drawPicture(c, o); break;
      case "line": this.drawLine(c, o); break;
    }
    c.restore();
  }

  drawText(c, o) {
    const lay = (o._lay && o._lay.forText === o.text + o.w + o.size + o.font) ? o._lay : this.layoutText(o);
    lay.forText = o.text + o.w + o.size + o.font;
    o._lay = lay;
    const th = this.theme, scale = o.scale ?? 1;
    if (scale !== 1) c.scale(scale, scale);
    c.textBaseline = "middle";
    const top = -(o.h / scale) / 2;
    for (const line of lay.lines) {
      const inner = line.width + line.indent;
      let x = o.align === "center" ? -inner / 2 : o.align === "right" ? o.w / 2 - inner : -o.w / 2;
      const y = top + line.y;
      if (line.bullet) {
        c.save(); c.fillStyle = th.accent;
        c.beginPath(); c.arc(x + line.size * 0.35, y, line.size * 0.13, 0, Math.PI * 2); c.fill();
        c.restore();
      }
      x += line.indent;
      for (const r of line.runs) {
        c.font = this.fontFor(o, r, line.size);
        c.fillStyle = r.cite ? (this.host.editing && r.missing ? th.accent : (o.fill || th.ink)) : (o.fill || th.ink);
        c.textAlign = "left";
        c.fillText(r.text, x, y);
        x += r.w;
      }
    }
    if (this.host.editing && !String(o.text || "").trim()) {
      c.strokeStyle = th.muted; c.setLineDash([6, 6]); c.strokeRect(-o.w / 2, -o.h / 2, o.w, o.h);
    }
  }

  drawRefs(c, o) {
    const lay = o._lay || this.layoutRefs(o);
    const th = this.theme;
    c.textBaseline = "middle"; c.textAlign = "left";
    c.fillStyle = o.fill || th.muted;
    const top = -o.h / 2;
    if (!lay.lines.length && this.host.editing) {
      c.font = `italic ${lay.size}px ${th.sans}`;
      c.fillText((o.scope || "slide") === "slide" ? "References cited on this slide appear here" : "References cited in the deck appear here", -o.w / 2, top + lay.size);
    }
    for (const line of lay.lines) {
      let x = -o.w / 2 + line.indent;
      for (const r of line.runs) {
        c.font = `${r.italic ? "italic " : ""}${lay.size}px ${th.sans}`;
        c.fillText(r.text, x, top + line.y);
        x += r.w;
      }
    }
    if (this.host.editing && lay.overflow > 0) {
      c.fillStyle = th.accent;
      c.font = `600 14px ${th.sans}`;
      c.fillText(`+${lay.overflow} more do not fit`, -o.w / 2, o.h / 2 + 12);
    }
  }

  drawPicture(c, o) {
    const e = this.picture(o.src);
    const w = Math.abs(o.w), h = Math.abs(o.h) || w * 0.6;
    if (e?.ok) {
      const iw = e.img.naturalWidth || e.img.width, ih = e.img.naturalHeight || e.img.height;
      const k = Math.min(w / iw, h / ih);                // fit inside the box
      c.drawImage(e.img, -iw * k / 2, -ih * k / 2, iw * k, ih * k);
    } else if (this.host.editing) {
      c.strokeStyle = this.theme.muted; c.setLineDash([8, 6]); c.lineWidth = 2;
      c.strokeRect(-w / 2, -h / 2, w, h);
      c.fillStyle = this.theme.muted; c.font = `16px ${this.theme.sans}`; c.textAlign = "center"; c.textBaseline = "middle";
      c.fillText(e?.failed ? "Could not load " + o.src : o.type === "figure" ? "Drawing the figure…" : "Loading…", 0, 0);
    }
  }

  // Lines: points are fractions of w and h around the centre, so a line
  // moves, rotates and resizes like any other object. bend curves it; sweep
  // (0..1) is how much is drawn, which animates as a draw-in.
  linePath(o) {
    const P = o.points.map(([x, y]) => [x * o.w, y * o.h]);
    const [a, b] = [P[0], P[P.length - 1]];
    const mx = (a[0] + b[0]) / 2, my = (a[1] + b[1]) / 2;
    const len = Math.hypot(b[0] - a[0], b[1] - a[1]) || 1;
    const nx = -(b[1] - a[1]) / len, ny = (b[0] - a[0]) / len;
    const ctrl = [mx + nx * (o.bend || 0) * len * 0.5, my + ny * (o.bend || 0) * len * 0.5];
    return t => {   // a point along the quadratic curve
      const u = 1 - t;
      return [u * u * a[0] + 2 * u * t * ctrl[0] + t * t * b[0], u * u * a[1] + 2 * u * t * ctrl[1] + t * t * b[1]];
    };
  }
  drawLine(c, o) {
    const s = clamp(o.sweep ?? 1);
    if (s <= 0.001) return;
    const at = this.linePath(o), n = 48;
    c.strokeStyle = o.fill || this.theme.ink;
    c.lineWidth = o.width || 6; c.lineCap = "round"; c.lineJoin = "round";
    c.beginPath();
    const p0 = at(0); c.moveTo(p0[0], p0[1]);
    for (let i = 1; i <= n; i++) { const p = at((i / n) * s); c.lineTo(p[0], p[1]); }
    c.stroke();
    const head = (tip, from) => {
      const ang = Math.atan2(tip[1] - from[1], tip[0] - from[0]), L = Math.max(14, (o.width || 6) * 3.2);
      c.beginPath();
      c.moveTo(tip[0] + Math.cos(ang) * L * 0.25, tip[1] + Math.sin(ang) * L * 0.25);
      c.lineTo(tip[0] - Math.cos(ang - 0.5) * L, tip[1] - Math.sin(ang - 0.5) * L);
      c.lineTo(tip[0] - Math.cos(ang + 0.5) * L, tip[1] - Math.sin(ang + 0.5) * L);
      c.closePath(); c.fillStyle = c.strokeStyle; c.fill();
    };
    if (o.arrow === "end" || o.arrow === "both") head(at(s), at(Math.max(0, s - 0.04)));
    if ((o.arrow === "start" || o.arrow === "both")) head(at(0), at(Math.min(s, 0.04)));
  }

  // Pie/donut: slices drawn clockwise from 12 o'clock (rot turns the whole pie).
  // sweep (0..1) reveals the pie like a clock hand; inner (0..1) makes a donut.
  drawPie(c, o) {
    const vals = (o.values || []).map(v => Math.max(0, v));
    const total = vals.reduce((a, b) => a + b, 0);
    if (!total) return;
    const rx = Math.abs(o.w) / 2, ry = Math.abs(o.h) / 2;
    if (rx < 0.5) return;
    const inner = clamp(o.inner || 0, 0, 0.95);
    const end = clamp(o.sweep ?? 1) * Math.PI * 2;
    c.save();
    c.scale(1, ry / rx);
    let a = 0;
    vals.forEach((v, i) => {
      const a1 = Math.min(a + (v / total) * Math.PI * 2, end);
      if (a1 > a) {
        c.beginPath();
        c.arc(0, 0, rx, a - Math.PI / 2, a1 - Math.PI / 2);
        if (inner) c.arc(0, 0, rx * inner, a1 - Math.PI / 2, a - Math.PI / 2, true);
        else c.lineTo(0, 0);
        c.closePath();
        c.fillStyle = colorAt(o, i, this.theme.palette);
        c.fill();
      }
      a += (v / total) * Math.PI * 2;
    });
    c.restore();
  }

  // Bars: evenly spaced in the w×h box, growing up from its bottom edge.
  // Heights are relative to the largest value; sweep (0..1) grows them in.
  drawBars(c, o) {
    const vals = o.values || [];
    if (!vals.length) return;
    const max = Math.max(...vals.map(Math.abs), 1e-9);
    const n = vals.length, slot = o.w / n, bw = slot * 0.7;
    const grow = clamp(o.sweep ?? 1);
    vals.forEach((v, i) => {
      const bh = (Math.max(0, v) / max) * o.h * grow;
      if (bh <= 0) return;
      c.fillStyle = colorAt(o, i, this.theme.palette);
      c.beginPath();
      c.roundRect(-o.w / 2 + i * slot + (slot - bw) / 2, o.h / 2 - bh, bw, bh, Math.min(6, bw / 4, bh / 2));
      c.fill();
    });
  }

  // Every slide's final look (its last build step), for thumbnails, frames
  // and PDF pages.
  finalFrame(slide) {
    const k = stepsOf(slide);
    return { objects: slide.objects.filter(o => shownAt(o, k)), camera: slide.camera };
  }
}

// A small, stable hash (FNV-1a, 32-bit) for telling when a slide's picture changed.
export function hash(str) {
  let h = 0x811c9dc5;
  for (let i = 0; i < str.length; i++) { h ^= str.charCodeAt(i); h = Math.imul(h, 0x01000193); }
  return (h >>> 0).toString(16).padStart(8, "0");
}
