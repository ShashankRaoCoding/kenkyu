// buildPPTX turns a deck into a PowerPoint file with ONE slide that plays the
// whole deck with PowerPoint's own animations: every object is a real shape,
// and every morph, entrance and exit is an effect in the Animation Pane.
//
// A click in the deck is a click in PowerPoint. How things translate:
//
//   move                 motion path          (curved when it swings about its anchor)
//   resize, camera zoom  Grow/Shrink          (exact sizes if resized again)
//   rotate               Spin
//   recolour             Fill Color
//   enter / leave        Fade, Wipe, Wheel, Stretch, Zoom or Ascend
//
// PowerPoint cannot change a shape's outline or text while it plays. Where a
// morph needs that (new wording, a rectangle becoming a circle, a pie with
// new values) the old shape fades into a new one while both travel the same
// path. So one object may become several shapes, called actors here.
//
// Positions are the deck's 1280 × 720 units; PowerPoint wants EMU.

import { W, H, keyframes, lerpObj, lerpCamera, toWorld, colorAt, bgOf, groupsIn } from "./engine.js";

const EMU = 9525;                                   // one slide unit: 1280 → 13.333 inches
const emu = v => Math.round(v * EMU);
const ms = s => Math.max(1, Math.round(s * 1000));
const esc = s => String(s).replace(/[^\t\n\r\u0020-\ud7ff\ue000-\ufffd\u{10000}-\u{10ffff}]/gu, "")
  .replace(/[&<>"]/g, c => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;" }[c]));
const near = (a, b, tol) => Math.abs(a - b) <= tol;
const num = v => (Math.abs(v) < 1e-6 ? "0" : String(+v.toFixed(5)));
const FONTS = { serif: "Georgia", sans: "Segoe UI" };

// renderer: an engine Renderer with its citations set and pictures loaded.
export async function buildPPTX({ title, scene, renderer }) {
  const media = await readPictures(scene);
  const frames = keyframes(scene).map(kf => ({ ...kf, parts: partsOf(kf, renderer) }));
  const { actors, steps } = choreograph(frames);
  const pics = [...media.values()];
  const shapes = actors.map(a => a.part.xml(a, media)).join("");
  return writePackage({ title, bg: hex(bgOf(scene), renderer), shapes, timing: timingXML(actors, steps), pics });
}

// ---------- pictures ----------

// PowerPoint reads PNG, JPEG and GIF everywhere; anything else becomes PNG.
async function readPictures(scene) {
  const out = new Map();
  const srcs = new Set(scene.slides.flatMap(s => s.objects.map(o => o.src).filter(Boolean)));
  for (const src of srcs) {
    const res = await fetch(src);
    if (!res.ok) throw new Error(`could not read the picture ${src}`);
    let blob = await res.blob();
    let ext = { "image/png": "png", "image/jpeg": "jpeg", "image/gif": "gif" }[blob.type.split(";")[0]];
    if (!ext) { blob = await toPNG(blob); ext = "png"; }
    const n = out.size + 1;
    out.set(src, { name: `image${n}.${ext}`, rel: `rId${n + 1}`, data: new Uint8Array(await blob.arrayBuffer()) });
  }
  return out;
}
async function toPNG(blob) {
  const img = new Image(), url = URL.createObjectURL(blob);
  try {
    img.src = url;
    await img.decode();
    const c = document.createElement("canvas");
    c.width = img.naturalWidth || W; c.height = img.naturalHeight || H;
    c.getContext("2d").drawImage(img, 0, 0, c.width, c.height);
    return await new Promise(r => c.toBlob(r, "image/png"));
  } finally {
    URL.revokeObjectURL(url);
  }
}

// ---------- objects → parts ----------

// A part is something PowerPoint can animate as one shape. Most objects are
// one part; a bar chart is one part per bar, so bars can grow on their own.
//   key    same key in the next keyframe = the same thing
//   look   what a morph cannot change; when it differs, parts crossfade
//   off    the part's centre inside its object
//   pose   where it is on screen, camera included: {x, y, w, h, rot}
//   xml    (actor, media) → its shape
function partsOf(kf, r) {
  const out = new Map();
  r.measureSlide(kf.slide);
  for (const o of kf.objects) {
    if ((o.opacity ?? 1) <= 0.001) continue;
    for (const p of explode(o, r)) {
      p.o = { ...o };
      p.alpha = Math.min(1, o.opacity ?? 1);
      p.pose = poseAt(p, p.o, p.off, kf.camera);
      if (p.w > 0.05 && p.h > 0.05) out.set(p.key, p);
    }
  }
  return out;
}

function poseAt(p, o, off, camera, w = p.w, h = p.h) {
  const c = toWorld(o, off[0], off[1]), cam = camera || { x: W / 2, y: H / 2, zoom: 1 };
  return { x: (c.x - cam.x) * cam.zoom + W / 2, y: (c.y - cam.y) * cam.zoom + H / 2, w: w * cam.zoom, h: h * cam.zoom, rot: o.rot || 0, zoom: cam.zoom };
}

function explode(o, r) {
  const th = r.theme, id = String(o.id), fill = hex(o.fill || th.ink, r);
  const part = (kind, look, w, h, xml, more) => ({ key: id, kind, look: kind + JSON.stringify(look), w: Math.abs(w), h: Math.abs(h), off: [0, 0], xml, ...more });
  switch (o.type) {
    case "box": {
      const round = Math.max(0, Math.min(1, o.round || 0));
      return [part("box", round.toFixed(3), o.w, o.h, a => shape(a, geometry(round), solid(a.part.fill, a.part.alpha)), { fill, stretch: round === 0 })];
    }
    case "bar": return bars(o, r, id);
    case "pie": {
      const slices = pieSlices(o, r);
      return slices.length ? [part("pie", [slices, o.inner || 0], o.w, o.h, a => pieXML(a, slices, o.inner || 0))] : [];
    }
    case "line": return lineParts(o, fill, part);
    case "image": case "figure": {
      const e = r.picture(o.src);
      if (!e?.ok) return [];
      const iw = e.img.naturalWidth || e.img.width, ih = e.img.naturalHeight || e.img.height;
      const k = Math.min(Math.abs(o.w) / iw, (Math.abs(o.h) || Math.abs(o.w) * 0.6) / ih);     // fit, as the engine draws it
      return [part("picture", o.src, iw * k, ih * k, (a, media) => picture(a, media.get(o.src).rel))];
    }
    case "text": case "textbox": case "cite": case "refs": {
      const t = textOf(o, r, fill);
      if (!t.paragraphs.some(p => p.lines.some(l => l.length))) return [];
      // The shape hugs the text, not its box, so text that only changes size
      // or box width still morphs.
      const x = { left: t.width - o.w, right: o.w - t.width }[t.align] || 0;
      return [part("text", t.look, t.width, t.height, a => textXML(a, t), { off: [x / 2, (t.height - (o.h || t.height)) / 2] })];
    }
  }
  return [];
}

function bars(o, r, id) {
  const vals = o.values || [], max = Math.max(...vals.map(Math.abs), 1e-9);
  const slot = o.w / vals.length, bw = slot * 0.7, grow = Math.max(0, Math.min(1, o.sweep ?? 1));
  return vals.map((v, i) => {
    const h = (Math.max(0, v) / max) * o.h * grow;
    return {
      key: `${id} bar ${i + 1}`, kind: "bar", look: "bar", w: bw, h, stretch: true, fill: hex(colorAt(o, i, r.theme.palette), r),
      off: [-o.w / 2 + i * slot + slot / 2, o.h / 2 - h / 2],
      xml: a => shape(a, geometry(0), solid(a.part.fill, a.part.alpha)),
    };
  });
}

function pieSlices(o, r) {
  const vals = (o.values || []).map(v => Math.max(0, v)), total = vals.reduce((a, b) => a + b, 0);
  const end = Math.max(0, Math.min(1, o.sweep ?? 1)), out = [];
  if (!total) return out;
  let at = 0;
  vals.forEach((v, i) => {
    const to = Math.min(at + v / total, end);
    if (to - at > 1e-5) out.push([+at.toFixed(5), +to.toFixed(5), hex(colorAt(o, i, r.theme.palette), r)]);
    at += v / total;
  });
  return out;
}

// Lines: the engine's quadratic curve, cut at sweep, in a box that just fits.
function lineParts(o, fill, part) {
  const s = Math.max(0, Math.min(1, o.sweep ?? 1));
  if (s <= 0.001) return [];
  const P = o.points.map(([x, y]) => [x * o.w, y * o.h]), a = P[0], b = P[P.length - 1];
  const len = Math.hypot(b[0] - a[0], b[1] - a[1]) || 1, k = (o.bend || 0) * 0.5;
  const mid = (p, q, t) => [p[0] + (q[0] - p[0]) * t, p[1] + (q[1] - p[1]) * t];
  const full = [(a[0] + b[0]) / 2 - (b[1] - a[1]) * k, (a[1] + b[1]) / 2 + (b[0] - a[0]) * k];
  const c = mid(a, full, s), end = mid(c, mid(full, b, s), s);
  const xs = [], ys = [];
  for (let i = 0; i <= 24; i++) { const p = mid(mid(a, c, i / 24), mid(c, end, i / 24), i / 24); xs.push(p[0]); ys.push(p[1]); }
  const x0 = Math.min(...xs), y0 = Math.min(...ys), w = Math.max(1, Math.max(...xs) - x0), h = Math.max(1, Math.max(...ys) - y0);
  const pts = [a, c, end].map(p => [p[0] - x0, p[1] - y0]), width = o.width || 6;
  return [part("line", [pts.map(p => [(p[0] / len).toFixed(3), (p[1] / len).toFixed(3)]), (width / len).toFixed(4), o.arrow, fill], w, h,
    act => lineXML(act, pts, width, o.arrow, fill), { off: [x0 + w / 2, y0 + h / 2], heading: [end[0] - a[0], end[1] - a[1]] })];
}

// ---------- text ----------

// textOf reads the engine's own layout, so lines break where they do on the
// deck's canvas even though PowerPoint's fonts measure a little differently.
function textOf(o, r, fill) {
  const run = (t, size, more = {}) => ({ t, size, font: "sans", ...more });
  let paragraphs = [], align = o.align || "left", width = o.w, height = o.h, color = fill;
  if (o.type === "text") {
    align = "center";
    paragraphs = [{ gap: 0, lh: o.size * 1.2, indent: 0, lines: [[run(o.text || "", o.size, { bold: true })]] }];
  } else if (o.type === "cite") {
    const g = groupsIn(o)[0], size = o.size || 20;
    align = "left";
    paragraphs = [{ gap: 0, lh: size * 1.3, indent: 0, lines: [g ? [run(r.citeText(g), size)] : []] }];
  } else if (o.type === "refs") {
    const lay = o._lay, size = lay.size;
    align = "left"; height = lay.height;
    width = Math.max(1, ...lay.lines.map(l => l.indent + l.width));
    color = o.fill ? fill : hex(r.theme.muted, r);
    for (const line of lay.lines) {
      if (!line.indent) paragraphs.push({ gap: size * 0.35, lh: size * 1.3, indent: size * 1.2, hang: true, lines: [] });
      paragraphs[paragraphs.length - 1].lines.push(line.runs.map(x => run(x.text, size, { italic: x.italic })));
    }
  } else {
    const lay = o._lay || r.layoutText(o);
    height = lay.height;
    width = Math.max(1, ...lay.lines.map(l => l.indent + l.width));
    for (const raw of String(o.text ?? "").split("\n")) {
      const { lines } = r.layoutText({ ...o, text: raw }), first = lines[0], heading = /^#\s+/.test(raw);
      paragraphs.push({
        gap: heading ? first.size * 0.15 : 0, lh: first.size * 1.3, size: first.size, indent: first.indent, bullet: first.bullet ? hex(r.theme.accent, r) : "",
        lines: lines.map(l => l.runs.map(x => run(x.text, l.size, { font: o.font === "serif" || x.heading ? "serif" : "sans", bold: x.bold || x.heading, italic: x.italic }))),
      });
    }
  }
  const words = paragraphs.map(p => [p.bullet, p.lines.map(l => l.map(x => [x.t, x.font, !!x.bold, !!x.italic]))]);
  return { paragraphs, align, width, height, color, look: [words, align, color] };
}

function textXML(a, t) {
  const { zoom } = a.part.pose, pts = v => Math.max(100, Math.min(400000, Math.round(v * zoom * 75)));     // 1 unit = 0.75 pt
  const ink = solid(t.color, a.part.alpha);
  const rPr = (tag, x) => `<a:${tag} lang="en-GB" sz="${pts(x.size)}"${x.bold ? ' b="1"' : ""}${x.italic ? ' i="1"' : ""} dirty="0">${ink}<a:latin typeface="${FONTS[x.font]}"/><a:cs typeface="${FONTS[x.font]}"/></a:${tag}>`;
  const paras = t.paragraphs.map(p => {
    const indent = emu(p.indent * zoom), size = p.size || p.lh / 1.3;
    const pPr = `<a:pPr marL="${indent}" indent="${p.bullet || p.hang ? -indent : 0}" algn="${{ left: "l", center: "ctr", right: "r" }[t.align] || "l"}">`
      + `<a:lnSpc><a:spcPts val="${pts(p.lh)}"/></a:lnSpc><a:spcBef><a:spcPts val="0"/></a:spcBef><a:spcAft><a:spcPts val="${Math.round(p.gap * zoom * 75)}"/></a:spcAft>`
      + (p.bullet ? `<a:buClr><a:srgbClr val="${p.bullet}"/></a:buClr><a:buFont typeface="Arial"/><a:buChar char="•"/>` : "<a:buNone/>") + "</a:pPr>";
    const lines = p.lines.map(l => l.map(x => `<a:r>${rPr("rPr", x)}<a:t>${esc(x.t)}</a:t></a:r>`).join(""));
    const br = `<a:br>${rPr("rPr", { size, font: "sans" })}</a:br>`;
    return `<a:p>${pPr}${lines.join(br)}${rPr("endParaRPr", { size, font: "sans" })}</a:p>`;
  }).join("");
  const body = `<p:txBody><a:bodyPr wrap="none" lIns="0" tIns="0" rIns="0" bIns="0" rtlCol="0" anchor="t"><a:noAutofit/></a:bodyPr><a:lstStyle/>${paras}</p:txBody>`;
  return shape(a, geometry(0), "<a:noFill/>", body);
}

// ---------- shapes ----------

function hex(color, r) {
  const c = r.mctx;
  c.fillStyle = "#000000";
  c.fillStyle = color || "#000000";                 // the canvas understands every CSS colour
  return /^#[0-9a-f]{6}$/i.test(c.fillStyle) ? c.fillStyle.slice(1).toUpperCase() : "000000";
}
const solid = (rgb, alpha = 1) => `<a:solidFill><a:srgbClr val="${rgb}">${alpha < 0.999 ? `<a:alpha val="${Math.round(alpha * 100000)}"/>` : ""}</a:srgbClr></a:solidFill>`;
const preset = (name, adj = {}) => `<a:prstGeom prst="${name}"><a:avLst>${Object.entries(adj).map(([k, v]) => `<a:gd name="${k}" fmla="val ${Math.round(v)}"/>`).join("")}</a:avLst></a:prstGeom>`;
const geometry = round => (round ? preset("roundRect", { adj: round * 50000 }) : preset("rect"));
const turn = deg => Math.round((((deg % 360) + 360) % 360) * 60000) % 21600000;

function frame({ x, y, w, h, rot }, tag = "a:xfrm", child = "") {
  return `<${tag}${turn(rot) ? ` rot="${turn(rot)}"` : ""}><a:off x="${emu(x - w / 2)}" y="${emu(y - h / 2)}"/><a:ext cx="${emu(w)}" cy="${emu(h)}"/>${child}</${tag}>`;
}
const nv = a => `<p:cNvPr id="${a.id}" name="${esc(a.name)}"/>`;
function shape(a, geom, fill, body = "", line = "<a:ln><a:noFill/></a:ln>") {
  return `<p:sp><p:nvSpPr>${nv(a)}<p:cNvSpPr/><p:nvPr/></p:nvSpPr><p:spPr>${frame(a.part.pose)}${geom}${fill}${line}</p:spPr>${body}</p:sp>`;
}
function picture(a, rel) {
  const alpha = a.part.alpha < 0.999 ? `<a:alphaModFix amt="${Math.round(a.part.alpha * 100000)}"/>` : "";
  return `<p:pic><p:nvPicPr>${nv(a)}<p:cNvPicPr><a:picLocks noChangeAspect="1"/></p:cNvPicPr><p:nvPr/></p:nvPicPr><p:blipFill><a:blip r:embed="${rel}">${alpha}</a:blip><a:stretch><a:fillRect/></a:stretch></p:blipFill><p:spPr>${frame(a.part.pose)}${preset("rect")}</p:spPr></p:pic>`;
}
function lineXML(a, pts, width, arrow, rgb) {
  const { w, h, zoom } = a.part.pose, pt = ([x, y]) => `<a:pt x="${emu(x * zoom)}" y="${emu(y * zoom)}"/>`;
  const geom = `<a:custGeom><a:avLst/><a:gdLst/><a:ahLst/><a:cxnLst/><a:rect l="0" t="0" r="r" b="b"/><a:pathLst><a:path w="${emu(w)}" h="${emu(h)}" fill="none"><a:moveTo>${pt(pts[0])}</a:moveTo><a:quadBezTo>${pt(pts[1])}${pt(pts[2])}</a:quadBezTo></a:path></a:pathLst></a:custGeom>`;
  const head = (tag, on) => (on ? `<a:${tag} type="triangle"/>` : "");
  return shape(a, geom, "<a:noFill/>", "", `<a:ln w="${emu(width * zoom)}" cap="rnd">${solid(rgb, a.part.alpha)}<a:round/>${head("headEnd", arrow === "start" || arrow === "both")}${head("tailEnd", arrow === "end" || arrow === "both")}</a:ln>`);
}
// A pie is a group of slices, so it animates as one thing.
function pieXML(a, slices, inner) {
  const p = a.part.pose, flat = { ...p, rot: 0 }, angle = f => turn(f * 360 - 90), ring = Math.max(0, Math.min(0.95, inner));
  const thick = (1 - ring) * 50000;
  const each = slices.map(([from, to, rgb], i) => {
    const whole = to - from > 0.9999;
    const geom = ring ? (whole ? preset("donut", { adj: thick }) : preset("blockArc", { adj1: angle(from), adj2: angle(to), adj3: thick }))
      : (whole ? preset("ellipse") : preset("pie", { adj1: angle(from), adj2: angle(to) }));
    return shape({ id: a.id + 1 + i, name: `${a.name} slice ${i + 1}`, part: { pose: flat } }, geom, solid(rgb, a.part.alpha));
  }).join("");
  const child = `<a:chOff x="${emu(p.x - p.w / 2)}" y="${emu(p.y - p.h / 2)}"/><a:chExt cx="${emu(p.w)}" cy="${emu(p.h)}"/>`;
  return `<p:grpSp><p:nvGrpSpPr>${nv(a)}<p:cNvGrpSpPr/><p:nvPr/></p:nvGrpSpPr><p:grpSpPr>${frame(p, "a:xfrm", child)}</p:grpSpPr>${each}</p:grpSp>`;
}

// ---------- choreography: keyframes → actors and their effects ----------

// Easing as PowerPoint has it: the share of the time spent speeding up and
// slowing down. It has no overshoot, so spring only settles.
const EASE = { inOut: ' accel="50000" decel="50000"', out: ' decel="100000"', spring: ' decel="100000"', linear: "" };

// canMorph: can PowerPoint turn a into b by moving, scaling, turning and
// recolouring one shape? Only plain rectangles survive uneven scaling.
function canMorph(a, b) {
  if (a.look !== b.look || !near(a.alpha, b.alpha, 0.005)) return false;
  return (a.stretch && b.stretch) || near((b.w / b.h) / (a.w / a.h), 1, 0.02);
}

function choreograph(frames) {
  const actors = [];                                // in stacking order
  const names = new Map();
  let live = new Map(), nextId = 2;
  const cast = (part, after) => {
    const n = (names.get(part.key) || 0) + 1;
    names.set(part.key, n);
    const a = { id: nextId, name: n > 1 ? `${part.key} (${n})` : part.key, part, now: part, effects: 0 };
    nextId += part.kind === "pie" ? 1 + (part.o.values || []).length : 1;       // slices need ids too
    actors.splice(after + 1, 0, a);
    return a;
  };
  let top = -1;
  for (const p of frames[0].parts.values()) live.set(p.key, cast(p, top++));

  const steps = [];
  for (let i = 0; i + 1 < frames.length; i++) {
    const A = frames[i], B = frames[i + 1], dur = Math.max(0.01, A.next), next = new Map(), effects = [];
    const timing = (o) => {                         // delay is a share of the transition
      const d = Math.max(0, Math.min(0.95, o.delay || 0));
      return { delay: dur * d, dur: dur * (1 - d), ease: EASE[o.ease] ?? EASE.inOut };
    };
    let at = -1;                                    // stacking position reached on B
    const parts = [...B.parts.values()];
    const stays = b => { const a = live.get(b.key); return a && canMorph(a.now, b) && actors.indexOf(a) > at ? a : null; };
    // A new actor goes above everything that is leaving: as high as it can
    // without covering what stays in front of it.
    const slot = n => {
      const front = parts.slice(n + 1).map(stays).find(Boolean);
      return (front ? actors.indexOf(front) : actors.length) - 1;
    };
    for (const [n, b] of parts.entries()) {
      const old = live.get(b.key), t = timing(b.o);
      if (stays(b)) {
        effects.push(...morph(old, old.now, b, A.camera, B.camera, t));
        old.now = b;
        next.set(b.key, old);
        at = actors.indexOf(old);
        continue;
      }
      const a = cast(b, slot(n));
      next.set(b.key, a);
      at = actors.indexOf(a);
      if (old) {                                    // crossfade along the same path
        const solidShapes = b.kind !== "text" && old.now.kind !== "text";
        effects.push(...morph(old, old.now, b, A.camera, B.camera, t, { recolour: false }));
        effects.push(leave(old, "fade", solidShapes ? { ...t, delay: t.delay + t.dur * 0.4, dur: t.dur * 0.6 } : t));
        effects.push(enter(a, "fade", t, old.now.pose, solidShapes ? 0.6 : 1));
      } else {
        const before = A.objects.find(o => o.id === b.o.id);          // there, but not drawn yet (sweep 0)
        effects.push(enter(a, before ? "draw" : b.o.enter, t, poseAt(b, b.o, b.off, A.camera)));
      }
    }
    for (const [key, a] of live) {
      if (B.parts.has(key)) continue;
      const p = a.now, still = B.objects.find(o => o.id === p.o.id), t = timing(p.o);
      const gone = { ...p, pose: poseAt(p, p.o, p.off, B.camera) };
      effects.push(...morph(a, p, gone, A.camera, B.camera, t));       // the camera still carries it along
      effects.push(leave(a, still ? "draw" : p.o.enter, t));
    }
    live = next;
    steps.push({ auto: A.advance === "auto", hold: Math.max(0, A.hold), dur, effects });
  }
  return { actors, steps };
}

// ---------- effects ----------

// An effect is {actor, preset, delay, ease, body(ids) → XML of behaviours}.
// preset [id, class, subtype] is what the Animation Pane shows it as.

const target = a => `<p:tgtEl><p:spTgt spid="${a.id}"/></p:tgtEl>`;
const attrs = (...names) => `<p:attrNameLst>${names.map(n => `<p:attrName>${n}</p:attrName>`).join("")}</p:attrNameLst>`;
const cond = delay => `<p:stCondLst><p:cond delay="${delay}"/></p:stCondLst>`;

// animate one property through [value at 0%, value at 100%]; #ppt_x and
// friends are the shape's own place on the slide.
function anim(a, id, seconds, attr, from, to) {
  const val = v => (typeof v === "number" ? `<p:fltVal val="${num(v)}"/>` : `<p:strVal val="${v}"/>`);
  return `<p:anim calcmode="lin" valueType="num"><p:cBhvr><p:cTn id="${id()}" dur="${ms(seconds)}" fill="hold"/>${target(a)}${attrs(attr)}</p:cBhvr><p:tavLst><p:tav tm="0"><p:val>${val(from)}</p:val></p:tav><p:tav tm="100000"><p:val>${val(to)}</p:val></p:tav></p:tavLst></p:anim>`;
}
const plus = (base, d) => (Math.abs(d) < 1e-5 ? base : `${base}${d < 0 ? "-" : "+"}${num(Math.abs(d))}`);
const visible = (a, id, on, delay) => `<p:set><p:cBhvr><p:cTn id="${id()}" dur="1" fill="hold">${cond(delay)}</p:cTn>${target(a)}${attrs("style.visibility")}</p:cBhvr><p:to><p:strVal val="${on ? "visible" : "hidden"}"/></p:to></p:set>`;
const filter = (a, id, seconds, dir, name) => `<p:animEffect transition="${dir}" filter="${name}"><p:cBhvr><p:cTn id="${id()}" dur="${ms(seconds)}"/>${target(a)}</p:cBhvr></p:animEffect>`;

// morph moves, scales, turns and recolours an actor from part a to part b.
function morph(actor, a, b, camA, camB, t, { recolour = true } = {}) {
  const out = [], effect = (preset, body) => out.push({ actor, preset, delay: t.delay, ease: t.ease, body });
  const home = actor.part.pose, p = a.pose, q = b.pose;
  const path = trail(a, b, camA, camB);
  if (path.length) {
    const pts = path.map(({ x, y }, i) => `${i ? "L" : "M"} ${num((x - home.x) / W)} ${num((y - home.y) / H)}`).join(" ");
    effect([0, "path", 0], id => `<p:animMotion origin="layout" path="${pts}" pathEditMode="relative" ptsTypes="${"A".repeat(path.length)}"><p:cBhvr><p:cTn id="${id()}" dur="${ms(t.dur)}" fill="hold"/>${target(actor)}${attrs("ppt_x", "ppt_y")}</p:cBhvr></p:animMotion>`);
  }
  const sx = q.w / p.w, sy = q.h / p.h;
  if (!near(sx, 1, 0.002) || !near(sy, 1, 0.002)) {
    // Apps disagree on whether a second Grow/Shrink adds to the first or
    // multiplies it, so an actor resized more than once gets exact sizes.
    actor.resizes = (actor.resizes || 0) + 1;
    const size = (id, attr, from, to) => anim(actor, id, t.dur, attr, `#${attr}*${num(from)}`, `#${attr}*${num(to)}`);
    effect([6, "emph", 0], id => (actor.resizes > 1
      ? size(id, "ppt_w", p.w / home.w, q.w / home.w) + size(id, "ppt_h", p.h / home.h, q.h / home.h)
      : `<p:animScale><p:cBhvr><p:cTn id="${id()}" dur="${ms(t.dur)}" fill="hold"/>${target(actor)}</p:cBhvr><p:by x="${Math.round(sx * 100000)}" y="${Math.round(sy * 100000)}"/></p:animScale>`));
  }
  if (!near(p.rot, q.rot, 0.01)) {
    effect([8, "emph", 0], id => `<p:animRot by="${Math.round((q.rot - p.rot) * 60000)}"><p:cBhvr><p:cTn id="${id()}" dur="${ms(t.dur)}" fill="hold"/>${target(actor)}${attrs("r")}</p:cBhvr></p:animRot>`);
  }
  if (recolour && a.fill && b.fill && a.fill !== b.fill) {
    const set = (id, attr, v) => `<p:set><p:cBhvr><p:cTn id="${id()}" dur="${ms(t.dur)}" fill="hold"/>${target(actor)}${attrs(attr)}</p:cBhvr><p:to><p:strVal val="${v}"/></p:to></p:set>`;
    effect([1, "emph", 2], id => `<p:animClr clrSpc="rgb" dir="cw"><p:cBhvr><p:cTn id="${id()}" dur="${ms(t.dur)}" fill="hold"/>${target(actor)}${attrs("fillcolor")}</p:cBhvr><p:to><a:srgbClr val="${b.fill}"/></p:to></p:animClr>${set(id, "fill.type", "solid")}${set(id, "fill.on", "true")}`);
  }
  return out;
}

// The path of a part's centre on screen: nothing, a straight line, or a
// curve when it swings about its anchor or the camera moves too.
function trail(a, b, camA, camB) {
  const n = 16, pts = [];
  for (let i = 0; i <= n; i++) {
    const u = i / n, off = [0, 1].map(k => a.off[k] + (b.off[k] - a.off[k]) * u);
    pts.push(i === 0 ? a.pose : i === n ? b.pose : poseAt(a, lerpObj(a.o, b.o, u), off, lerpCamera(camA, camB, u)));
  }
  const [p, q] = [pts[0], pts[n]], len = Math.hypot(q.x - p.x, q.y - p.y);
  const away = c => (len < 0.1 ? Math.hypot(c.x - p.x, c.y - p.y) : Math.abs((q.x - p.x) * (c.y - p.y) - (q.y - p.y) * (c.x - p.x)) / len);
  if (pts.some(c => away(c) > 1)) return pts;
  return len < 0.1 ? [] : [p, q];
}

// How a part comes in or goes out, from the object's enter effect.
function style(p, name) {
  if (name === "draw" && p.kind === "line") {
    const d = toWorld({ x: 0, y: 0, rot: p.pose.rot }, p.heading[0], p.heading[1]);
    const [side, sub] = Math.abs(d.x) >= Math.abs(d.y) ? (d.x >= 0 ? ["left", 8] : ["right", 2]) : (d.y >= 0 ? ["up", 1] : ["down", 4]);
    return { preset: [22, sub], filter: `wipe(${side})` };
  }
  if (name === "draw" && p.kind === "pie") return { preset: [21, 1], filter: "wheel(1)" };
  if (name === "draw" && p.kind === "bar") return { preset: [17, 4], stretch: true };
  if (name === "grow") return { preset: [23, 16], zoom: true };
  if (name === "rise") return { preset: [42, 0], filter: "fade", rise: (40 * p.pose.zoom) / H };
  return { preset: [10, 0], filter: "fade", quick: name === "count" };
}

// enter brings an actor in; from is the pose it starts at when that is not
// its own place (a crossfade, or a moving camera).
function enter(actor, name, t, from, share = 1) {
  const p = actor.part, q = p.pose, s = style(p, name);
  return {
    actor, preset: [s.preset[0], "entr", s.preset[1]], delay: t.delay, ease: t.ease,
    body: id => {
      const go = (attr, a, b) => anim(actor, id, t.dur, attr, a, b);
      let x = visible(actor, id, true, 0), dx = (from.x - q.x) / W, dy = (from.y - q.y) / H, sx = from.w / q.w, sy = from.h / q.h;
      if (s.filter) x += filter(actor, id, t.dur * (s.quick ? 0.25 : share), "in", s.filter);
      if (s.rise) dy += s.rise;
      if (s.zoom) {                                 // grow out of the anchor
        const anchor = toWorld({ x: 0, y: 0, rot: q.rot }, (p.o.ax || 0) * q.w, (p.o.ay || 0) * q.h);
        dx += anchor.x / W; dy += anchor.y / H; sx = sy = 0;
      }
      if (s.stretch) {                              // grow up from the bar's foot
        const foot = toWorld({ x: 0, y: 0, rot: q.rot }, 0, q.h / 2);
        dx += foot.x / W; dy += foot.y / H; sy = 0;
      }
      if (!near(sx, 1, 0.002) || !near(sy, 1, 0.002)) {
        x += go("ppt_w", sx ? `#ppt_w*${num(sx)}` : 0, "#ppt_w") + go("ppt_h", sy ? `#ppt_h*${num(sy)}` : 0, "#ppt_h");
      }
      if (Math.abs(dx) > 1e-4 || Math.abs(dy) > 1e-4) x += go("ppt_x", plus("#ppt_x", dx), "#ppt_x") + go("ppt_y", plus("#ppt_y", dy), "#ppt_y");
      if (!near(from.rot, q.rot, 0.01)) x += go("style.rotation", from.rot - q.rot, 0);
      return x;
    },
  };
}
function leave(actor, name, t) {
  const p = actor.now, q = p.pose, s = style(p, name);
  return {
    actor, preset: [s.preset[0], "exit", s.preset[1]], delay: t.delay, ease: t.ease,
    body: id => {
      const go = (attr, a, b) => anim(actor, id, t.dur, attr, a, b);
      let x = "";
      if (s.filter) x += filter(actor, id, t.dur, "out", s.filter);
      if (s.rise) x += go("ppt_y", "ppt_y", plus("ppt_y", s.rise));
      if (s.zoom || s.stretch) {
        const f = s.zoom ? [(p.o.ax || 0) * q.w, (p.o.ay || 0) * q.h] : [0, q.h / 2];
        const to = toWorld({ x: 0, y: 0, rot: q.rot }, f[0], f[1]);
        if (s.zoom) x += go("ppt_w", "ppt_w", 0);
        x += go("ppt_h", "ppt_h", 0) + go("ppt_x", "ppt_x", plus("ppt_x", to.x / W)) + go("ppt_y", "ppt_y", plus("ppt_y", to.y / H));
      }
      return x + visible(actor, id, false, Math.max(0, ms(t.dur) - 1));
    },
  };
}

// ---------- the timing tree ----------

// PowerPoint nests a slide's effects as click › moment › effect. A slide that
// advances by itself starts its moment after the one before, within one click.
function timingXML(actors, steps) {
  let n = 2;
  const id = () => ++n;
  const clicks = [];
  let carry = 0;                                    // time from steps where nothing changes
  steps.forEach(s => {
    const wait = s.auto ? carry + s.hold : 0;
    if (!s.effects.length) { carry = s.auto ? wait + s.dur : 0; return; }
    if (!s.auto || !clicks.length) clicks.push({ byItself: s.auto, end: 0, moments: [] });
    const c = clicks[clicks.length - 1];
    c.moments.push({ at: c.end, wait, auto: s.auto, effects: s.effects });
    c.end += wait + s.dur;
    carry = 0;
  });
  if (!clicks.length) return "";

  const builds = [];
  const effect = (e, i, m) => {
    // Text and shapes list each of their effects as a "build" too.
    let grp = "";
    if (e.actor.part.kind !== "picture" && e.actor.part.kind !== "pie") {
      grp = ` grpId="${e.actor.effects}"`;
      builds.push(`<p:bldP spid="${e.actor.id}" grpId="${e.actor.effects++}"${e.actor.part.kind === "text" ? "" : ' animBg="1"'}/>`);
    }
    const node = i ? "withEffect" : m.auto ? "afterEffect" : "clickEffect";
    const [pid, cls, sub] = e.preset, named = !(pid === 6 && e.actor.resizes > 1);      // exact sizes are a custom effect
    return `<p:par><p:cTn id="${id()}"${named ? ` presetID="${pid}" presetClass="${cls}" presetSubtype="${sub}"` : ""}${e.ease} fill="hold"${grp} nodeType="${node}">${cond(Math.round((m.wait + e.delay) * 1000))}<p:childTnLst>${e.body(id)}</p:childTnLst></p:cTn></p:par>`;
  };
  const main = clicks.map(c => {
    const start = c.byItself ? '<p:cond delay="indefinite"/><p:cond evt="onBegin" delay="0"><p:tn val="2"/></p:cond>' : '<p:cond delay="indefinite"/>';
    const own = id();
    return `<p:par><p:cTn id="${own}" fill="hold"><p:stCondLst>${start}</p:stCondLst><p:childTnLst>${c.moments
      .map(m => `<p:par><p:cTn id="${id()}" fill="hold">${cond(Math.round(m.at * 1000))}<p:childTnLst>${m.effects.map((e, i) => effect(e, i, m)).join("")}</p:childTnLst></p:cTn></p:par>`).join("")}</p:childTnLst></p:cTn></p:par>`;
  }).join("");
  const nav = (list, evt) => `<p:${list}><p:cond evt="${evt}" delay="0"><p:tgtEl><p:sldTgt/></p:tgtEl></p:cond></p:${list}>`;
  return `<p:timing><p:tnLst><p:par><p:cTn id="1" dur="indefinite" restart="never" nodeType="tmRoot"><p:childTnLst><p:seq concurrent="1" nextAc="seek"><p:cTn id="2" dur="indefinite" nodeType="mainSeq"><p:childTnLst>${main}</p:childTnLst></p:cTn>${nav("prevCondLst", "onPrev")}${nav("nextCondLst", "onNext")}</p:seq></p:childTnLst></p:cTn></p:par></p:tnLst>${builds.length ? `<p:bldLst>${builds.join("")}</p:bldLst>` : ""}</p:timing>`;
}

// ---------- the file: the parts PowerPoint needs around one slide ----------

const XML = '<?xml version="1.0" encoding="UTF-8" standalone="yes"?>\n';
const NS = 'xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships" xmlns:p="http://schemas.openxmlformats.org/presentationml/2006/main"';
const EMPTY_TREE = '<p:nvGrpSpPr><p:cNvPr id="1" name=""/><p:cNvGrpSpPr/><p:nvPr/></p:nvGrpSpPr><p:grpSpPr/>';

const relsXML = targets => `${XML}<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">${targets
  .map(([type, target], i) => `<Relationship Id="rId${i + 1}" Type="${type.includes(":") ? type : "http://schemas.openxmlformats.org/officeDocument/2006/relationships/" + type}" Target="${target}"/>`).join("")}</Relationships>`;

function writePackage({ title, bg, shapes, timing, pics }) {
  const type = kind => `application/vnd.openxmlformats-officedocument.${kind}+xml`;
  const part = (path, kind) => `<Override PartName="/ppt/${path}" ContentType="${type(kind)}"/>`;
  return writeZip({
    "[Content_Types].xml": `${XML}<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/><Default Extension="xml" ContentType="application/xml"/><Default Extension="png" ContentType="image/png"/><Default Extension="jpeg" ContentType="image/jpeg"/><Default Extension="gif" ContentType="image/gif"/>`
      + part("presentation.xml", "presentationml.presentation.main") + part("slideMasters/slideMaster1.xml", "presentationml.slideMaster")
      + part("slideLayouts/slideLayout1.xml", "presentationml.slideLayout") + part("slides/slide1.xml", "presentationml.slide") + part("theme/theme1.xml", "theme")
      + '<Override PartName="/docProps/core.xml" ContentType="application/vnd.openxmlformats-package.core-properties+xml"/></Types>',
    "_rels/.rels": relsXML([["officeDocument", "ppt/presentation.xml"], ["http://schemas.openxmlformats.org/package/2006/relationships/metadata/core-properties", "docProps/core.xml"]]),
    "docProps/core.xml": `${XML}<cp:coreProperties xmlns:cp="http://schemas.openxmlformats.org/package/2006/metadata/core-properties" xmlns:dc="http://purl.org/dc/elements/1.1/"><dc:title>${esc(title)}</dc:title></cp:coreProperties>`,
    "ppt/presentation.xml": `${XML}<p:presentation ${NS}><p:sldMasterIdLst><p:sldMasterId id="2147483648" r:id="rId1"/></p:sldMasterIdLst><p:sldIdLst><p:sldId id="256" r:id="rId2"/></p:sldIdLst><p:sldSz cx="${emu(W)}" cy="${emu(H)}"/><p:notesSz cx="${emu(H)}" cy="9144000"/></p:presentation>`,
    "ppt/_rels/presentation.xml.rels": relsXML([["slideMaster", "slideMasters/slideMaster1.xml"], ["slide", "slides/slide1.xml"], ["theme", "theme/theme1.xml"]]),
    "ppt/slideMasters/slideMaster1.xml": `${XML}<p:sldMaster ${NS}><p:cSld><p:bg><p:bgRef idx="1001"><a:schemeClr val="bg1"/></p:bgRef></p:bg><p:spTree>${EMPTY_TREE}</p:spTree></p:cSld><p:clrMap bg1="lt1" tx1="dk1" bg2="lt2" tx2="dk2" accent1="accent1" accent2="accent2" accent3="accent3" accent4="accent4" accent5="accent5" accent6="accent6" hlink="hlink" folHlink="folHlink"/><p:sldLayoutIdLst><p:sldLayoutId id="2147483649" r:id="rId1"/></p:sldLayoutIdLst></p:sldMaster>`,
    "ppt/slideMasters/_rels/slideMaster1.xml.rels": relsXML([["slideLayout", "../slideLayouts/slideLayout1.xml"], ["theme", "../theme/theme1.xml"]]),
    "ppt/slideLayouts/slideLayout1.xml": `${XML}<p:sldLayout ${NS} type="blank" preserve="1"><p:cSld name="Blank"><p:spTree>${EMPTY_TREE}</p:spTree></p:cSld><p:clrMapOvr><a:masterClrMapping/></p:clrMapOvr></p:sldLayout>`,
    "ppt/slideLayouts/_rels/slideLayout1.xml.rels": relsXML([["slideMaster", "../slideMasters/slideMaster1.xml"]]),
    "ppt/theme/theme1.xml": themeXML(),
    "ppt/slides/slide1.xml": `${XML}<p:sld ${NS}><p:cSld><p:bg><p:bgPr>${solid(bg)}<a:effectLst/></p:bgPr></p:bg><p:spTree>${EMPTY_TREE}${shapes}</p:spTree></p:cSld><p:clrMapOvr><a:masterClrMapping/></p:clrMapOvr>${timing}</p:sld>`,
    "ppt/slides/_rels/slide1.xml.rels": relsXML([["slideLayout", "../slideLayouts/slideLayout1.xml"], ...pics.map(p => ["image", "../media/" + p.name])]),
    ...Object.fromEntries(pics.map(p => ["ppt/media/" + p.name, p.data])),
  });
}

function themeXML() {
  const colours = { dk1: "000000", lt1: "FFFFFF", dk2: "15171C", lt2: "D8DBE2", accent1: "7AA2FF", accent2: "FF9E64", accent3: "7EE0A0", accent4: "E6B450", accent5: "F7768E", accent6: "BB9AF7", hlink: "2AC3DE", folHlink: "C0CAF5" };
  const font = tag => `<a:${tag}><a:latin typeface="Segoe UI"/><a:ea typeface=""/><a:cs typeface=""/></a:${tag}>`;
  const fill = '<a:solidFill><a:schemeClr val="phClr"/></a:solidFill>';
  return `${XML}<a:theme xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main" name="kenrei"><a:themeElements><a:clrScheme name="kenrei">${Object.entries(colours)
    .map(([k, v]) => `<a:${k}><a:srgbClr val="${v}"/></a:${k}>`).join("")}</a:clrScheme><a:fontScheme name="kenrei">${font("majorFont")}${font("minorFont")}</a:fontScheme><a:fmtScheme name="kenrei"><a:fillStyleLst>${fill.repeat(3)}</a:fillStyleLst><a:lnStyleLst>${[6350, 12700, 19050]
    .map(w => `<a:ln w="${w}">${fill}</a:ln>`).join("")}</a:lnStyleLst><a:effectStyleLst>${"<a:effectStyle><a:effectLst/></a:effectStyle>".repeat(3)}</a:effectStyleLst><a:bgFillStyleLst>${fill.repeat(3)}</a:bgFillStyleLst></a:fmtScheme></a:themeElements></a:theme>`;
}

// ---------- ZIP container (stored, not compressed) ----------

const utf8 = s => new TextEncoder().encode(s);
function joinBytes(parts) {
  const out = new Uint8Array(parts.reduce((n, p) => n + p.length, 0));
  let at = 0;
  for (const p of parts) { out.set(p, at); at += p.length; }
  return out;
}

const CRC_TABLE = Uint32Array.from({ length: 256 }, (_, n) => {
  for (let k = 0; k < 8; k++) n = n & 1 ? 0xedb88320 ^ (n >>> 1) : n >>> 1;
  return n;
});
function crc32(bytes) {
  let c = 0xffffffff;
  for (const b of bytes) c = CRC_TABLE[(c ^ b) & 255] ^ (c >>> 8);
  return (c ^ 0xffffffff) >>> 0;
}

function writeZip(files) {
  const le = (size, ...v) => Uint8Array.from(v.flatMap(x => Array.from({ length: size }, (_, i) => (x >>> (8 * i)) & 255)));
  const local = [], central = [];
  let at = 0;
  for (const [path, content] of Object.entries(files)) {
    const name = utf8(path), data = typeof content === "string" ? utf8(content) : content;
    // version 2.0, no flags, stored, dated 1980-01-01, crc, sizes, name length, no extra field
    const info = joinBytes([le(2, 20, 0, 0, 0, 0x21), le(4, crc32(data), data.length, data.length), le(2, name.length, 0)]);
    local.push(le(4, 0x04034b50), info, name, data);
    central.push(le(4, 0x02014b50), le(2, 20), info, le(2, 0, 0, 0), le(4, 0, at), name);
    at += 30 + name.length + data.length;
  }
  const dir = joinBytes(central), n = Object.keys(files).length;
  return joinBytes([...local, dir, le(4, 0x06054b50), le(2, 0, 0, n, n), le(4, dir.length, at), le(2, 0)]);
}
