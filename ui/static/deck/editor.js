// The deck editor: ryusei's Morph-style editor, moved into kenrei.
//
// The engine (engine.js) draws and animates; this file is the editing on
// top: selecting, moving, resizing and rotating objects, the slide list,
// the properties panel, and kenrei's own parts: citations formatted by the
// library's reference style, text edited in the Write page's editor (so
// [@ completion, suggestions and argument checks work on slides), figures
// from flows, pictures, the draft a deck came from, autosave, and each
// slide's picture for thumbnails and PDF.

import {
  W, H, MIN, flipY, THEMES, EASES, ENTERS, normalize, newScene, slideId, keyframes, timeline, frameAt,
  stepsOf, toWorld, toLocal, anchorOf, rad, citationGroups, groupsIn, keysIn, Renderer, hash,
} from "./engine.js";
import { readBoot, fetchCites, cleanScene } from "./common.js";
import { GifWriter } from "./gif.js";
import { buildHTML } from "./export.js";
import { buildPPTX } from "./pptx.js";
import { mountConsole } from "./console.js";

const $ = id => document.getElementById(id);
const boot = readBoot();
const deckId = boot.id;
let style = boot.style || "apa";

const scene = normalize(boot.scene || newScene("paper"), { theme: "paper" });
const canvas = $("dk-stage");
const ctx = canvas.getContext("2d");
const renderer = new Renderer(scene, { editing: true, onLoad: () => { measureAll(); render(); renderSlides(); } });

let cur = 0;               // current slide
let sel = new Set();       // selected object ids
let drag = null;
let clipboard = [];
let playing = null;        // {stop()} while previewing or recording

const slide = () => scene.slides[cur];
const selObjs = () => slide().objects.filter(o => sel.has(o.id));
const single = () => { const s = selObjs(); return s.length === 1 ? s[0] : null; };
const theme = () => THEMES[scene.theme] || THEMES.paper;
const ACCENT = "#d0573f", ANCHOR = "#c4823c";

// ---------- status ----------

const statusEl = $("deck-status");
let statusTimer = null;
function setStatus(s, sticky = false) {
  statusEl.textContent = s;
  clearTimeout(statusTimer);
  if (!sticky && s) statusTimer = setTimeout(() => (statusEl.textContent = ""), 4000);
}

// ---------- the stage canvas ----------

// The canvas draws at the screen's pixel density; everything else works in
// slide units (1280 × 720).
let scale = 1;
function sizeCanvas() {
  const box = $("dk-stage-wrap").getBoundingClientRect();
  const k = Math.min((box.width - 24) / W, (window.innerHeight * 0.62) / H) || 0.5;
  const dpr = Math.min(window.devicePixelRatio || 1, 2);
  canvas.style.width = W * k + "px";
  canvas.style.height = H * k + "px";
  canvas.width = Math.round(W * k * dpr);
  canvas.height = Math.round(H * k * dpr);
  scale = k * dpr;
  render();
}
// Slide units per CSS pixel, so handles stay the same size on screen.
const px = () => W / canvas.getBoundingClientRect().width;

function measureAll() { renderer.measureAll(); }

function render() {
  if (playing) return;
  renderer.measureSlide(slide());
  renderer.drawFrame(ctx, { objects: slide().objects }, { scale, camera: null });
  ctx.save();
  ctx.setTransform(scale, 0, 0, scale, 0, 0);
  drawCamera();
  drawSteps();
  drawOverlay();
  ctx.restore();
}

// The slide's camera, when it zooms, is shown as a frame.
function drawCamera() {
  const cam = slide().camera;
  if (!cam || cam.zoom === 1 && cam.x === W / 2 && cam.y === H / 2) return;
  const w = W / cam.zoom, h = H / cam.zoom, k = px();
  ctx.save();
  ctx.strokeStyle = ANCHOR; ctx.lineWidth = 2 * k; ctx.setLineDash([10 * k, 6 * k]);
  ctx.strokeRect(cam.x - w / 2, cam.y - h / 2, w, h);
  ctx.fillStyle = ANCHOR; ctx.font = `${12 * k}px system-ui, sans-serif`; ctx.textBaseline = "bottom";
  ctx.fillText("Camera", cam.x - w / 2 + 2 * k, cam.y - h / 2 - 2 * k);
  ctx.restore();
}

// Objects that appear on a later build step carry a small step badge.
function drawSteps() {
  const k = px();
  for (const o of slide().objects) {
    if (!o.step && !o.exit) continue;
    const p = toWorld(o, -o.w / 2, -o.h / 2);
    const label = (o.step ? "▸" + (o.step + 1) : "") + (o.exit ? " ✕" + (o.exit + 1) : "");
    ctx.save();
    ctx.font = `600 ${11 * k}px system-ui, sans-serif`;
    const w = ctx.measureText(label).width + 8 * k;
    ctx.fillStyle = ANCHOR; ctx.globalAlpha = 0.9;
    ctx.fillRect(p.x, p.y - 16 * k, w, 15 * k);
    ctx.fillStyle = "#fff"; ctx.textBaseline = "middle";
    ctx.fillText(label, p.x + 4 * k, p.y - 8.5 * k);
    ctx.restore();
  }
}

function bounds(objs) {
  const pts = objs.flatMap(o => [[-1, -1], [1, -1], [1, 1], [-1, 1]].map(([sx, sy]) => toWorld(o, (sx * o.w) / 2, (sy * o.h) / 2)));
  const xs = pts.map(p => p.x), ys = pts.map(p => p.y);
  const b = { minX: Math.min(...xs), maxX: Math.max(...xs), minY: Math.min(...ys), maxY: Math.max(...ys) };
  return { ...b, cx: (b.minX + b.maxX) / 2, cy: (b.minY + b.maxY) / 2 };
}
const near = (a, b, r) => Math.hypot(a.x - b.x, a.y - b.y) <= r;
function rotateAround(p, c, a) {
  const cs = Math.cos(a), sn = Math.sin(a), dx = p.x - c.x, dy = p.y - c.y;
  return { x: c.x + dx * cs - dy * sn, y: c.y + dx * sn + dy * cs };
}

// Text boxes resize width only (height follows the text); text keeps its ratio.
const HANDLES = [[-1, -1], [0, -1], [1, -1], [1, 0], [1, 1], [0, 1], [-1, 1], [-1, 0]];
function handlesFor(o) {
  return HANDLES
    .filter(([sx, sy]) => {
      if (o.type === "text") return sx && sy;
      if (o.type === "textbox" || o.type === "cite") return sx && !sy;
      return true;
    })
    .map(([sx, sy]) => ({ sx, sy, ...toWorld(o, (sx * o.w) / 2, (sy * o.h) / 2) }));
}
function rotHandle() {
  const objs = selObjs();
  if (!objs.length) return null;
  if (objs.length === 1) return toWorld(objs[0], 0, -objs[0].h / 2 - 28 * px());
  const b = bounds(objs);
  return { x: b.cx, y: b.minY - 28 * px() };
}
function pivot() {
  const objs = selObjs();
  if (objs.length === 1) return anchorOf(objs[0]);
  const b = bounds(objs);
  return { x: b.cx, y: b.cy };
}
function crosshair(p, k) {
  ctx.beginPath();
  ctx.arc(p.x, p.y, 6 * k, 0, Math.PI * 2);
  ctx.moveTo(p.x - 10 * k, p.y); ctx.lineTo(p.x + 10 * k, p.y);
  ctx.moveTo(p.x, p.y - 10 * k); ctx.lineTo(p.x, p.y + 10 * k);
  ctx.stroke();
}

function drawOverlay() {
  const objs = selObjs(), k = px();
  ctx.save();
  ctx.strokeStyle = ACCENT;
  ctx.lineWidth = 1.5 * k;
  ctx.setLineDash([6 * k, 4 * k]);
  for (const o of objs) {
    ctx.save();
    ctx.translate(o.x, o.y);
    ctx.rotate(rad(o));
    ctx.strokeRect(-o.w / 2, -o.h / 2, o.w, o.h);
    ctx.restore();
  }
  if (objs.length > 1) {
    const b = bounds(objs);
    ctx.strokeRect(b.minX - 6 * k, b.minY - 6 * k, b.maxX - b.minX + 12 * k, b.maxY - b.minY + 12 * k);
  }
  ctx.setLineDash([]);
  if (objs.length) {
    const rh = rotHandle();
    const from = objs.length === 1 ? toWorld(objs[0], 0, -objs[0].h / 2) : { x: rh.x, y: rh.y + 22 * k };
    ctx.beginPath(); ctx.moveTo(from.x, from.y); ctx.lineTo(rh.x, rh.y); ctx.stroke();
    ctx.fillStyle = "#fff";
    ctx.beginPath(); ctx.arc(rh.x, rh.y, 6 * k, 0, Math.PI * 2); ctx.fill(); ctx.stroke();
    if (objs.length === 1) {
      for (const h of handlesFor(objs[0])) {
        ctx.save();
        ctx.translate(h.x, h.y);
        ctx.rotate(rad(objs[0]));
        ctx.fillRect(-4.5 * k, -4.5 * k, 9 * k, 9 * k);
        ctx.strokeRect(-4.5 * k, -4.5 * k, 9 * k, 9 * k);
        ctx.restore();
      }
    }
    ctx.strokeStyle = ANCHOR;
    crosshair(pivot(), k);
  }
  if (drag?.mode === "marquee") {
    const { p0, p1 } = drag;
    ctx.strokeStyle = ACCENT;
    ctx.fillStyle = "rgba(208, 87, 63, 0.1)";
    ctx.fillRect(p0.x, p0.y, p1.x - p0.x, p1.y - p0.y);
    ctx.strokeRect(p0.x, p0.y, p1.x - p0.x, p1.y - p0.y);
  }
  ctx.restore();
}

// ---------- objects ----------

const usedIds = () => new Set(scene.slides.flatMap(s => s.objects.map(o => o.id)));
function nextId(prefix, used = usedIds(), n = 1) {
  while (used.has(prefix + n)) n++;
  return prefix + n;
}
const idPrefix = id => id.replace(/\d+$/, "") || "obj";

function addObject(kind, extra = {}) {
  const t = theme();
  const base = { x: W / 2, y: H / 2, rot: 0, opacity: 1, round: 0, ax: 0, ay: 0 };
  let o;
  switch (kind) {
    case "textbox": o = { ...base, id: nextId("text"), type: "textbox", w: 760, h: 0, text: "", size: 32, font: "sans", align: "left", fill: t.ink }; break;
    case "rect": o = { ...base, id: nextId("box"), type: "box", w: 240, h: 140, fill: t.palette[2] }; break;
    case "circle": o = { ...base, id: nextId("circle"), type: "box", w: 140, h: 140, round: 1, fill: t.palette[1] }; break;
    case "line": o = { ...base, id: nextId("arrow"), type: "line", w: 320, h: 120, points: [[-0.5, 0.5], [0.5, -0.5]], width: 6, arrow: "end", bend: 0, sweep: 1, fill: t.ink }; break;
    case "pie": o = { ...base, id: nextId("pie"), type: "pie", w: 300, h: 300, values: [45, 30, 25], inner: 0, sweep: 1 }; break;
    case "bar": o = { ...base, id: nextId("bars"), type: "bar", w: 420, h: 260, values: [3, 5, 2, 4], sweep: 1 }; break;
    case "image": o = { ...base, id: nextId("image"), type: "image", w: 560, h: 0 }; break;
    case "figure": o = { ...base, id: nextId("figure"), type: "figure", w: 640, h: 0 }; break;
    case "cite": o = { ...base, id: nextId("cite"), type: "cite", keys: [], size: 20, fill: t.muted, y: H - 60 }; break;
    case "refs": o = { ...base, id: nextId("refs"), type: "refs", scope: "slide", size: 16, w: 1120, h: 120, y: H - 80, fill: t.muted }; break;
    default: return null;
  }
  Object.assign(o, extra);
  slide().objects.push(o);
  sel = new Set([o.id]);
  changed();
  return o;
}

function toScene(e) {
  const r = canvas.getBoundingClientRect();
  return { x: (e.clientX - r.left) * (W / r.width), y: (e.clientY - r.top) * (H / r.height) };
}
function hit(p) {
  const objs = slide().objects;
  for (let i = objs.length - 1; i >= 0; i--) {
    const l = toLocal(objs[i], p);
    if (Math.abs(l.x) <= Math.abs(objs[i].w) / 2 + 4 && Math.abs(l.y) <= Math.abs(objs[i].h) / 2 + 4) return objs[i];
  }
  return null;
}

// Resize from handle (sx, sy). The opposite edge or corner stays put; with
// sym (Alt) the centre stays put. keep (Shift) keeps the ratio.
function resize(o, s, p, sx, sy, sym, keep) {
  const L = toLocal(s, p);
  const text = o.type === "text";
  keep = keep || text;
  const extent = (sv, lv, size) => Math.max(MIN, sym ? 2 * Math.abs(lv) : sv * lv + size / 2);
  let w = s.w, h = s.h;
  if (sx) w = extent(sx, L.x, s.w);
  if (sy) h = extent(sy, L.y, s.h);
  if (keep && sx && sy) {
    const k = Math.max(w / s.w, h / s.h);
    w = s.w * k; h = s.h * k;
  }
  const cx = sym || !sx ? 0 : (sx * (w - s.w)) / 2;
  const cy = sym || !sy ? 0 : (sy * (h - s.h)) / 2;
  const c = toWorld(s, cx, cy);
  o.x = Math.round(c.x * 10) / 10;
  o.y = Math.round(c.y * 10) / 10;
  if (text) o.size = Math.max(6, Math.round((s.size * h) / s.h));
  else { o.w = Math.round(w); if (sy) o.h = Math.round(h); }
}

canvas.addEventListener("pointerdown", e => {
  if (playing || e.button !== 0) return;
  canvas.focus();
  const p = toScene(e), r = 9 * px(), objs = selObjs(), one = single();
  const begin = (mode, extra = {}) => {
    drag = { mode, p0: p, snap: new Map(selObjs().map(o => [o.id, structuredClone(o)])), moved: false, ...extra };
    canvas.setPointerCapture(e.pointerId);
  };
  if (objs.length) {
    // The anchor starts at the centre, where people also grab to move, so a
    // centred anchor is only picked up with Alt; once moved off-centre it's free.
    if (one && near(p, pivot(), r) && (e.altKey || one.ax || one.ay)) return begin("anchor");
    if (near(p, rotHandle(), r)) {
      const c = pivot();
      return begin("rotate", { c, a0: Math.atan2(p.y - c.y, p.x - c.x) });
    }
    if (one) {
      const h = handlesFor(one).find(h => near(p, h, r));
      if (h) return begin("resize", { sx: h.sx, sy: h.sy });
    }
  }
  const o = hit(p);
  const additive = e.shiftKey || e.ctrlKey || e.metaKey;
  if (o) {
    if (additive) {
      sel.has(o.id) ? sel.delete(o.id) : sel.add(o.id);
      setSel(sel);
      if (!sel.has(o.id)) return;
    } else if (!sel.has(o.id)) setSel([o.id]);
    return begin("move");
  }
  if (!additive) setSel([]);
  begin("marquee", { p1: p, base: new Set(sel) });
});

canvas.addEventListener("pointermove", e => {
  if (!drag) return;
  const p = toScene(e);
  const { mode, snap, p0 } = drag;
  drag.moved = true;
  if (mode === "move") {
    const dx = p.x - p0.x, dy = p.y - p0.y;
    for (const o of selObjs()) {
      const s = snap.get(o.id);
      if (s) { o.x = Math.round(s.x + dx); o.y = Math.round(s.y + dy); }
    }
  } else if (mode === "rotate") {
    let d = Math.atan2(p.y - drag.c.y, p.x - drag.c.x) - drag.a0;
    const step = Math.PI / 12;                                              // 15°
    const one = single();
    if (e.shiftKey && one) {        // snap the object's own angle, not the turn
      const s0 = (snap.get(one.id).rot * Math.PI) / 180;
      d = Math.round((s0 + d) / step) * step - s0;
    } else if (e.shiftKey) d = Math.round(d / step) * step;
    for (const o of selObjs()) {
      const s = snap.get(o.id);
      if (!s) continue;
      const c = rotateAround(s, drag.c, d);
      o.x = Math.round(c.x * 10) / 10;
      o.y = Math.round(c.y * 10) / 10;
      o.rot = Math.round((s.rot + (d * 180) / Math.PI) * 10) / 10;
    }
  } else if (mode === "resize") {
    const o = single();
    if (o) resize(o, snap.get(o.id), p, drag.sx, drag.sy, e.altKey, e.shiftKey);
  } else if (mode === "anchor") {
    const o = single();
    if (o) {
      const L = toLocal(o, p);
      let ax = L.x / o.w, ay = L.y / o.h;
      if (!e.altKey) {   // snap to corners, edge midpoints and centre
        for (const cx of [-0.5, 0, 0.5]) for (const cy of [-0.5, 0, 0.5]) {
          if (near(p, toWorld(o, cx * o.w, cy * o.h), 10 * px())) { ax = cx; ay = cy; }
        }
      }
      o.ax = Math.round(ax * 1000) / 1000;
      o.ay = Math.round(ay * 1000) / 1000;
    }
  } else if (mode === "marquee") {
    drag.p1 = p;
    const x0 = Math.min(p0.x, p.x), x1 = Math.max(p0.x, p.x), y0 = Math.min(p0.y, p.y), y1 = Math.max(p0.y, p.y);
    sel = new Set(drag.base);
    for (const o of slide().objects) if (o.x >= x0 && o.x <= x1 && o.y >= y0 && o.y <= y1) sel.add(o.id);
  }
  render();
  syncProps();
});

canvas.addEventListener("pointerup", () => {
  if (!drag) return;
  const { mode, moved } = drag;
  drag = null;
  if (mode === "marquee") { renderProps(); render(); }
  else if (moved) changed({ keepProps: true });
});

// Double-clicking a text box puts the cursor in its text.
canvas.addEventListener("dblclick", e => {
  const o = hit(toScene(e));
  if (!o) return;
  setSel([o.id]);
  if (textEditor) textEditor.view.focus();
  else props.querySelector("[data-key=keys], textarea")?.focus();
});

function setSel(ids) {
  sel = new Set(ids);
  renderProps();
  render();
}

function deleteSelected() {
  slide().objects = slide().objects.filter(o => !sel.has(o.id));
  sel = new Set();
  changed();
}
function duplicateObjects() {
  const clones = [], used = usedIds(), last = new Map();   // thousands may be selected
  for (const o of selObjs()) {
    const prefix = idPrefix(o.id), id = nextId(prefix, used, last.get(prefix));
    used.add(id);
    last.set(prefix, +id.slice(prefix.length));
    const c = { ...structuredClone(o), id, x: o.x + 20, y: o.y + 20 };
    slide().objects.push(c);
    clones.push(c.id);
  }
  if (!clones.length) return;
  sel = new Set(clones);
  changed();
}
function copySelected() {
  clipboard = selObjs().map(o => structuredClone(o));
  if (clipboard.length) setStatus(`Copied ${clipboard.length}`);
}
// Paste keeps the id when this slide does not have it yet, so a copied
// object morphs from its place on the other slide.
function paste() {
  if (!clipboard.length) return;
  const pasted = [];
  for (const src of clipboard) {
    const o = structuredClone(src);
    if (slide().objects.some(x => x.id === o.id)) {
      o.id = nextId(idPrefix(o.id));
      o.x += 20; o.y += 20;
    }
    slide().objects.push(o);
    pasted.push(o.id);
  }
  sel = new Set(pasted);
  changed();
}
function moveZ(dir) {
  if (!sel.size) return;
  const picked = slide().objects.filter(o => sel.has(o.id));
  const rest = slide().objects.filter(o => !sel.has(o.id));
  slide().objects = dir > 0 ? [...rest, ...picked] : [...picked, ...rest];
  changed({ keepProps: true });
}
function nudge(dx, dy) {
  for (const o of selObjs()) { o.x += dx; o.y += dy; }
  changed({ keepProps: true });
}
// Stagger: each selected object starts a little after the one to its left
// (or above it, for a column).
function stagger() {
  const objs = selObjs();
  if (objs.length < 2) { setStatus("Select two or more objects to stagger"); return; }
  const b = bounds(objs);
  const across = b.maxX - b.minX >= b.maxY - b.minY;
  objs.sort((a, c) => (across ? a.x - c.x : a.y - c.y));
  const gap = Math.min(0.15, 0.6 / (objs.length - 1));
  objs.forEach((o, i) => { o.delay = Math.round(i * gap * 100) / 100; });
  setStatus(`Staggered ${objs.length} objects`);
  changed({ keepProps: true });
}

const typing = e => e.target.closest?.("input, textarea, select, .cm-editor, [contenteditable]");
window.addEventListener("keydown", e => {
  if (e.key === "F5") { e.preventDefault(); present(); return; }
  if (playing) { if (e.key === "Escape" || e.key === " ") { e.preventDefault(); playing.stop(); } return; }
  if (typing(e)) return;
  const mod = e.ctrlKey || e.metaKey, k = e.key.toLowerCase();
  if (mod && k === "d") { e.preventDefault(); e.shiftKey ? duplicateSlide() : duplicateObjects(); return; }
  if (mod && k === "c") { copySelected(); return; }
  if (mod && k === "v") { e.preventDefault(); paste(); return; }
  if (mod && k === "a") { e.preventDefault(); setSel(slide().objects.map(o => o.id)); return; }
  if (mod) return;
  if (k === "escape") return setSel([]);
  if ((k === "delete" || k === "backspace") && sel.size) { e.preventDefault(); return deleteSelected(); }
  if (k === " ") { e.preventDefault(); return preview(); }
  if (k === "pagedown" && cur < scene.slides.length - 1) { e.preventDefault(); goSlide(cur + 1); return; }
  if (k === "pageup" && cur > 0) { e.preventDefault(); goSlide(cur - 1); return; }
  const step = e.shiftKey ? 10 : 1;
  const arrows = { arrowleft: [-step, 0], arrowright: [step, 0], arrowup: [0, -step], arrowdown: [0, step] };
  if (arrows[k] && sel.size) { e.preventDefault(); nudge(...arrows[k]); }
});

// ---------- the properties panel ----------

const props = $("dk-props");
let textEditor = null;      // the Write editor mounted for a text box
let textEditorFor = null;   // the object it edits

const NAMES = { box: "Shape", text: "Text", textbox: "Text", pie: "Pie chart", bar: "Bar chart", line: "Arrow", image: "Picture", figure: "Figure from a flow", cite: "Citation", refs: "References" };
const COMMON = [["x", "number"], ["y", "number"], ["w", "number"], ["h", "number"], ["rot", "number"], ["opacity", "number", 0.05]];
const ANCHORS = [["ax", "number", 0.05], ["ay", "number", 0.05]];
const FIELDS = {
  box: [["fill", "color"], ["round", "number", 0.05], ...COMMON, ...ANCHORS],
  text: [["text", "text"], ["fill", "color"], ["size", "number"], ["x", "number"], ["y", "number"], ["rot", "number"], ["opacity", "number", 0.05], ...ANCHORS],
  textbox: [["fill", "color"], ["size", "number"], ["font", "select", ["sans", "serif"]], ["align", "select", ["left", "center", "right"]], ["x", "number"], ["y", "number"], ["w", "number"], ["rot", "number"], ["opacity", "number", 0.05], ...ANCHORS],
  pie: [["values", "list"], ["colors", "colors"], ["sweep", "number", 0.05], ["inner", "number", 0.05], ...COMMON, ...ANCHORS],
  bar: [["values", "list"], ["colors", "colors"], ["sweep", "number", 0.05], ...COMMON, ...ANCHORS],
  line: [["fill", "color"], ["width", "number"], ["arrow", "select", ["end", "start", "both", "none"]], ["bend", "number", 0.05], ["sweep", "number", 0.05], ...COMMON, ...ANCHORS],
  image: [["src", "text"], ...COMMON, ...ANCHORS],
  figure: [["src", "text"], ...COMMON, ...ANCHORS],
  cite: [["keys", "keys"], ["fill", "color"], ["size", "number"], ["x", "number"], ["y", "number"], ["rot", "number"], ["opacity", "number", 0.05]],
  refs: [["scope", "select", ["slide", "deck"]], ["fill", "color"], ["size", "number"], ["from", "number"], ...COMMON],
};
const ANIM = [["step", "number", 1], ["exit", "number", 1], ["enter", "select", ENTERS], ["ease", "select", Object.keys(EASES)], ["delay", "number", 0.05]];
const HINTS = {
  id: "Same id on the next slide = morph.",
  y: "Up from the bottom of the slide, to the object's centre.",
  round: "0 = square corners, 1 = circle or pill.",
  values: "Numbers separated by commas. Change them on the next slide and the chart morphs.",
  colors: "Hex colours separated by commas, one per value (blank = the theme's palette).",
  sweep: "How much is drawn: 0 → 1 between slides is a draw-in.",
  inner: "Donut hole: 0 = pie, 0.6 = donut.",
  ay: "Rotation anchor, as a fraction of w and h (0 = centre, ±0.5 = edge). Drag the orange marker (Alt-drag while it is at the centre).",
  bend: "0 = straight; positive or negative curves the arrow either way.",
  keys: "Citekeys separated by commas or semicolons.",
  scope: "slide: papers cited on this slide (a footer). deck: every paper cited in the deck.",
  from: "Skip this many entries: for a list continued from the previous slide.",
  step: "Build step it appears on: 0 = with the slide, 1 = first click, and so on.",
  exit: "Build step it leaves on (0 = stays).",
  enter: "How it comes in or goes out when it has no partner with the same id: fade, draw (arrows, charts), grow, rise, count (chart values).",
  delay: "Start later in the transition (0–0.9): staggers objects.",
  src: "/images/… for a picture, /fig/flow[@version]/node.png for a flow figure.",
};

function shared(objs, key) {
  const key2 = v => (Array.isArray(v) ? JSON.stringify(v) : v);
  const v = objs[0][key];
  return objs.every(o => key2(o[key]) === key2(v)) ? v : null;
}

function el(tag, attrs = {}, ...kids) {
  const e = Object.assign(document.createElement(tag), attrs);
  e.append(...kids.filter(k => k != null));
  return e;
}

function field(key, type, opt, section) {
  const wrap = el("label", { className: "pf" }, el("span", { textContent: key }));
  let input;
  if (type === "select") {
    input = el("select");
    for (const v of opt) input.append(el("option", { value: v, textContent: v }));
  } else {
    input = el("input", { type: type === "list" || type === "colors" || type === "keys" ? "text" : type, autocomplete: "off", spellcheck: false });
    if (opt) input.step = opt;
    if (type === "keys") input.setAttribute("list", "dk-citekeys");
  }
  input.dataset.kind = type;
  input.dataset.key = key;
  wrap.append(input);
  section.append(wrap);
  if (HINTS[key]) section.append(el("small", { className: "pf-hint", textContent: HINTS[key] }));
  input.addEventListener(type === "select" ? "change" : "input", () => setProp(key, input));
  return input;
}

function renderProps() {
  const objs = selObjs();
  unmountText();
  props.replaceChildren();
  if (!objs.length) { renderSlideProps(); return; }
  const many = objs.length > 1;
  const type = objs[0].type;
  const sameType = objs.every(o => o.type === type);
  props.append(el("h4", { textContent: many ? `${objs.length} objects` : NAMES[type] || type }));

  if (!many) {
    const s = el("div", { className: "pf-sec" });
    field("id", "text", null, s);
    props.append(s);
  }
  if (!many && type === "textbox") mountText(objs[0]);
  if (!many && type === "figure") props.append(figureControls(objs[0]));
  if (!many && type === "image") props.append(el("p", {}, el("button", { type: "button", className: "secondary small", textContent: "Replace picture", onclick: () => pickImage(objs[0]) })));

  const look = el("div", { className: "pf-sec" });
  const fields = (sameType ? FIELDS[type] : COMMON).filter(([key]) => objs.every(o => (FIELDS[o.type] || COMMON).some(f => f[0] === key)));
  for (const [key, t, opt] of fields) field(key, t, opt, look);
  props.append(look);

  const anim = el("details", { className: "pf-sec", open: objs.some(o => o.step || o.exit || o.delay || o.enter || o.ease) });
  anim.append(el("summary", { textContent: "Animation" }));
  for (const [key, t, opt] of ANIM) field(key, t, opt, anim);
  anim.append(el("div", { className: "pf-row" }, el("button", {
    type: "button", className: "secondary small", textContent: "Zoom camera here",
    title: "When presenting, this slide's view zooms in on the selection; coming from an unzoomed slide, the view flies in",
    onclick: zoomToSelection,
  })));
  props.append(anim);
  syncProps(true);
}

function syncProps(force = false) {
  const objs = selObjs();
  if (!objs.length) { syncSlideProps(); return; }
  props.querySelectorAll("input, select").forEach(i => {
    const key = i.dataset.key;
    if (!key || (!force && document.activeElement === i)) return;
    let v = shared(objs, key);
    if (v === undefined) {
      v = { step: 0, exit: 0, delay: 0, enter: "fade", ease: "inOut", from: 0, scope: "slide", font: "sans", align: "left", arrow: "end" }[key];
      if (i.dataset.kind === "colors" || i.dataset.kind === "keys") v = [];
    }
    if (key === "y" && typeof v === "number") v = flipY(v);
    if (Array.isArray(v)) v = v.join(i.dataset.kind === "keys" ? "; " : ", ");
    if (i.type === "color") i.value = v ?? objs[0][key] ?? "#000000";
    else if (i.type === "number" && typeof v === "number") i.value = Math.round(v * 100) / 100;
    else { i.value = v ?? ""; if (i.tagName === "INPUT") i.placeholder = v === null ? "mixed" : ""; }
  });
}

function setProp(key, input) {
  const objs = selObjs();
  const kind = input.dataset.kind;
  if (key === "id") {
    const o = objs[0], v = input.value.trim();
    const clash = slide().objects.some(x => x !== o && x.id === v);
    input.classList.toggle("bad", !v || clash);
    if (!v || clash) return;
    o.id = v;
    sel = new Set([v]);
  } else if (kind === "list") {
    const v = input.value.split(/[\s,]+/).filter(Boolean).map(Number);
    const bad = !v.length || v.some(n => Number.isNaN(n) || n < 0);
    input.classList.toggle("bad", bad);
    if (bad) return;
    objs.forEach(o => (o[key] = v));
  } else if (kind === "colors") {
    const v = input.value.split(/[\s,]+/).filter(Boolean);
    const bad = v.some(c => !/^#[0-9a-f]{6}$/i.test(c));
    input.classList.toggle("bad", bad);
    if (bad) return;
    objs.forEach(o => (v.length ? (o[key] = v) : delete o[key]));
  } else if (kind === "keys") {
    const v = input.value.split(/[\s,;]+/).map(s => s.replace(/^@/, "")).filter(Boolean);
    objs.forEach(o => (o[key] = v));
    scheduleCites();
  } else if (input.type === "number") {
    const v = parseFloat(input.value);
    if (Number.isNaN(v)) return;
    const val = key === "step" || key === "exit" || key === "from" ? Math.max(0, Math.round(v)) : key === "delay" ? Math.max(0, Math.min(0.9, v)) : key === "y" ? flipY(v) : v;
    objs.forEach(o => { if ((key === "step" || key === "exit" || key === "delay" || key === "from") && !val) delete o[key]; else o[key] = val; });
  } else if (key === "src") {
    objs.forEach(o => { renderer.forget(o.src); o.src = input.value.trim(); if (o.type !== "line") o.h = 0; });
  } else {
    const v = input.value;
    objs.forEach(o => { if ((key === "enter" && v === "fade") || (key === "ease" && v === "inOut")) delete o[key]; else o[key] = v; });
  }
  changed({ keepProps: true });
}

// When nothing is selected the panel shows the slide's own settings.
function renderSlideProps() {
  const s = slide();
  props.append(el("h4", { textContent: `Slide ${cur + 1}` }));
  const k = stepsOf(s);
  props.append(el("p", { className: "muted small", textContent: k ? `${k + 1} build steps: objects with a step number appear one click at a time.` : "No build steps. Give objects a step number (Animation) to reveal them one click at a time." }));
  const cam = el("div", { className: "pf-sec" });
  cam.append(el("span", { className: "pf-title", textContent: "Camera" }),
    el("small", { className: "pf-hint", textContent: s.camera ? `Zoomed ×${s.camera.zoom} when presenting.` : "Shows the whole slide. To zoom in on part of it, select objects and press Zoom camera here (under Animation)." }),
    s.camera ? el("div", { className: "pf-row" },
      el("button", { type: "button", className: "secondary small", textContent: "Show the whole slide", onclick: () => { delete slide().camera; changed(); } })) : null);
  props.append(cam);
  props.append(el("p", { className: "muted small", innerHTML: "Select an object to edit it. <kbd>Shift</kbd>-click or drag a box to select several." }));
  const findings = slideFindings();
  if (findings) props.append(findings);
}
function syncSlideProps() {}

// The slide's camera, set to frame the selection.
function zoomToSelection() {
  const objs = selObjs();
  if (!objs.length) return;
  const b = bounds(objs);
  const pad = 40;
  const zoom = Math.max(1, Math.min(6, Math.min(W / (b.maxX - b.minX + pad * 2), H / (b.maxY - b.minY + pad * 2))));
  slide().camera = { x: Math.round(b.cx), y: Math.round(b.cy), zoom: Math.round(zoom * 100) / 100 };
  setStatus(`Camera zooms ×${slide().camera.zoom} when presenting`);
  changed({ keepProps: true });
}

// Problems on this slide that the author should hear about before a talk.
function slideFindings() {
  const out = [];
  const missing = new Set();
  for (const o of slide().objects) for (const g of groupsIn(o)) for (const k of keysIn(g)) if (renderer.cites.missing.has(k)) missing.add(k);
  if (missing.size) out.push(`Not in the library: ${[...missing].join(", ")}`);
  for (const o of slide().objects) {
    if (o.type === "refs" && o._lay?.overflow > 0) out.push(`${o._lay.overflow} references do not fit in “${o.id}”: use Continue on next slide.`);
  }
  if (!out.length) return null;
  const box = el("div", { className: "pf-warn" });
  for (const t of out) box.append(el("p", { textContent: t }));
  const ov = slide().objects.find(o => o.type === "refs" && o._lay?.overflow > 0);
  if (ov) box.append(el("button", { type: "button", className: "secondary small", textContent: "Continue on next slide", onclick: () => continueRefs(ov) }));
  return box;
}

// A reference list that overflows: copy the slide and start the copy's
// list where this one stops.
function continueRefs(o) {
  const copy = structuredClone(slide());
  copy.id = slideId();
  copy.objects = copy.objects.filter(x => x.type === "refs" || /^title/.test(x.id));
  const r = copy.objects.find(x => x.id === o.id);
  r.from = (o.from || 0) + o._lay.shown;
  scene.slides.splice(cur + 1, 0, copy);
  cur++;
  sel = new Set();
  changed();
}

// ---------- text boxes: the Write editor ----------

const papers = new Map();
async function loadPapers() {
  try {
    const list = await (await fetch("/api/papers")).json();
    papers.clear();
    for (const p of list) papers.set(p.key, p);
    const dl = $("dk-citekeys") || document.body.appendChild(el("datalist", { id: "dk-citekeys" }));
    dl.replaceChildren(...list.map(p => el("option", { value: p.key, textContent: `${(p.authors || "").split(/;| and /)[0]} ${p.year} · ${p.title || ""}`.slice(0, 120) })));
    textEditor?.refresh();
  } catch { /* offline: keep what we have */ }
}

let findings = null;
function mountText(o) {
  const box = el("div", { className: "pf-text" });
  box.append(el("span", { className: "pf-title", textContent: "Text" }));
  const host = el("div", { className: "pf-editor" });
  box.append(host);
  box.append(el("small", { className: "pf-hint", innerHTML: "<code># </code> heading line · <code>- </code> bullet · <code>**bold**</code> · <code>*italic*</code> · cite with <code>[@</code>" }));
  findings = el("button", { type: "button", className: "tb-btn findings small", hidden: true, title: "Argument checks on this text: click for the next one" });
  box.append(findings);
  props.append(box);
  const K = window.KenreiEditor;
  if (!K) {   // the editor bundle failed to load: a plain text area still works
    const ta = el("textarea", { rows: 5, value: o.text || "" });
    ta.addEventListener("input", () => { o.text = ta.value; textChanged(); });
    host.append(ta);
    return;
  }
  textEditorFor = o;
  textEditor = K.mount(host, {
    doc: o.text || "",
    papers,
    placeholder: "Type here. [@ cites a paper.",
    onChange: text => { if (textEditorFor) { textEditorFor.text = text; textChanged(); } },
    onSentence: suggest,
    check,
    onFindings: n => {
      const parts = [];
      if (n.error) parts.push(`${n.error} error${n.error > 1 ? "s" : ""}`);
      if (n.warning) parts.push(`${n.warning} warning${n.warning > 1 ? "s" : ""}`);
      if (n.info) parts.push(`${n.info} note${n.info > 1 ? "s" : ""}`);
      findings.hidden = !parts.length;
      findings.textContent = parts.join(" · ");
      findings.dataset.level = n.error ? "error" : n.warning ? "warning" : "info";
    },
    onCiteClick: key => { const p = papers.get(key); if (p) window.open("/papers/" + p.id, "_blank", "noopener"); },
  });
  findings.addEventListener("click", () => textEditor?.nextFinding());
}
function unmountText() {
  if (textEditor) textEditor.view.destroy();
  textEditor = null;
  textEditorFor = null;
}
let textTimer = null;
function textChanged() {
  // Redraw now; citations and the slide list follow when typing pauses.
  render();
  scheduleSave();
  clearTimeout(textTimer);
  textTimer = setTimeout(() => { scheduleCites(); renderSlides(); }, 500);
}

// Suggestions from the claim library for the sentence being typed.
// Searching while the deck is being written finds the library locked, so the
// deck is saved first and htmx loads the suggestions after that.
const sugEl = $("dk-suggest"), sugForm = $("dk-suggest-form");
let sugWanted = false; // suggestions are waiting for a save to finish
function suggest(sentence) {
  sugForm.elements.q.value = sentence;
  sugWanted = true;
  if (saving) return; // save() loads them when it is done
  if (!dirty) { loadSuggestions(); return; }
  clearTimeout(saveTimer);
  save();
}
function loadSuggestions() {
  if (!sugWanted) return;
  sugWanted = false;
  htmx.trigger(sugForm, "suggest");
}
sugEl.addEventListener("htmx:afterSwap", () => { sugEl.hidden = false; });
sugEl.addEventListener("click", e => {
  if (e.target.closest("[data-close]")) { sugEl.hidden = true; return; }
  const b = e.target.closest("[data-cite]");
  if (!b || !textEditor) return;
  textEditor.insertCite(b.dataset.cite);
  b.classList.add("cited");
});
async function check(sentences) {
  try {
    const res = await fetch("/write/check", { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ sentences }) });
    return res.ok ? (await res.json()).results : null;
  } catch { return null; }
}

// ---------- citations ----------

let citeSig = "", citeTimer = null, citeSeq = 0;
function scheduleCites(force = false) {
  clearTimeout(citeTimer);
  citeTimer = setTimeout(() => updateCites(force), 250);
}
async function updateCites(force = false) {
  const groups = citationGroups(scene);
  const sig = style + "\u0000" + groups.join("\u0001");
  if (!force && sig === citeSig) return;
  const seq = ++citeSeq;
  const rendered = await fetchCites(style, groups);
  if (seq !== citeSeq) return;
  if (!rendered) { setStatus("Citations could not be formatted"); return; }
  citeSig = sig;
  renderer.setCites(groups, rendered);
  measureAll();
  render();
  renderSlides();
  if (!sel.size) renderProps();
}

// ---------- pictures and figures ----------

const imageFile = $("dk-image-file");
let imageTarget = null;
function pickImage(target = null) {
  imageTarget = target;
  imageFile.value = "";
  imageFile.click();
}
imageFile.addEventListener("change", async () => {
  const f = imageFile.files[0];
  if (f) await placeImage(f, imageTarget);
});
async function uploadImage(file) {
  const fd = new FormData();
  fd.set("image", file, file.name || "image.png");
  const res = await fetch("/images", { method: "POST", body: fd });
  if (!res.ok) throw new Error((await res.text()).trim() || res.status);
  return res.json();
}
async function placeImage(file, target, at) {
  setStatus("Adding the picture…", true);
  try {
    const img = await uploadImage(file);
    if (target) { renderer.forget(target.src); target.src = img.url; target.h = 0; changed({ keepProps: true }); }
    else addObject("image", { src: img.url, ...(at || {}) });
    setStatus("Picture added");
  } catch (err) {
    setStatus("Could not add the picture: " + err.message);
  }
}
// Pictures dropped or pasted onto the stage.
const stageWrap = $("dk-stage-wrap");
stageWrap.addEventListener("dragover", e => { e.preventDefault(); });
stageWrap.addEventListener("drop", async e => {
  e.preventDefault();
  const at = toScene(e);
  const draft = e.dataTransfer.getData("application/x-kenrei-draft");
  if (draft) { placeDraft(JSON.parse(draft), { x: Math.round(at.x), y: Math.round(at.y) }); return; }
  const f = [...e.dataTransfer.files].find(f => f.type.startsWith("image/"));
  if (f) placeImage(f, null, { x: Math.round(at.x), y: Math.round(at.y) });
});
window.addEventListener("paste", e => {
  if (typing(e)) return;
  const f = [...(e.clipboardData?.files || [])].find(f => f.type.startsWith("image/"));
  if (f) { e.preventDefault(); placeImage(f, null); }
});

const FIG = /^\/fig\/(\d+)(?:@(\d+))?\/(\w+)\.png$/;
// The flow figure picker: a flow, then the node that draws the figure.
async function pickFigure(target = null) {
  const dlg = $("dk-figure-dialog"), body = $("dk-figure-body");
  body.replaceChildren(el("p", { className: "muted", textContent: "Loading flows…" }));
  dlg.showModal();
  let flows;
  try { flows = await (await fetch("/api/flows")).json(); } catch { flows = null; }
  if (!flows) { body.replaceChildren(el("p", { textContent: "Could not list the flows." })); return; }
  if (!flows.length) {
    body.replaceChildren(el("p", { innerHTML: 'No flows yet. <a href="/flows" target="_blank">Start one under Flows</a>, then come back.' }));
    return;
  }
  const list = el("ul", { className: "dk-pick" });
  for (const f of flows) {
    const li = el("li", {}, el("button", { type: "button", className: "text-btn", textContent: f.name || "Flow " + f.id }));
    li.firstChild.onclick = async () => {
      let nodes = [];
      try { nodes = await (await fetch(`/api/flows/${f.id}/nodes`)).json(); } catch {}
      const sub = el("ul", { className: "dk-pick" });
      for (const n of nodes) {
        const b = el("button", { type: "button", className: "text-btn", textContent: n.title || n.id, title: n.type });
        b.onclick = () => {
          const src = `/fig/${f.id}/${n.id}.png`;
          dlg.close();
          if (target) { renderer.forget(target.src); target.src = src; target.h = 0; changed(); }
          else addObject("figure", { src });
        };
        sub.append(el("li", {}, b));
      }
      if (!nodes.length) sub.append(el("li", { className: "muted", textContent: "This flow has no nodes yet." }));
      body.replaceChildren(el("p", {}, el("strong", { textContent: f.name || "Flow " + f.id }), " · pick the node that draws the figure"), sub);
    };
    list.append(li);
  }
  body.replaceChildren(el("p", { className: "muted", textContent: "Pick a flow:" }), list);
}

// Follow or pin a flow figure, as on the Write page.
function figureControls(o) {
  const box = el("div", { className: "pf-sec" });
  const m = FIG.exec(o.src || "");
  if (!m) {
    box.append(el("button", { type: "button", className: "secondary small", textContent: "Pick a figure", onclick: () => pickFigure(o) }));
    return box;
  }
  const [, flow, version, node] = m;
  const state = el("p", { className: "small", textContent: version ? `Pinned to version ${version}.` : "Follows the flow: redrawn when it changes." });
  box.append(state);
  const row = el("div", { className: "pf-row" });
  row.append(el("a", { className: "secondary small", href: `/flows/${flow}`, target: "_blank", textContent: "Open flow" }));
  if (version) {
    row.append(el("button", { type: "button", className: "secondary small", textContent: "Follow the flow", onclick: () => relink(o, `/fig/${flow}/${node}.png`) }));
  } else {
    row.append(el("button", {
      type: "button", className: "secondary small", textContent: "Pin", title: "Freeze the flow as it is: the figure stays however the flow changes",
      onclick: async () => {
        try {
          const r = await (await fetch(`/flows/${flow}/freeze`, { method: "POST", body: new URLSearchParams({ node }) })).json();
          relink(o, `/fig/${flow}@${r.version}/${node}.png`);
        } catch { setStatus("Could not pin the figure"); }
      },
    }));
  }
  row.append(el("button", { type: "button", className: "secondary small", textContent: "Another figure", onclick: () => pickFigure(o) }));
  box.append(row);
  fetch(o.src.replace(/\.png$/, ".json"), { cache: "no-store" }).then(r => r.ok ? r.json() : null).then(st => {
    if (!st) return;
    const warn = st.missing === "flow" ? "This flow was deleted." : st.missing === "node" ? "The node is not in the flow." :
      st.missing === "version" ? "This version no longer exists." : st.changed ? "The flow has changed since this version." :
      st.error && (st.stale || !st.drawn) ? "Redrawing failed: " + st.error : "";
    if (warn) box.append(el("p", { className: "pf-warn small", textContent: warn }));
  }).catch(() => {});
  return box;
}
function relink(o, src) {
  renderer.forget(o.src);
  o.src = src;
  changed();
}

// ---------- the draft panel ----------

const draftEl = $("dk-draft");
let draft = null;
async function loadDraft() {
  if (!boot.documentId) return;
  try { draft = await (await fetch(`/decks/${deckId}/draft`)).json(); } catch { draft = null; }
  renderDraft();
}
function usedSentences() {
  const all = scene.slides.flatMap(s => s.objects.map(o => o.text || "")).join("\n");
  return t => all.includes(t);
}
function renderDraft() {
  if (!draft || draftEl.hidden) return;
  const used = usedSentences();
  draftEl.replaceChildren(el("div", { className: "ds-head" },
    el("span", {}, "Draft: ", el("a", { href: `/write/${draft.id}`, target: "_blank", textContent: draft.title || "Untitled" })),
    el("button", { type: "button", className: "text-btn", textContent: "Hide", onclick: () => { draftEl.hidden = true; } })));
  draftEl.append(el("p", { className: "muted small", textContent: "Drag a sentence or figure onto the slide, or click Add. Citations come with it." }));
  for (const s of draft.sections) {
    if (s.heading) draftEl.append(el("h5", { textContent: s.heading }));
    for (const it of s.items) {
      const li = el("div", { className: "dk-draft-item" + (it.kind === "sentence" && used(it.text) ? " used" : ""), draggable: true, title: it.kind === "figure" ? it.src : it.text });
      li.append(el("span", { textContent: it.kind === "figure" ? "Figure: " + (it.text || it.src) : it.text }));
      li.append(el("button", { type: "button", className: "text-btn", textContent: "Add", onclick: () => placeDraft(it) }));
      li.addEventListener("dragstart", e => e.dataTransfer.setData("application/x-kenrei-draft", JSON.stringify(it)));
      draftEl.append(li);
    }
    if (!s.items.length && s.heading) draftEl.append(el("p", { className: "muted small", textContent: "No cited sentences or figures here." }));
  }
}
function placeDraft(it, at = {}) {
  if (it.kind === "figure") {
    addObject(FIG.test(it.src) ? "figure" : "image", { src: it.src, ...at });
  } else {
    addObject("textbox", { text: "- " + it.text, ...at });
    scheduleCites();
  }
  renderDraft();
}
$("dk-draft-toggle")?.addEventListener("click", () => {
  draftEl.hidden = !draftEl.hidden;
  if (!draftEl.hidden) { if (draft) renderDraft(); else loadDraft(); }
});

// ---------- the slide list ----------

const slideList = $("dk-slide-list");
let dragSlide = null;
function renderSlides() {
  slideList.replaceChildren();
  scene.slides.forEach((s, i) => {
    const li = el("li", { className: "thumb" + (i === cur ? " active" : ""), draggable: true, tabIndex: 0 });
    const c = el("canvas", { width: 320, height: 180 });
    renderer.measureSlide(s);
    renderer.drawFrame(c.getContext("2d"), renderer.finalFrame(s), { scale: 0.25, camera: null });
    const k = stepsOf(s);
    const meta = (s.advance === "auto" ? `${s.hold}s` : "click") + (i < scene.slides.length - 1 ? ` → ${s.transition}s` : "") + (k ? ` · ${k + 1} steps` : "");
    li.append(el("span", { className: "n", textContent: i + 1 }), c, el("em", { textContent: meta, title: "How it moves on, then the morph into the next slide" }));
    li.onclick = () => goSlide(i);
    li.onkeydown = e => { if (e.key === "Enter") goSlide(i); };
    li.addEventListener("dragstart", () => { dragSlide = i; });
    li.addEventListener("dragover", e => { e.preventDefault(); li.classList.add("drop"); });
    li.addEventListener("dragleave", () => li.classList.remove("drop"));
    li.addEventListener("drop", e => {
      e.preventDefault();
      li.classList.remove("drop");
      if (dragSlide === null || dragSlide === i) return;
      const [moved] = scene.slides.splice(dragSlide, 1);
      scene.slides.splice(i, 0, moved);
      cur = i;
      dragSlide = null;
      sel = new Set();
      changed();
      scheduleCites(true);
    });
    slideList.append(li);
  });
}
function goSlide(i) {
  cur = Math.max(0, Math.min(scene.slides.length - 1, i));
  sel = new Set();
  changed({ save: false });
  slideList.children[cur]?.scrollIntoView({ block: "nearest" });
}
function duplicateSlide() {
  const copy = structuredClone(slide());
  copy.id = slideId();
  delete copy.camera;
  scene.slides.splice(cur + 1, 0, copy);
  cur++;
  changed();
}
$("dk-dup-slide").onclick = duplicateSlide;
$("dk-new-slide").onclick = () => {
  const s = slide();
  scene.slides.splice(cur + 1, 0, { id: slideId(), hold: s.hold, transition: s.transition, stepTime: s.stepTime, advance: s.advance, notes: "", objects: [] });
  cur++; sel = new Set();
  changed();
};
$("dk-del-slide").onclick = () => {
  if (scene.slides.length === 1) { setStatus("A deck keeps at least one slide"); return; }
  if (slide().objects.length && !confirm(`Delete slide ${cur + 1}?`)) return;
  scene.slides.splice(cur, 1);
  cur = Math.max(0, cur - 1); sel = new Set();
  changed();
  scheduleCites(true);
};

// ---------- toolbar ----------

document.querySelectorAll("[data-add]").forEach(b => (b.onclick = () => {
  const kind = b.dataset.add;
  if (kind === "image") return pickImage();
  if (kind === "figure") return pickFigure();
  const o = addObject(kind);
  if (kind === "textbox") textEditor?.view.focus();
  if (kind === "cite") props.querySelector("[data-key=keys]")?.focus();
  if (kind === "refs") scheduleCites(true);
  return o;
}));
$("dk-del").onclick = () => sel.size && deleteSelected();
$("dk-front").onclick = () => moveZ(+1);
$("dk-back").onclick = () => moveZ(-1);
$("dk-stagger").onclick = stagger;
$("dk-play").onclick = () => preview();

const advance = $("dk-advance"), hold = $("dk-hold"), trans = $("dk-trans"), stepTime = $("dk-steptime"), themeSel = $("dk-theme");
advance.onchange = () => { slide().advance = advance.value; changed({ keepProps: true }); };
hold.oninput = () => { const v = parseFloat(hold.value); if (v >= 0) { slide().hold = v; changed({ keepProps: true }); } };
trans.oninput = () => { const v = parseFloat(trans.value); if (v > 0) { slide().transition = v; changed({ keepProps: true }); } };
stepTime.oninput = () => { const v = parseFloat(stepTime.value); if (v > 0) { slide().stepTime = v; changed({ keepProps: true }); } };
themeSel.onchange = () => {
  const from = THEMES[scene.theme], to = THEMES[themeSel.value];
  // Colours that were the old theme's ink or muted follow the new theme.
  for (const s of scene.slides) for (const o of s.objects) {
    if (o.fill === from.ink) o.fill = to.ink;
    else if (o.fill === from.muted) o.fill = to.muted;
  }
  scene.theme = themeSel.value;
  delete scene.background;
  measureAll();
  changed({ keepProps: true });
};
function syncTiming() {
  const s = slide(), last = cur === scene.slides.length - 1;
  advance.value = s.advance;
  if (document.activeElement !== hold) hold.value = s.hold;
  if (document.activeElement !== trans) trans.value = s.transition;
  if (document.activeElement !== stepTime) stepTime.value = s.stepTime;
  trans.disabled = last;
  stepTime.disabled = !stepsOf(s);
  themeSel.value = scene.theme;
}

const notes = $("dk-notes");
notes.addEventListener("input", () => { slide().notes = notes.value; scheduleSave(); });

// Title and reference style are the deck's own, saved apart from the scene.
const titleInput = $("deck-title");
let titleTimer = null;
titleInput.addEventListener("input", () => {
  clearTimeout(titleTimer);
  titleTimer = setTimeout(async () => {
    const t = titleInput.value.trim() || "Untitled deck";
    try {
      await fetch(`/decks/${deckId}/rename`, { method: "POST", body: new URLSearchParams({ title: t }) });
      document.querySelector("[data-crumb-title]")?.replaceChildren(t);
      document.title = t + " · kenrei";
    } catch { setStatus("Could not rename"); }
  }, 500);
});
$("deck-style").addEventListener("change", async e => {
  style = e.target.value;
  try { await fetch(`/decks/${deckId}/style`, { method: "POST", body: new URLSearchParams({ style }) }); } catch {}
  updateCites(true);
  scheduleFrames();
});

// ---------- saving ----------

let saveTimer = null, saving = false, dirty = false;
function changed({ save = true, keepProps = false } = {}) {
  render();
  renderSlides();
  syncTiming();
  if (document.activeElement !== notes) notes.value = slide().notes || "";
  if (keepProps) syncProps(); else renderProps();
  if (save) { scheduleSave(); scheduleCites(); }
}
function scheduleSave() {
  dirty = true;
  setStatus("Unsaved", true);
  clearTimeout(saveTimer);
  saveTimer = setTimeout(save, 600);
}
async function save() {
  if (saving) { scheduleSave(); return; }
  saving = true;
  dirty = false;
  try {
    const r = await fetch(`/decks/${deckId}/scene`, { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify(cleanScene(scene)) });
    if (!r.ok) throw new Error((await r.text()).trim());
    setStatus(dirty ? "Unsaved" : "Saved", dirty);
    scheduleFrames();
    loadSuggestions();
  } catch (err) {
    dirty = true;
    setStatus("Not saved: " + (err.message || "kenrei is not running"), true);
  } finally {
    saving = false;
  }
}
window.addEventListener("beforeunload", e => {
  if (!dirty) return;
  navigator.sendBeacon?.(`/decks/${deckId}/scene`, new Blob([JSON.stringify(cleanScene(scene))], { type: "application/json" }));
});

// ---------- slide pictures (thumbnails, PDF, slides in drafts) ----------

// Each slide's final look is drawn and sent when it changes. The hash covers
// what the slide shows, including how its citations read in the deck's style.
let frameTimer = null, serverHashes = null;
function scheduleFrames() {
  clearTimeout(frameTimer);
  frameTimer = setTimeout(sendFrames, 1500);
}
function frameHash(s) {
  const f = renderer.finalFrame(s);
  const cites = f.objects.flatMap(o => groupsIn(o).map(g => renderer.citeText(g)));
  const refs = f.objects.some(o => o.type === "refs") ? JSON.stringify(renderer.cites.refs) + renderer.cites.order.join() : "";
  return hash(JSON.stringify(cleanScene({ o: f.objects, c: s.camera })) + scene.theme + (scene.background || "") + cites.join("|") + refs);
}
async function sendFrames() {
  if (playing) { scheduleFrames(); return; }
  try {
    if (!serverHashes) serverHashes = await (await fetch(`/decks/${deckId}/frames`)).json() || {};
    await renderer.ready();
    const off = el("canvas", { width: W, height: H });
    const octx = off.getContext("2d");
    const frames = [];
    for (const s of scene.slides) {
      const h = frameHash(s);
      if (serverHashes[s.id] === h) continue;
      renderer.measureSlide(s);
      const editing = renderer.host.editing;
      renderer.host.editing = false;
      renderer.drawFrame(octx, renderer.finalFrame(s));
      renderer.host.editing = editing;
      frames.push({ slide: s.id, hash: h, png: off.toDataURL("image/png") });
    }
    const slides = scene.slides.map(s => s.id);
    if (!frames.length && Object.keys(serverHashes).every(id => slides.includes(id))) return;
    const r = await fetch(`/decks/${deckId}/frames`, { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ slides, frames }) });
    if (r.ok) {
      const next = {};
      for (const s of scene.slides) next[s.id] = serverHashes[s.id];
      for (const f of frames) next[f.slide] = f.hash;
      serverHashes = next;
    }
  } catch { /* try again on the next change */ }
}

// ---------- preview and exports ----------

// Preview plays the deck from the current slide in the editor, on a timer.
function preview({ record = null, from = cur } = {}) {
  if (playing) { playing.stop(); return; }
  measureAll();
  const all = keyframes(scene);
  const kfs = all.filter(kf => kf.si >= from);
  if (!kfs.length) return;
  const total = timeline(kfs), pal = theme().palette;
  let recorder = null, chunks = [], raf = 0, done = false;
  const finish = () => {
    if (done) return;
    done = true;
    cancelAnimationFrame(raf);
    playing = null;
    $("dk-play").textContent = "Preview";
    if (recorder && recorder.state !== "inactive") recorder.stop();
    render();
  };
  playing = { stop: finish };
  $("dk-play").textContent = "Stop";
  if (record) {
    recorder = new MediaRecorder(canvas.captureStream(60), { mimeType: record.type, videoBitsPerSecond: 8e6 });
    recorder.ondataavailable = e => e.data.size && chunks.push(e.data);
    recorder.onstop = () => { download(new Blob(chunks, { type: record.type.split(";")[0] }), record.ext); setStatus("Exported"); };
    recorder.start();
    setStatus("Recording… the video takes as long as the deck", true);
  }
  const start = performance.now();
  const tick = now => {
    if (done) return;
    const t = (now - start) / 1000;
    renderer.drawFrame(ctx, frameAt(kfs, Math.min(t, total), pal), { scale });
    if (t < total) raf = requestAnimationFrame(tick);
    else setTimeout(finish, record ? 300 : 600);
  };
  raf = requestAnimationFrame(tick);
}

const VIDEO = {
  webm: ["video/webm;codecs=vp9", "video/webm"],
  mp4: ["video/mp4;codecs=avc1.640028", "video/mp4;codecs=avc1", "video/mp4"],
};
const fileName = () => (titleInput.value.trim() || "deck").replace(/[^\p{L}\p{N} ._-]+/gu, "").trim() || "deck";
function download(blob, ext) {
  const a = el("a", { href: URL.createObjectURL(blob), download: `${fileName()}.${ext}` });
  document.body.append(a);
  a.click();
  a.remove();
  setTimeout(() => URL.revokeObjectURL(a.href), 10000);
}

const GIF_W = 640, GIF_H = 360, GIF_FPS = 20;
async function exportGif() {
  if (playing) return;
  playing = { stop() {} };
  try {
    await renderer.ready();
    measureAll();
    const kfs = keyframes(scene), pal = theme().palette;
    const off = el("canvas", { width: GIF_W, height: GIF_H });
    const octx = off.getContext("2d", { willReadFrequently: true });
    const gif = new GifWriter(GIF_W, GIF_H);
    const editing = renderer.host.editing;
    renderer.host.editing = false;
    const total = timeline(kfs), n = Math.max(1, Math.round(total * GIF_FPS));
    let pending = null, last = null;
    for (let i = 0; i <= n; i++) {
      const f = frameAt(kfs, Math.min(i / GIF_FPS, total), pal);
      if (f.still && f.still === last && pending) { pending.delay += 100 / GIF_FPS; continue; }   // same keyframe holding
      if (pending) gif.frame(pending.pixels, Math.round(pending.delay));
      renderer.drawFrame(octx, f, { scale: GIF_W / W });
      pending = { pixels: octx.getImageData(0, 0, GIF_W, GIF_H).data, delay: 100 / GIF_FPS };
      last = f.still || null;
      if (i % 5 === 0) { setStatus(`GIF ${Math.round((i / n) * 100)}%`, true); await new Promise(r => setTimeout(r)); }
    }
    renderer.host.editing = editing;
    gif.frame(pending.pixels, Math.round(pending.delay));
    download(new Blob([gif.finish()], { type: "image/gif" }), "gif");
    setStatus("Exported");
  } finally {
    playing = null;
    render();
  }
}

async function exportHTML() {
  setStatus("Packing the presentation…", true);
  try {
    await updateCites(true);
    const groups = citationGroups(scene);
    const html = await buildHTML({
      title: titleInput.value.trim() || "Deck",
      scene: cleanScene(scene),
      groups,
      rendered: await fetchCites(style, groups),
    });
    download(new Blob([html], { type: "text/html" }), "html");
    setStatus("Exported: the file presents offline in any browser");
  } catch (err) {
    setStatus("Export failed: " + err.message, true);
  }
}

// One PowerPoint slide with the whole deck on it, animated natively.
async function exportPPTX() {
  if (playing) return;
  setStatus("Building the slide…", true);
  const editing = renderer.host.editing;
  try {
    await updateCites(true);
    await renderer.ready();
    renderer.host.editing = false;
    const file = await buildPPTX({ title: titleInput.value.trim() || "Deck", scene, renderer });
    download(new Blob([file], { type: "application/vnd.openxmlformats-officedocument.presentationml.presentation" }), "pptx");
    setStatus("Exported: one slide, click to play each step");
  } catch (err) {
    console.error(err);
    setStatus("Export failed: " + err.message, true);
  } finally {
    renderer.host.editing = editing;
    measureAll();
    render();
  }
}

document.querySelectorAll("[data-export]").forEach(b => b.addEventListener("click", async e => {
  const fmt = b.dataset.export;
  b.closest("details")?.removeAttribute("open");
  if (fmt === "pdf") {     // the server needs every slide's picture first
    e.preventDefault();
    clearTimeout(frameTimer);
    setStatus("Preparing the PDF…", true);
    await save();
    await sendFrames();
    location.href = b.href;
    setStatus("");
    return;
  }
  if (fmt === "html") return exportHTML();
  if (fmt === "pptx") return exportPPTX();
  if (fmt === "gif") return exportGif();
  if (fmt === "json") return download(new Blob([JSON.stringify(cleanScene(scene), null, 2)], { type: "application/json" }), "json");
  const type = VIDEO[fmt].find(t => MediaRecorder.isTypeSupported(t));
  if (!type) { setStatus(`${fmt.toUpperCase()} is not supported in this browser`); return; }
  goSlide(0);
  preview({ record: { type, ext: fmt }, from: 0 });
}));

function present() {
  if (dirty) save();
  window.open(`/decks/${deckId}/present?slide=${cur + 1}`, "_blank");
}
$("deck-present").addEventListener("click", e => { e.preventDefault(); present(); });

// ---------- the console ----------

// Code typed here draws ordinary objects and is never saved (console.js).
mountConsole($("dk-console"), {
  scene,
  cur: () => cur,
  busy: () => !!playing,
  textWidth: o => Math.max(0, ...renderer.layoutText({ ...o, w: 1200 }).lines.map(l => l.width + l.indent)),
  done: (at, moved, edited) => {
    cur = at;
    if (moved) sel = new Set();
    else sel = new Set(selObjs().map(o => o.id));
    changed({ save: edited });
    if (edited) scheduleCites(true);
    if (moved) slideList.children[cur]?.scrollIntoView({ block: "nearest" });
  },
});

// ---------- start ----------

window.addEventListener("resize", sizeCanvas);
window.addEventListener("focus", () => { loadPapers(); updateCites(true); });
sizeCanvas();
changed({ save: false });
loadPapers();
updateCites(true).then(() => scheduleFrames());
renderer.ready().then(() => { measureAll(); render(); renderSlides(); });
if (!boot.scene) save();     // a brand-new deck: keep its first slide
