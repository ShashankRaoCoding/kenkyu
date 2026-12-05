// kenkyu's Write page editor: Markdown that styles itself as you type
// (headings, bold, italics, quotes, code), with Pandoc-style citations,
// [@Smith2020; @Doe2019], drawn as "(Smith et al., 2020; Doe, 2019)".
// Markup is shown again wherever the cursor touches it, so it stays plain
// text you can edit. Build with `npm run build`; see package.json.

import { EditorState, StateEffect, StateField } from "@codemirror/state";
import {
  EditorView, Decoration, ViewPlugin, WidgetType, keymap, drawSelection,
  highlightActiveLine, placeholder as placeholderExt,
} from "@codemirror/view";
import { defaultKeymap, history, historyKeymap, indentWithTab } from "@codemirror/commands";
import { markdown, markdownLanguage } from "@codemirror/lang-markdown";
import { syntaxTree, syntaxHighlighting, HighlightStyle } from "@codemirror/language";
import { autocompletion, closeBrackets, startCompletion } from "@codemirror/autocomplete";
import { linter, lintKeymap, nextDiagnostic, forEachDiagnostic, setDiagnosticsEffect } from "@codemirror/lint";
import { tags as t } from "@lezer/highlight";

// ---------- citations ----------

// One citation group: [@a] or [@a; @b, p. 4]. Keys are Pandoc-style.
const CITE_GROUP = /\[([ \t]*@[\w:.#$%&\-+?<>~/]+[^\]\n]*)\]/g;
const CITE_KEY = /@([\w:.#$%&\-+?<>~/]*[\w#$%&+?<>~/])/g;

export function keysIn(group) {
  return [...group.matchAll(CITE_KEY)].map((m) => m[1]);
}

// Every cited key in the document, in order of first appearance.
// Citations inside code (fenced blocks or `spans`) do not count.
export function citedKeys(text) {
  const seen = new Set();
  const prose = text.replace(/^(```|~~~)[^\n]*\n[\s\S]*?(^\1[^\n]*$|(?![\s\S]))/gm, "").replace(/(`+)[^`]*?\1/g, "");
  for (const m of prose.matchAll(CITE_GROUP)) for (const k of keysIn(m[1])) seen.add(k);
  return [...seen];
}

// "Smith, J.; Doe, A." -> ["Smith", "Doe"]
function families(authors) {
  return (authors || "").split(";").map((a) => a.split(",")[0].trim()).filter(Boolean);
}

// Author–date label without brackets: "Smith et al., 2020".
export function citeLabel(p) {
  const f = families(p.authors);
  const who = f.length === 0 ? (p.title ? p.title.split(/\s+/).slice(0, 3).join(" ") + "…" : p.key)
    : f.length === 1 ? f[0]
    : f.length === 2 ? `${f[0]} and ${f[1]}`
    : `${f[0]} et al.`;
  return `${who}, ${p.year || "n.d."}`;
}

class CiteWidget extends WidgetType {
  constructor(keys, papers) {
    super();
    this.keys = keys;
    this.labels = keys.map((k) => (papers.has(k) ? citeLabel(papers.get(k)) : null));
  }
  eq(o) {
    return o.keys.join() === this.keys.join() && o.labels.join("|") === this.labels.join("|");
  }
  toDOM() {
    const span = document.createElement("span");
    span.className = "cm-cite";
    span.append("(");
    this.keys.forEach((k, i) => {
      if (i) span.append("; ");
      const s = document.createElement("span");
      s.className = "cm-cite-key" + (this.labels[i] ? "" : " cm-cite-missing");
      s.dataset.key = k;
      s.textContent = this.labels[i] || "@" + k + "?";
      s.title = this.labels[i] ? "Go to the reference" : "Not in the library";
      span.append(s);
    });
    span.append(")");
    return span;
  }
  ignoreEvent() { return false; }
}

// ---------- images ----------

// ![alt](url) or ![alt](url "title"), as the Markdown parser's Image node.
const IMAGE_SRC = /^!\[([^\]]*)\]\(\s*<?([^\s)>]+)>?(?:\s+(?:"[^"]*"|'[^']*'))?\s*\)$/;

class ImageWidget extends WidgetType {
  constructor(url, alt) { super(); this.url = url; this.alt = alt; }
  eq(o) { return o.url === this.url && o.alt === this.alt; }
  toDOM(view) {
    const wrap = document.createElement("span");
    wrap.className = "cm-image";
    const img = document.createElement("img");
    img.src = this.url;
    img.alt = this.alt;
    img.title = this.alt;
    img.draggable = false;
    // Line heights change once the picture arrives.
    img.onload = () => view.requestMeasure();
    img.onerror = () => {
      wrap.classList.add("cm-image-missing");
      wrap.textContent = "Image not found: " + (this.alt || this.url);
      view.requestMeasure();
    };
    wrap.append(img);
    return wrap;
  }
  ignoreEvent() { return false; }
}

// ---------- figures from flows ----------

// A figure drawn from a node of a flow, linked the way a symlink is:
// /fig/3/7.png follows flow 3 as it changes; /fig/3@2/7.png is pinned to
// its frozen version 2.
export const FIG_URL = /^\/fig\/(\d+)(?:@(\d+))?\/(\w+)\.png$/;

export function parseFigure(url) {
  const m = FIG_URL.exec(url || "");
  return m && { url, flow: +m[1], version: m[2] ? +m[2] : 0, node: m[3] };
}

export function figureURL(flow, node, version) {
  return `/fig/${flow}${version ? "@" + version : ""}/${node}.png`;
}

let figRev = 0; // bumped to make figures that follow a flow load again
const figStatus = new Map(); // url -> last status, so redraws don't flicker

function captionText(st, fig) {
  if (!st) return { name: "Flow " + fig.flow, mode: "", warn: "" };
  if (st.missing === "flow") return { name: `Flow ${fig.flow}`, mode: "", warn: "This flow was deleted." };
  const name = st.name + (st.title ? " · " + st.title : "");
  const mode = fig.version ? `pinned to version ${fig.version}` : "follows the flow";
  let warn = "";
  if (st.missing === "version") warn = `Version ${fig.version} no longer exists.`;
  else if (st.missing === "node") warn = `Node ${fig.node} is not in the flow${fig.version ? " at this version" : ""}.`;
  else if (st.changed) warn = `The flow has changed since version ${fig.version}.`;
  else if (st.stale) warn = "Out of date: the flow changed and redrawing failed.";
  else if (st.error && !st.drawn) warn = st.error;
  return { name, mode, warn, error: st.error };
}

class FigureWidget extends WidgetType {
  constructor(fig, alt) { super(); this.fig = fig; this.alt = alt; this.rev = figRev; }
  eq(o) { return o.fig.url === this.fig.url && o.alt === this.alt && o.rev === this.rev; }
  toDOM(view) {
    const { fig } = this;
    const wrap = document.createElement("span");
    wrap.className = "cm-image cm-figure";
    wrap.dataset.figure = fig.url;
    wrap.title = "Click to open the flow";
    const img = document.createElement("img");
    img.alt = this.alt;
    img.draggable = false;
    const cap = document.createElement("span");
    cap.className = "cm-fig-cap";
    const show = (st) => {
      const c = captionText(st, fig);
      cap.replaceChildren();
      const name = document.createElement("span");
      name.className = "cm-fig-name";
      name.textContent = c.name;
      cap.append(name);
      if (c.mode) {
        const mode = document.createElement("span");
        mode.className = "cm-fig-mode" + (fig.version ? " pinned" : "");
        mode.textContent = c.mode;
        cap.append(mode);
      }
      if (c.warn) {
        const warn = document.createElement("span");
        warn.className = "cm-fig-warn";
        warn.textContent = c.warn;
        cap.append(warn);
      }
      wrap.classList.toggle("cm-fig-attention", !!c.warn);
      view.requestMeasure();
    };
    const status = async () => {
      try {
        const res = await fetch(fig.url.replace(/\.png$/, ".json"), { cache: "no-store" });
        const st = await res.json();
        figStatus.set(fig.url, st);
        show(st);
      } catch { /* kenkyu stopped */ }
    };
    show(figStatus.get(fig.url));
    img.onload = () => { wrap.classList.remove("cm-image-missing"); view.requestMeasure(); status(); };
    img.onerror = () => { wrap.classList.add("cm-image-missing"); view.requestMeasure(); status(); };
    // Drawing a figure can take a while the first time (kenryu starts and
    // runs the flow); the caption says so meanwhile.
    if (!figStatus.has(fig.url)) {
      cap.textContent = "Drawing the figure…";
    }
    img.src = fig.url + (fig.version ? "" : "?r=" + this.rev);
    wrap.append(img, cap);
    return wrap;
  }
  ignoreEvent() { return false; }
}

// Markdown for an uploaded image; the file name, less its extension, is the alt text.
export function imageMarkdown(name, url) {
  const alt = (name || "image").replace(/\.[a-z0-9]+$/i, "").replace(/[\[\]\\]/g, "").trim() || "image";
  return `![${alt}](${url})`;
}

// ---------- live preview ----------

const refresh = StateEffect.define();

// Inline marks hidden when the cursor is elsewhere.
const HIDE = new Set(["EmphasisMark", "StrikethroughMark", "LinkMark", "URL"]);
const hide = Decoration.replace({});

function touches(sel, from, to) {
  return sel.ranges.some((r) => r.from <= to && r.to >= from);
}

function buildDecorations(view, papers) {
  const { state } = view;
  // Markup shows only where the cursor is, and only while editing.
  const sel = view.hasFocus ? state.selection : { ranges: [] };
  const out = [];
  const lineClass = (pos, cls) => out.push(Decoration.line({ class: cls }).range(state.doc.lineAt(pos).from));

  for (const { from, to } of view.visibleRanges) {
    const code = []; // code spans and blocks: no citations there
    syntaxTree(state).iterate({
      from, to,
      enter: (node) => {
        const name = node.name;
        // [@key] parses as a shortcut link; it is drawn as a citation below.
        if (name === "Link" && state.doc.sliceString(node.from, node.from + 2) === "[@") return false;
        const h = /^(ATX|Setext)Heading(\d)$/.exec(name);
        if (h) lineClass(node.from, "cm-h cm-h" + h[2]);
        if (name === "Blockquote") {
          for (let p = node.from; p <= node.to;) {
            const line = state.doc.lineAt(p);
            lineClass(line.from, "cm-quote");
            p = line.to + 1;
          }
        }
        if (name === "Image") {
          const m = IMAGE_SRC.exec(state.doc.sliceString(node.from, node.to));
          if (m) {
            const fig = parseFigure(m[2]);
            const w = fig ? new FigureWidget(fig, m[1]) : new ImageWidget(m[2], m[1]);
            lineClass(node.from, "cm-imgline");
            // Editing it: show the Markdown and the picture below it.
            if (touches(sel, node.from, node.to)) out.push(Decoration.widget({ widget: w, side: 1 }).range(node.to));
            else out.push(Decoration.replace({ widget: w }).range(node.from, node.to));
          }
          return false;
        }
        if (name === "FencedCode" || name === "CodeBlock") {
          code.push([node.from, node.to]);
          for (let p = node.from; p <= node.to;) {
            const line = state.doc.lineAt(p);
            lineClass(line.from, "cm-codeblock");
            p = line.to + 1;
          }
          return false;
        }
        if (name === "InlineCode") {
          code.push([node.from, node.to]);
          if (!touches(sel, node.from, node.to)) {
            const n = node.node;
            for (let c = n.firstChild; c; c = c.nextSibling) if (c.name === "CodeMark") out.push(hide.range(c.from, c.to));
          }
          return false;
        }
        if (name === "HorizontalRule") {
          lineClass(node.from, "cm-hr");
          if (!touches(sel, node.from, node.to)) out.push(hide.range(node.from, node.to));
        }
        if (name === "HeaderMark") {
          const line = state.doc.lineAt(node.from);
          if (!touches(sel, line.from, line.to)) {
            const end = state.doc.sliceString(node.to, node.to + 1) === " " ? node.to + 1 : node.to;
            if (node.from === line.from) out.push(hide.range(node.from, end));
          }
        }
        if (name === "QuoteMark") {
          const line = state.doc.lineAt(node.from);
          if (!touches(sel, line.from, line.to)) {
            const end = state.doc.sliceString(node.to, node.to + 1) === " " ? node.to + 1 : node.to;
            out.push(hide.range(node.from, end));
          }
        }
        if (HIDE.has(name)) {
          const parent = node.node.parent;
          const ok = parent && (name === "EmphasisMark" || name === "StrikethroughMark" || parent.name === "Link");
          if (ok && !touches(sel, parent.from, parent.to)) out.push(hide.range(node.from, node.to));
        }
      },
    });

    // Citations, outside code.
    const text = state.doc.sliceString(from, to);
    for (const m of text.matchAll(CITE_GROUP)) {
      const a = from + m.index, b = a + m[0].length;
      if (code.some(([cf, ct]) => a < ct && b > cf)) continue;
      const keys = keysIn(m[1]);
      if (!keys.length) continue;
      if (touches(sel, a, b)) {
        out.push(Decoration.mark({ class: "cm-cite-source" }).range(a, b));
      } else {
        out.push(Decoration.replace({ widget: new CiteWidget(keys, papers) }).range(a, b));
      }
    }
  }
  return Decoration.set(out, true);
}

function livePreview(papers) {
  return ViewPlugin.fromClass(
    class {
      constructor(view) { this.decorations = buildDecorations(view, papers); }
      update(u) {
        if (u.docChanged || u.selectionSet || u.viewportChanged || u.focusChanged ||
            u.transactions.some((tr) => tr.effects.some((e) => e.is(refresh)))) {
          this.decorations = buildDecorations(u.view, papers);
        }
      }
    },
    { decorations: (v) => v.decorations },
  );
}

// ---------- word counts beside headings ----------

// Words in running text: citations, code and Markdown marks don't count.
const WORD = /[\p{L}\p{N}]+(?:['’\-][\p{L}\p{N}]+)*/gu;
const ATX = /^ {0,3}(#{1,6})(?:[ \t]|$)/;
const FENCE = /^ {0,3}(`{3,}|~{3,})/;

export function countWords(line) {
  const prose = line.replace(/!\[[^\]]*\]\([^)]*\)/g, " ").replace(CITE_GROUP, " ").replace(/(`+)[^`]*?\1/g, " ").replace(/\]\([^)]*\)/g, "]");
  return (prose.match(WORD) || []).length;
}

// For each heading line: [line number, words in its section]. A section runs
// to the next heading of the same or a higher level, so a # counts the ##
// sections under it. The heading's own words are not counted.
export function sectionCounts(doc) {
  const heads = []; // {line, level, words}
  const open = [];  // headings whose sections are still running
  let fence = null;
  for (let i = 1; i <= doc.lines; i++) {
    const text = doc.line(i).text;
    const f = FENCE.exec(text);
    if (fence) { if (f && f[1][0] === fence[0] && f[1].length >= fence.length) fence = null; continue; }
    if (f) { fence = f[1]; continue; }
    const h = ATX.exec(text);
    if (h) {
      const level = h[1].length;
      while (open.length && open[open.length - 1].level >= level) open.pop();
      const head = { line: i, level, words: 0 };
      heads.push(head);
      open.push(head);
      continue;
    }
    if (!open.length) continue;
    const n = countWords(text);
    if (n) for (const o of open) o.words += n;
  }
  return heads.map((h) => [h.line, h.words]);
}

class CountWidget extends WidgetType {
  constructor(n) { super(); this.n = n; }
  eq(o) { return o.n === this.n; }
  toDOM() {
    const s = document.createElement("span");
    s.className = "cm-wordcount";
    s.textContent = this.n.toLocaleString() + (this.n === 1 ? " word" : " words");
    s.setAttribute("aria-label", s.textContent + " in this section");
    return s;
  }
  ignoreEvent() { return true; }
}

function countDecorations(state) {
  return Decoration.set(sectionCounts(state.doc).map(([line, n]) =>
    Decoration.widget({ widget: new CountWidget(n), side: 1 }).range(state.doc.line(line).to)));
}

const wordCounts = StateField.define({
  create: countDecorations,
  update: (deco, tr) => (tr.docChanged ? countDecorations(tr.state) : deco),
  provide: (f) => EditorView.decorations.from(f),
});

// ---------- look ----------

const highlight = HighlightStyle.define([
  { tag: t.strong, fontWeight: "700" },
  { tag: t.emphasis, fontStyle: "italic" },
  { tag: t.strikethrough, textDecoration: "line-through" },
  { tag: t.monospace, fontFamily: "var(--pico-font-family-monospace, monospace)", fontSize: ".9em" },
  { tag: t.link, color: "var(--pico-primary)" },
  { tag: t.url, color: "var(--pico-muted-color)" },
  { tag: [t.processingInstruction, t.contentSeparator], color: "var(--pico-muted-color)" },
  { tag: t.heading, fontWeight: "600" },
  { tag: t.quote, color: "var(--pico-muted-color)" },
]);

const theme = EditorView.theme({
  "&": { fontSize: "1.12rem", background: "transparent" },
  "&.cm-focused": { outline: "none" },
  ".cm-scroller": { fontFamily: "var(--k-serif, Georgia, serif)", lineHeight: "1.75", overflow: "visible" },
  ".cm-content": { padding: "1rem 0", caretColor: "var(--pico-color)" },
  ".cm-line": { padding: "0 .25rem" },
  ".cm-activeLine": { background: "transparent" },
  ".cm-h": { fontWeight: "600", lineHeight: "1.3", paddingTop: ".6em" },
  ".cm-h1": { fontSize: "1.9em" },
  ".cm-h2": { fontSize: "1.5em" },
  ".cm-h3": { fontSize: "1.25em" },
  ".cm-h4, .cm-h5, .cm-h6": { fontSize: "1.1em" },
  ".cm-wordcount": {
    marginLeft: ".8rem", fontFamily: "var(--pico-font-family)", fontSize: ".78rem", fontWeight: "400",
    color: "var(--pico-muted-color)", whiteSpace: "nowrap", userSelect: "none", verticalAlign: "middle",
  },
  ".cm-image": { display: "block", margin: ".5rem 0" },
  // The zero-width cursor helpers beside a block picture would each open an
  // empty line box above and below it.
  ".cm-imgline .cm-widgetBuffer": { display: "none" },
  ".cm-image img": {
    display: "block", maxWidth: "100%", maxHeight: "32rem", borderRadius: ".3rem",
    border: "1px solid var(--pico-muted-border-color)",
  },
  ".cm-figure": { cursor: "pointer", width: "fit-content", maxWidth: "100%" },
  ".cm-figure img": { background: "#fff" },
  ".cm-figure:hover img": { borderColor: "var(--k-seal, #b8402c)" },
  ".cm-figure.cm-image-missing img": { display: "none" },
  ".cm-fig-cap": {
    display: "flex", flexWrap: "wrap", gap: ".2rem .6rem", alignItems: "baseline", marginTop: ".3rem",
    fontFamily: "var(--pico-font-family)", fontSize: ".78rem", lineHeight: "1.35", color: "var(--pico-muted-color)",
  },
  ".cm-fig-name": { fontWeight: "600", color: "var(--pico-color)" },
  ".cm-fig-mode": { letterSpacing: ".02em" },
  ".cm-fig-mode.pinned": { color: "var(--k-seal, #b8402c)" },
  ".cm-fig-warn": { color: "var(--k-partial, #a6741f)", fontWeight: "600" },
  ".cm-image-missing": {
    fontFamily: "var(--pico-font-family)", fontSize: ".85rem", color: "var(--k-contradicts, #b23a3a)",
  },
  ".cm-hr": { position: "relative" },
  ".cm-hr::after": {
    content: '""', position: "absolute", left: ".25rem", right: ".25rem", top: "50%",
    borderTop: "1px solid var(--pico-muted-border-color)", pointerEvents: "none",
  },
  ".cm-quote": { borderLeft: "3px solid var(--pico-muted-border-color)", paddingLeft: ".9rem", color: "var(--pico-muted-color)" },
  ".cm-codeblock": { fontFamily: "var(--pico-font-family-monospace, monospace)", fontSize: ".9em", background: "var(--pico-code-background-color)" },
  ".cm-cite": { color: "var(--pico-primary)" },
  ".cm-cite-key": { cursor: "pointer", borderBottom: "1px dotted currentColor" },
  ".cm-cite-key:hover": { borderBottomStyle: "solid" },
  ".cm-cite-missing": { color: "var(--k-contradicts, #b23a3a)" },
  ".cm-cite-source": { color: "var(--pico-primary)", fontFamily: "var(--pico-font-family-monospace, monospace)", fontSize: ".9em" },
  ".cm-cursor, .cm-dropCursor": { borderLeftColor: "var(--pico-color)" },
  ".cm-selectionBackground, &.cm-focused .cm-selectionBackground, ::selection": {
    background: "color-mix(in srgb, var(--pico-primary) 28%, transparent) !important",
  },
  ".cm-tooltip": {
    background: "var(--pico-background-color)", color: "var(--pico-color)",
    border: "1px solid var(--pico-muted-border-color)", borderRadius: ".45rem",
    boxShadow: "0 .5rem 1.5rem rgba(0,0,0,.18)", overflow: "hidden",
  },
  ".cm-tooltip-autocomplete": { fontFamily: "var(--pico-font-family)", fontSize: ".9rem" },
  ".cm-tooltip-autocomplete > ul": { maxHeight: "18rem" },
  ".cm-tooltip-autocomplete > ul > li": { padding: ".3rem .7rem !important", lineHeight: "1.4" },
  ".cm-tooltip-autocomplete > ul > li[aria-selected]": {
    background: "color-mix(in srgb, var(--pico-color) 12%, transparent)", color: "var(--pico-color)",
  },
  ".cm-completionInfo": { padding: ".4rem .7rem", maxWidth: "22rem" },
  ".cm-placeholder": { color: "var(--pico-muted-color)" },
  ".cm-completionDetail": { marginLeft: ".75em", color: "var(--pico-muted-color)", fontStyle: "normal" },
  // Argument checks: ink-coloured underlines rather than the default squiggles.
  ".cm-lintRange": { backgroundImage: "none", paddingBottom: "0", textUnderlineOffset: "4px", textDecorationSkipInk: "none" },
  ".cm-lintRange-error": { textDecoration: "underline wavy var(--k-contradicts, #94406a) 1.5px" },
  ".cm-lintRange-warning": { textDecoration: "underline wavy var(--k-partial, #a6741f) 1.5px" },
  ".cm-lintRange-info": { textDecoration: "underline dotted var(--pico-muted-color) 1.5px" },
  ".cm-lintRange-active": { backgroundColor: "color-mix(in srgb, var(--k-partial, #a6741f) 14%, transparent)" },
  ".cm-tooltip-lint": { padding: "0", maxWidth: "28rem", fontFamily: "var(--pico-font-family)", fontSize: ".88rem" },
  ".cm-diagnostic": { padding: ".55rem .8rem", borderLeft: "3px solid var(--pico-muted-border-color)", whiteSpace: "normal", lineHeight: "1.45" },
  ".cm-diagnostic-error": { borderLeftColor: "var(--k-contradicts, #94406a)" },
  ".cm-diagnostic-warning": { borderLeftColor: "var(--k-partial, #a6741f)" },
  ".cm-diagnostic-info": { borderLeftColor: "var(--pico-muted-color)" },
  ".cm-diagnosticSource": { display: "none" },
  ".cm-diagnosticText": { display: "block" },
  ".cm-diagnosticAction": {
    font: "inherit", fontSize: ".8rem", margin: ".45rem .4rem 0 0", padding: ".1rem .55rem", width: "auto",
    background: "transparent", color: "var(--pico-primary)", border: "1px solid var(--pico-primary)", borderRadius: ".3rem",
  },
  ".cm-panels": { background: "var(--pico-background-color)", color: "var(--pico-color)" },
  ".cm-panels-bottom": { borderTop: "1px solid var(--pico-muted-border-color)" },
});

// ---------- citekey completion: type [@ ----------

function citeCompletion(papers) {
  return (ctx) => {
    const m = ctx.matchBefore(/@[\w:.#$%&\-+?<>~/]*/);
    if (!m) return null;
    const line = ctx.state.doc.lineAt(m.from);
    const before = line.text.slice(0, m.from - line.from);
    if (!/\[[^\]]*$/.test(before)) return null; // only inside [ ... ]
    return {
      from: m.from + 1,
      options: [...papers.values()].map((p) => ({
        label: p.key, detail: citeLabel(p), info: p.title, type: "text",
      })),
      validFor: /^[\w:.#$%&\-+?<>~/]*$/,
    };
  };
}

// ---------- slash commands: type / ----------

// Block prefixes a line can carry; a command replaces whichever is there.
const LINE_PREFIX = /^(\s*)(#{1,6}\s+|>\s?|[-*+]\s+\[[ xX]\]\s+|[-*+]\s+|\d+[.)]\s+)?/;

const SLASH = [
  { label: "Heading 1", detail: "#", prefix: "# " },
  { label: "Heading 2", detail: "##", prefix: "## " },
  { label: "Heading 3", detail: "###", prefix: "### " },
  { label: "Text", detail: "plain paragraph", prefix: "" },
  { label: "Bulleted list", detail: "-", prefix: "- " },
  { label: "Numbered list", detail: "1.", prefix: "1. " },
  { label: "To-do", detail: "- [ ]", prefix: "- [ ] " },
  { label: "Quote", detail: ">", prefix: "> " },
  { label: "Citation", detail: "[@citekey]", cite: true },
  { label: "Image", detail: "upload a picture", image: true },
  { label: "Figure from a flow", detail: "linked to a flow", figure: true },
  { label: "Code block", detail: "```", block: "```\n", after: "\n```", },
  { label: "Divider", detail: "---", block: "---\n", after: "" },
];

function applySlash(cmd) {
  return (view, _c, from, to) => {
    // from..to is the word after the slash; remove the slash too.
    const start = from - 1;
    const line = view.state.doc.lineAt(start);
    if (cmd.image) {
      view.dispatch({ changes: { from: start, to }, selection: { anchor: start } });
      pickImages(view);
      return;
    }
    if (cmd.figure) {
      view.dispatch({ changes: { from: start, to }, selection: { anchor: start } });
      const pick = figurePickers.get(view);
      if (pick) pick(start);
      return;
    }
    if (cmd.cite) {
      view.dispatch({ changes: { from: start, to, insert: "[@]" }, selection: { anchor: start + 2 } });
      startCompletion(view);
      return;
    }
    const rest = line.text.slice(0, start - line.from) + line.text.slice(to - line.from);
    if (cmd.prefix !== undefined) {
      const m = LINE_PREFIX.exec(rest);
      const body = rest.slice(m[0].length);
      const text = m[1] + cmd.prefix + body;
      // Keep the cursor where the slash was, shifted by the prefix change.
      const at = start - line.from, head = m[1].length + cmd.prefix.length;
      const caret = line.from + (at >= m[0].length ? at - m[0].length + head : head);
      view.dispatch({ changes: { from: line.from, to: line.to, insert: text }, selection: { anchor: caret } });
      return;
    }
    // Blocks: on an empty line (or one holding only a "> " or "- " marker)
    // replace it, otherwise start below it.
    if (!rest.slice(LINE_PREFIX.exec(rest)[0].length).trim()) {
      const text = cmd.block + cmd.after;
      view.dispatch({ changes: { from: line.from, to: line.to, insert: text }, selection: { anchor: line.from + cmd.block.length } });
    } else {
      const text = "\n\n" + cmd.block + cmd.after;
      view.dispatch({
        changes: [{ from: start, to }, { from: line.to, insert: text }],
        selection: { anchor: line.to - (to - start) + 2 + cmd.block.length },
      });
    }
  };
}

function slashCompletion(ctx) {
  const m = ctx.matchBefore(/\/[\w-]*/);
  if (!m) return null;
  const before = m.from > 0 ? ctx.state.sliceDoc(m.from - 1, m.from) : "";
  if (before && !/\s/.test(before)) return null; // not in "and/or" or URLs
  return {
    from: m.from + 1,
    // boost keeps the menu in this order rather than alphabetical.
    options: SLASH.map((c, i) => ({ label: c.label, detail: c.detail, apply: applySlash(c), type: "keyword", boost: 50 - i })),
    validFor: /^[\w-]*$/,
  };
}

// ---------- adding images: paste, drop, /Image ----------

const uploaders = new WeakMap(); // view -> opts.uploadImage
const figurePickers = new WeakMap(); // view -> opts.pickFigure

// Uploads the images and writes each on its own line at pos (default: the
// cursor). Other files are ignored.
export async function insertImages(view, files, pos) {
  const upload = uploaders.get(view);
  const images = [...files].filter((f) => f.type.startsWith("image/"));
  if (!upload || !images.length) return false;
  let md = [];
  for (const f of images) {
    try {
      const { url, name } = await upload(f);
      md.push(imageMarkdown(name || f.name, url));
    } catch (e) {
      alert(`Could not add ${f.name || "the image"}: ${e.message || e}`);
    }
  }
  if (!md.length) return true;
  const { state } = view;
  const at = Math.min(pos ?? state.selection.main.head, state.doc.length);
  const line = state.doc.lineAt(at);
  const before = at > line.from ? "\n\n" : "";
  const after = at < line.to ? "\n\n" : "";
  const text = before + md.join("\n\n") + after;
  view.dispatch({ changes: { from: at, insert: text }, selection: { anchor: at + text.length - after.length }, scrollIntoView: true });
  view.focus();
  return true;
}

function pickImages(view) {
  const input = document.createElement("input");
  input.type = "file";
  input.accept = "image/png,image/jpeg,image/gif,image/webp,image/bmp";
  input.multiple = true;
  const at = view.state.selection.main.head;
  input.onchange = () => insertImages(view, input.files, at);
  input.click();
}

const hasImage = (dt) => dt && [...dt.items || []].some((i) => i.kind === "file" && i.type.startsWith("image/"));

// ---------- the sentence being written ----------

// Abbreviations whose full stop does not end a sentence: "Smith et al.
// Found", "e.g. GRN inference", "Fig. 2", and initials such as "J. Smith".
const ABBREV = String.raw`\b(?:et al|e\.g|i\.e|[Cc]f|[Vv]s|[Ff]igs?|[Ee]qs?|[Rr]efs?|[Tt]ab|[Ss]uppl|[Ss]ect?|[Cc]h|[Vv]ol|[Nn]o|pp?|ca|approx|resp|incl|Dr|Prof|Mr|Mrs|Ms|St|[A-Z])\.`;

// A sentence ends at . ! or ? followed by space and something that can
// start a sentence, unless the full stop belongs to an abbreviation.
const SENTENCE_END = new RegExp(String.raw`(?<=[.!?])(?<!${ABBREV})\s+(?=[A-Z0-9"'(\[])`, "g");

// The sentence the cursor is in, or the one it has just finished, without
// citations or Markdown marks, for the suggestions panel.
export function sentenceAt(state) {
  const head = state.selection.main.head;
  const line = state.doc.lineAt(head);
  const at = head - line.from;
  let start = 0, end = line.text.length;
  for (const m of line.text.matchAll(SENTENCE_END)) {
    const next = m.index + m[0].length; // where the following sentence starts
    if (next <= at) start = next;
    else { end = m.index; break; }
  }
  return line.text.slice(start, end)
    .replace(/!\[[^\]]*\]\([^)]*\)/g, " ").replace(CITE_GROUP, " ").replace(/[#*_`>~]+/g, " ").replace(/\s+/g, " ").trim();
}

// ---------- argument checks ----------

// Every sentence that cites something, with its position. Sentences inside
// fenced code are skipped.
export function citedSentences(state) {
  const out = [];
  let fence = null;
  for (let n = 1; n <= state.doc.lines; n++) {
    const line = state.doc.line(n);
    const f = /^\s*(```|~~~)/.exec(line.text);
    if (f) { fence = fence === null ? f[1] : (fence === f[1] ? null : fence); continue; }
    if (fence !== null || !line.text.includes("@")) continue;
    const bounds = [0];
    for (const m of line.text.matchAll(SENTENCE_END)) bounds.push(m.index, m.index + m[0].length);
    bounds.push(line.text.length);
    for (let i = 0; i < bounds.length; i += 2) {
      let a = bounds[i], b = bounds[i + 1];
      const seg = line.text.slice(a, b);
      a += seg.length - seg.trimStart().length;
      b -= seg.length - seg.trimEnd().length;
      const text = line.text.slice(a, b);
      const keys = [];
      for (const m of text.matchAll(CITE_GROUP)) for (const k of keysIn(m[1])) if (!keys.includes(k)) keys.push(k);
      if (keys.length) out.push({ from: line.from + a, to: line.from + b, text, keys });
    }
  }
  return out;
}

const escapeRe = (s) => s.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");

// Where in a sentence a finding points: the word it is about, or else the
// sentence without its citations. (Citations are drawn as widgets, which
// cannot carry an underline, so findings about a cited paper mark the
// sentence and name the paper in their message.)
function findingRange(s, d) {
  const m = d.word ? new RegExp("\\b" + escapeRe(d.word) + "\\b", "i").exec(s.text) : null;
  if (m) return { from: s.from + m.index, to: s.from + m.index + m[0].length };
  const end = s.text.search(/\s*\[[^\]]*@[^\]]*\][.!?]?$/);
  return { from: s.from, to: s.from + (end > 0 ? end : s.text.length) };
}

const SEVERITY = { error: "error", warning: "warning", info: "info" };

// Dispatched to check every cited sentence again.
const recheckEffect = StateEffect.define();

// The checks run on kenkyu's side (POST /write/check, package check); the
// editor sends the cited sentences it has not asked about yet and keeps
// the answers by sentence, so typing in one sentence re-checks only that one.
function argumentChecks(opts) {
  const cache = new Map();
  const id = (s) => s.text;
  const open = (url) => () => window.open(url, "_blank", "noopener");
  const source = async (view) => {
    const state = view.state;
    const sents = citedSentences(state);
    const todo = [];
    for (const s of sents) if (!cache.has(id(s)) && !todo.some((t) => id(t) === id(s))) todo.push(s);
    if (todo.length) {
      const results = await opts.check(todo.map((s) => ({ text: s.text, keys: s.keys })));
      if (!results) return []; // kenkyu is not answering; the save indicator says so
      todo.forEach((s, i) => cache.set(id(s), results[i] || []));
    }
    const out = [];
    for (const s of sents) {
      for (const d of cache.get(id(s)) || []) {
        const actions = [];
        if (d.claim) actions.push({ name: "Open claim", apply: open("/claims/" + d.claim) });
        if (d.claim && (d.kind === "contested" || d.kind === "contradicts" || d.kind === "single-source"))
          actions.push({ name: "Evidence against", apply: open("/claims/" + d.claim + "/challenge") });
        if (d.kind === "unmatched")
          actions.push({ name: "Add as claim", apply: open("/claims/new?paper=" + encodeURIComponent(d.key) + "&text=" +
            encodeURIComponent(s.text.replace(CITE_GROUP, "").replace(/\s+([.!?])$/, "$1").replace(/\s+/g, " ").trim())) });
        out.push({ ...findingRange(s, d), severity: SEVERITY[d.severity] || "info", source: "kenkyu", message: d.message, actions });
      }
    }
    return out;
  };
  return {
    extension: linter(source, {
      delay: 1200,
      needsRefresh: (u) => u.transactions.some((tr) => tr.effects.some((e) => e.is(recheckEffect))),
    }),
    forget() { cache.clear(); },
  };
}

// Counts of the findings now shown, by severity.
function findingCounts(state) {
  const n = { error: 0, warning: 0, info: 0 };
  forEachDiagnostic(state, (d) => { n[d.severity] = (n[d.severity] || 0) + 1; });
  return n;
}

// ---------- mount ----------

export function mount(parent, opts) {
  const papers = opts.papers; // Map: citekey -> {key, id, authors, year, title, venue, doi}
  let timer = null, lastSentence = "";
  const checks = opts.check ? argumentChecks(opts) : null;

  const fireSentence = (state, force) => {
    const s = sentenceAt(state);
    if (s.length < 12 || (!force && s === lastSentence)) return;
    lastSentence = s;
    opts.onSentence && opts.onSentence(s);
  };

  const view = new EditorView({
    parent,
    state: EditorState.create({
      doc: opts.doc || "",
      extensions: [
        history(),
        drawSelection(),
        highlightActiveLine(),
        closeBrackets(),
        EditorView.lineWrapping,
        markdown({ base: markdownLanguage }),
        syntaxHighlighting(highlight),
        livePreview(papers),
        wordCounts,
        autocompletion({ override: [citeCompletion(papers), slashCompletion], icons: false }),
        checks ? checks.extension : [],
        keymap.of([...defaultKeymap, ...historyKeymap, indentWithTab, ...lintKeymap]),
        placeholderExt(opts.placeholder || ""),
        theme,
        EditorView.domEventHandlers({
          paste(ev, view) {
            if (!hasImage(ev.clipboardData)) return false;
            ev.preventDefault();
            insertImages(view, ev.clipboardData.files);
            return true;
          },
          drop(ev, view) {
            if (!hasImage(ev.dataTransfer)) return false;
            ev.preventDefault();
            const pos = view.posAtCoords({ x: ev.clientX, y: ev.clientY });
            insertImages(view, ev.dataTransfer.files, pos ?? undefined);
            return true;
          },
          mousedown(ev, view) {
            const f = ev.target.closest && ev.target.closest(".cm-figure");
            if (f && opts.onFigureClick && ev.button === 0) {
              ev.preventDefault();
              opts.onFigureClick(parseFigure(f.dataset.figure), view.posAtDOM(f));
              return true;
            }
            const k = ev.target.closest && ev.target.closest(".cm-cite-key");
            if (!k) return false;
            ev.preventDefault();
            opts.onCiteClick && opts.onCiteClick(k.dataset.key);
            return true;
          },
        }),
        EditorView.updateListener.of((u) => {
          if (opts.onFindings && u.transactions.some((tr) => tr.effects.some((e) => e.is(setDiagnosticsEffect))))
            opts.onFindings(findingCounts(u.state));
          if (!u.docChanged) return;
          opts.onChange && opts.onChange(u.state.doc.toString());
          clearTimeout(timer);
          // Right away when a sentence ends, otherwise after a pause.
          let ended = false;
          u.changes.iterChanges((_a, _b, _c, _d, ins) => { if (/[.!?]\s*$/.test(ins.toString())) ended = true; });
          if (ended) fireSentence(u.state, false);
          else timer = setTimeout(() => fireSentence(view.state, false), 900);
        }),
      ],
    }),
  });

  if (opts.uploadImage) uploaders.set(view, opts.uploadImage);
  if (opts.pickFigure) figurePickers.set(view, opts.pickFigure);

  // The figure link (url) nearest to pos: [from, to] of the URL in the text.
  const findFigure = (url, near) => {
    const text = view.state.doc.toString();
    let best = null;
    for (let i = text.indexOf("](" + url); i >= 0; i = text.indexOf("](" + url, i + 1)) {
      const at = i + 2;
      if (!best || Math.abs(at - near) < Math.abs(best[0] - near)) best = [at, at + url.length];
    }
    return best;
  };

  return {
    view,
    // Cite key at the cursor. Just after a sentence's full stop, the
    // citation goes before it; next to an existing citation, it joins it.
    insertCite(key) {
      const { state } = view;
      const head = state.selection.main.head;
      const line = state.doc.lineAt(head);
      let pos = head;
      const before = line.text.slice(0, head - line.from);
      const trail = /([.!?])(\s*)$/.exec(before);
      if (trail) pos = head - trail[0].length;
      // Joining an existing group that ends right here?
      const upto = state.doc.sliceString(line.from, pos).replace(/\s+$/, "");
      const g = /\[(\s*@[^\]\n]*)\]$/.exec(upto);
      if (g && keysIn(g[1]).length) {
        if (keysIn(g[1]).includes(key)) return;
        const close = line.from + upto.length - 1;
        view.dispatch({ changes: { from: close, insert: "; @" + key } });
      } else {
        const sp = pos > line.from && !/\s/.test(state.doc.sliceString(pos - 1, pos)) ? " " : "";
        const ins = sp + "[@" + key + "]";
        const moveTo = trail ? head + ins.length : pos + ins.length;
        view.dispatch({ changes: { from: pos, insert: ins }, selection: { anchor: moveTo } });
      }
      view.focus();
    },
    // Put the cursor at pos and scroll it into view.
    goTo(pos) {
      view.dispatch({ selection: { anchor: pos }, scrollIntoView: true });
      view.focus();
    },
    // Redraw citations after the paper list changes.
    refresh() { view.dispatch({ effects: refresh.of(null) }); },
    // Ask for suggestions for the sentence at the cursor, even if unchanged.
    suggestNow() { fireSentence(view.state, true); },
    // Check every cited sentence again (claims may have changed elsewhere).
    recheck() { if (checks) { checks.forget(); view.dispatch({ effects: recheckEffect.of(null) }); } },
    // Move to the next finding and show it.
    nextFinding() { view.focus(); nextDiagnostic(view); },
    text() { return view.state.doc.toString(); },
    // Load figures that follow a flow again (the flow changed).
    refreshFigures() {
      figRev++;
      view.dispatch({ effects: refresh.of(null) });
    },
    // Forget what figures' captions said and ask again.
    recheckFigures() { figStatus.clear(); this.refreshFigures(); },
    // Point the figure link nearest pos at a new URL (pin, unpin, update).
    // Returns the new position of the link, or -1.
    relinkFigure(oldURL, newURL, pos) {
      const r = findFigure(oldURL, pos ?? 0);
      if (!r) return -1;
      view.dispatch({ changes: { from: r[0], to: r[1], insert: newURL } });
      return r[0];
    },
    // Write a figure on its own line at pos (default: the cursor).
    insertFigure(alt, url, pos) {
      const { state } = view;
      const at = Math.min(pos ?? state.selection.main.head, state.doc.length);
      const line = state.doc.lineAt(at);
      const before = at > line.from ? "\n\n" : "";
      const after = at < line.to ? "\n\n" : "";
      const md = `![${(alt || "Figure").replace(/[\[\]\\]/g, "").trim() || "Figure"}](${url})`;
      const text = before + md + after;
      view.dispatch({ changes: { from: at, insert: text }, selection: { anchor: at + text.length - after.length }, scrollIntoView: true });
      return at + before.length;
    },
  };
}

window.KenkyuEditor = { mount, citedKeys, citeLabel, keysIn, sentenceAt, sectionCounts, imageMarkdown, citedSentences, parseFigure, figureURL };
