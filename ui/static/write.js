// The Write page: autosave, live suggestions, citation pills and the
// reference list. The editor itself is static/editor.js (source: ui/editor).
(() => {
  const data = JSON.parse(document.getElementById("doc-data").textContent);
  const papers = new Map(); // citekey -> paper
  const $ = (id) => document.getElementById(id);
  const titleEl = $("doc-title"), stateEl = $("save-state"), sugEl = $("suggestions");
  const K = window.KenreiEditor;

  // ---------- saving ----------
  let dirty = false, saveTimer = null, saving = false;
  let wanted = false; // suggestions are waiting for a save to finish
  const form = () => {
    const f = new FormData();
    f.set("title", titleEl.value);
    f.set("body", ed.text());
    return f;
  };
  async function save() {
    if (saving) { saveTimer = setTimeout(save, 300); return; }
    saving = true; dirty = false;
    stateEl.textContent = "Saving…";
    try {
      const res = await fetch(`/write/${data.id}`, { method: "POST", body: form() });
      if (!res.ok) throw new Error(res.status);
      stateEl.textContent = dirty ? "Edited" : "Saved";
      if (dirty) scheduleSave();
      loadSuggestions();
    } catch (e) {
      dirty = true;
      stateEl.textContent = "Not saved: is kenrei still running?";
      saveTimer = setTimeout(save, 5000);
    } finally {
      saving = false;
    }
  }
  function scheduleSave() {
    dirty = true;
    stateEl.textContent = "Edited";
    clearTimeout(saveTimer);
    saveTimer = setTimeout(save, 700);
  }
  const flush = () => { if (dirty) navigator.sendBeacon(`/write/${data.id}`, form()); };
  addEventListener("pagehide", flush);
  document.addEventListener("visibilitychange", () => { if (document.hidden) flush(); });
  titleEl.addEventListener("input", () => {
    const t = titleEl.value || "Untitled";
    document.title = t + " · kenrei";
    const crumb = document.querySelector("[data-crumb-title]");
    if (crumb) crumb.textContent = t;
    const link = document.querySelector(`.sb-docs a[href="/write/${data.id}"]`);
    if (link) link.lastChild.textContent = t;
    scheduleSave();
  });

  const docxLink = $("download-docx");
  docxLink?.addEventListener("click", async (ev) => {
    if (!dirty) return;
    ev.preventDefault();
    await save();
    if (!dirty) window.location.href = docxLink.href;
  });

  // ---------- references ----------
  const initials = (given) => given.split(/[\s.\-]+/).filter(Boolean).map((w) => w[0].toUpperCase() + ".").join("");
  function authorList(authors) {
    const names = (authors || "").split(";").map((a) => a.trim()).filter(Boolean).map((a) => {
      const [fam, giv] = a.split(",").map((x) => (x || "").trim());
      return giv ? `${fam}, ${initials(giv)}` : fam;
    });
    if (names.length <= 1) return names.join("");
    return names.slice(0, -1).join(", ") + " and " + names[names.length - 1];
  }
  const firstFamily = (p) => ((p.authors || p.title || p.key).split(";")[0].split(",")[0] || "").toLowerCase();

  function el(tag, attrs, ...kids) {
    const e = document.createElement(tag);
    Object.assign(e, attrs || {});
    e.append(...kids.filter((k) => k != null && k !== ""));
    return e;
  }

  function renderRefs() {
    const text = ed.text();
    const keys = K.citedKeys(text);
    const list = $("ref-list");
    $("ref-empty").hidden = keys.length > 0;
    const entries = keys.map((k) => papers.get(k) || { key: k, missing: true });
    entries.sort((a, b) => a.missing - b.missing || firstFamily(a).localeCompare(firstFamily(b)) ||
      (a.year || "").localeCompare(b.year || "") || (a.title || "").localeCompare(b.title || ""));
    list.replaceChildren(...entries.map((p) => {
      const back = el("a", { href: "#", className: "ref-back", title: "Back to where it is first cited", textContent: "↩" });
      back.addEventListener("click", (ev) => {
        ev.preventDefault();
        const i = ed.text().search(new RegExp("@" + p.key.replace(/[.*+?^${}()|[\]\\]/g, "\\$&") + "(?![\\w:.#$%&\\-+?<>~/])"));
        if (i >= 0) ed.goTo(i);
      });
      if (p.missing) {
        return el("li", { id: "ref-" + p.key, className: "missing" },
          el("code", { textContent: "@" + p.key }), " is not in the library. ",
          el("a", { href: "/papers/new", target: "_blank", textContent: "Add it" }), " ", back);
      }
      const doi = p.doi ? el("a", { href: "https://doi.org/" + p.doi, target: "_blank", rel: "noopener", textContent: "https://doi.org/" + p.doi }) : null;
      return el("li", { id: "ref-" + p.key },
        authorList(p.authors) || p.title, ` (${p.year || "n.d."}) `,
        el("a", { href: "/papers/" + p.id, target: "_blank", textContent: p.title || p.key }), ". ",
        p.venue ? el("em", { textContent: p.venue }) : null, p.venue ? ". " : null,
        doi, " ", back);
    }));
  }

  function showRef(key) {
    const target = document.getElementById("ref-" + key);
    if (!target) return;
    target.scrollIntoView({ behavior: "smooth", block: "center" });
    target.classList.remove("flash-ref");
    void target.offsetWidth; // restart the animation
    target.classList.add("flash-ref");
  }

  // ---------- suggestions ----------
  // Searching while the draft is being written finds the library locked, so
  // the sentence is saved first and htmx loads its suggestions after that.
  const sugForm = $("suggest-form");
  function suggest(sentence) {
    sugForm.elements.q.value = sentence;
    wanted = true;
    if (saving) return; // save() loads them when it is done
    if (!dirty) { loadSuggestions(); return; }
    clearTimeout(saveTimer);
    save();
  }
  function loadSuggestions() {
    if (!wanted) return;
    wanted = false;
    htmx.trigger(sugForm, "suggest");
  }
  sugEl.addEventListener("click", (ev) => {
    const b = ev.target.closest("[data-cite]");
    if (!b) return;
    ed.insertCite(b.dataset.cite);
    b.classList.add("cited");
  });
  $("suggest-now").addEventListener("click", () => ed.suggestNow());

  // ---------- papers ----------
  async function loadPapers() {
    try {
      const list = await (await fetch("/api/papers")).json();
      papers.clear();
      for (const p of list) papers.set(p.key, p);
      ed.refresh();
      renderRefs();
    } catch { /* keep what we have */ }
  }
  // Papers and claims may have changed in another tab.
  addEventListener("focus", () => { loadPapers(); ed.recheck(); });

  // ---------- argument checks ----------
  async function check(sentences) {
    try {
      const res = await fetch("/write/check", {
        method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ sentences }),
      });
      if (!res.ok) return null;
      return (await res.json()).results;
    } catch { return null; }
  }
  const findingsEl = $("findings");
  const count = (n, one, many) => `${n} ${n === 1 ? one : many}`;
  function showFindings(n) {
    const parts = [];
    if (n.error) parts.push(count(n.error, "error", "errors"));
    if (n.warning) parts.push(count(n.warning, "warning", "warnings"));
    if (n.info) parts.push(count(n.info, "note", "notes"));
    findingsEl.hidden = false;
    findingsEl.textContent = parts.length ? parts.join(" · ") : "No issues";
    findingsEl.disabled = !parts.length;
    findingsEl.dataset.level = n.error ? "error" : n.warning ? "warning" : n.info ? "info" : "";
  }
  findingsEl.addEventListener("click", () => ed.nextFinding());

  // ---------- editor ----------
  let refsTimer = null;
  const ed = K.mount($("editor"), {
    doc: data.body,
    papers,
    placeholder: "Start writing. Markdown works: # headings, **bold**, *italics*, > quotes. Cite with [@citekey].",
    onChange: () => {
      scheduleSave();
      clearTimeout(refsTimer);
      refsTimer = setTimeout(renderRefs, 400);
    },
    onSentence: suggest,
    check,
    onFindings: showFindings,
    onCiteClick: showRef,
    // Figures from flows: clicking one opens its flow beside the document;
    // /Figure from a flow opens the panel to pick one.
    onFigureClick: (fig, pos) => flowPanel.openFigure(fig, pos),
    pickFigure: (at) => flowPanel.openPicker(at),
    // Pasted, dropped or /Image pictures are kept in the library.
    uploadImage: async (file) => {
      const f = new FormData();
      f.set("image", file, file.name || "image.png");
      const res = await fetch("/images", { method: "POST", body: f });
      if (!res.ok) throw new Error((await res.text()).trim() || res.status);
      return res.json();
    },
  });
  renderRefs();
  loadPapers();
  if (!data.body) ed.view.focus();

  // ---------- the Flow panel ----------
  // A flow's canvas (kenryu, served by kenrei at /kenryu/) in a frame beside
  // the document. It opens for one figure (to pin it, unpin it or see where
  // it comes from) or to add a figure, and closes again.
  const flowPanel = (() => {
    const root = document.documentElement;
    const panel = $("flow-panel"), frame = $("fp-frame"), bar = $("fp-bar"), nameEl = $("fp-name");
    const pick = $("fp-pick");
    const st = {
      mode: null,   // "figure" or "insert"
      fig: null,    // the figure: {url, flow, version, node}
      pos: 0,       // where the figure is in the text
      flow: null,   // the flow in the frame
      sel: null,    // the node selected on the canvas: {node, title, figure}
      at: 0,        // where an added figure goes
      status: null, // the figure's caption status
      busy: false,
    };
    let redrawTimer = null, flushes = 0;
    const waiting = new Map(); // flush id -> resolve

    try { const w = localStorage.getItem("kenrei-flow-width"); if (w) root.style.setProperty("--fp-w", w); } catch {}

    function show() {
      panel.hidden = false;
      root.classList.add("flow-open");
    }
    function close() {
      panel.hidden = true;
      root.classList.remove("flow-open");
      st.mode = null;
      ed.recheckFigures();
    }

    function loadFlow(id, node, name) {
      pick.hidden = true;
      frame.hidden = false;
      nameEl.textContent = name || "Flow " + id;
      nameEl.href = "/flows/" + id;
      if (st.flow === id && frame.src) {
        if (node) frame.contentWindow.postMessage({ type: "kenkyu:select", node }, location.origin);
        return;
      }
      st.flow = id;
      st.sel = null;
      frame.src = `/kenryu/?flow=${id}` + (node ? `&node=${encodeURIComponent(node)}` : "");
    }

    // Ask the canvas to save now, so a pin freezes what is on screen.
    function flush() {
      if (frame.hidden || !frame.contentWindow) return Promise.resolve();
      const id = ++flushes;
      return new Promise((resolve) => {
        waiting.set(id, resolve);
        frame.contentWindow.postMessage({ type: "kenkyu:flush", id }, location.origin);
        setTimeout(() => { waiting.delete(id); resolve(); }, 3000);
      });
    }

    async function loadStatus() {
      if (st.mode !== "figure") return;
      try {
        const res = await fetch(st.fig.url.replace(/\.png$/, ".json"), { cache: "no-store" });
        st.status = await res.json();
        if (st.status.name) nameEl.textContent = st.status.name;
      } catch { st.status = null; }
      render();
    }

    const button = (label, cls, onclick, title) => {
      const b = el("button", { type: "button", className: cls || "", textContent: label, title: title || "" });
      b.disabled = st.busy;
      b.addEventListener("click", onclick);
      return b;
    };

    function render() {
      bar.replaceChildren();
      if (st.mode === "insert") {
        if (!st.flow) return;
        const s = st.sel;
        const ok = s && s.figure;
        bar.append(el("span", { className: "fp-state" },
          ok ? el("span", {}, "Selected: ", el("strong", { textContent: s.title })) :
            el("span", { className: "muted", textContent: s && s.node ? `${s.title} does not draw a figure. Select a node whose output is a plot.` :
              "Select the node that draws the figure." })),
          button("Insert figure", "", insert, "Add this node's figure to the document. It follows the flow as you change it."));
        bar.lastChild.disabled = !ok || st.busy;
        bar.append(button("Choose another flow", "secondary", () => openPicker(st.at)));
        return;
      }
      if (st.mode !== "figure") return;
      const { fig } = st, s = st.status || {};
      const title = s.title || "node " + fig.node;
      const state = el("span", { className: "fp-state" });
      if (s.missing === "flow") state.append(el("span", { className: "fp-warn", textContent: "This flow was deleted." }));
      else if (fig.version) {
        state.append(el("span", { className: "fp-pinned", textContent: `Pinned to version ${fig.version}` }), ` · ${title}. `);
        if (s.changed) state.append(el("span", { className: "fp-warn", textContent: "The flow has changed since." }));
        else state.append(el("span", { className: "muted", textContent: "The flow has not changed since." }));
      } else {
        state.append(el("strong", { textContent: title }), " follows the flow: change it and the figure is redrawn.");
      }
      if (s.stale) state.append(" ", el("span", { className: "fp-warn", textContent: "Redrawing failed; the figure shown is from before." }));
      if (s.error && (s.stale || !s.drawn)) state.append(" ", el("span", { className: "fp-err", textContent: s.error }));
      bar.append(state);
      if (s.missing === "flow") return;
      if (fig.version) {
        if (s.changed) bar.append(button("Update pin", "", pin, "Freeze the flow as it is now and show that figure"));
        bar.append(button("Follow the flow", "secondary", () => relink(0), "Unpin: the figure follows the flow again"));
      } else {
        bar.append(button("Pin", "", pin, "Freeze the flow as it is now; the figure stays as it is until you update the pin"));
      }
      const s2 = st.sel;
      if (s2 && s2.figure && s2.node && s2.node !== fig.node && st.flow === fig.flow) {
        bar.append(button(`Show ${s2.title} instead`, "secondary", () => retarget(s2), "Point this figure at the selected node"));
      }
    }

    async function pin() {
      st.busy = true; render();
      try {
        await flush();
        const body = new URLSearchParams({ node: st.fig.node });
        const res = await fetch(`/flows/${st.fig.flow}/freeze`, { method: "POST", body });
        if (!res.ok) throw new Error((await res.text()).trim() || res.status);
        const { version, error } = await res.json();
        relink(version);
        if (error) alert("Pinned, but the figure could not be drawn: " + error);
      } catch (e) {
        alert("Could not pin the figure: " + (e.message || e));
      } finally {
        st.busy = false; render();
      }
    }

    function relink(version, node) {
      const fig = st.fig;
      const url = K.figureURL(fig.flow, node || fig.node, version);
      const at = ed.relinkFigure(fig.url, url, st.pos);
      if (at < 0) { alert("That figure is no longer in the document."); close(); return; }
      st.pos = at;
      st.fig = K.parseFigure(url);
      st.status = null;
      render();
      loadStatus();
    }

    function retarget(sel) {
      relink(0, sel.node); // the node may not exist in the pinned version
    }

    async function insert() {
      const s = st.sel;
      if (!s || !s.figure) return;
      st.busy = true; render();
      await flush();
      const url = K.figureURL(st.flow, s.node, 0);
      const pos = ed.insertFigure(s.title, url, st.at);
      st.busy = false;
      openFigure(K.parseFigure(url), pos);
    }

    function openFigure(fig, pos) {
      if (!fig) return;
      st.mode = "figure"; st.fig = fig; st.pos = pos; st.status = null;
      show();
      loadFlow(fig.flow, fig.node);
      render();
      loadStatus();
    }

    async function openPicker(at) {
      st.mode = "insert"; st.at = at; st.flow = null; st.sel = null;
      frame.hidden = true; frame.removeAttribute("src");
      nameEl.textContent = "Add a figure";
      nameEl.removeAttribute("href");
      show();
      render();
      pick.hidden = false;
      const list = $("fp-flows");
      list.replaceChildren(el("li", { className: "muted", textContent: "Loading flows…" }));
      try {
        const flows = await (await fetch("/api/flows")).json();
        list.replaceChildren(...flows.map((f) => {
          const b = el("button", { type: "button" }, f.name,
            el("small", { textContent: f.nodes === 1 ? "1 node" : `${f.nodes} nodes` }));
          b.addEventListener("click", () => { loadFlow(f.id, null, f.name); render(); });
          return el("li", {}, b);
        }));
        if (!flows.length) list.replaceChildren(el("li", { className: "muted", textContent: "No flows yet. Start one:" }));
      } catch { list.replaceChildren(el("li", { className: "muted", textContent: "Could not list flows." })); }
      pick.querySelector("input").focus();
    }

    $("fp-new").addEventListener("submit", async (e) => {
      e.preventDefault();
      const name = e.target.name.value;
      const res = await fetch("/flows", { method: "POST", headers: { Accept: "application/json" }, body: new URLSearchParams({ name }) });
      if (!res.ok) { alert("Could not make the flow."); return; }
      const f = await res.json();
      e.target.reset();
      loadFlow(f.id, null, f.name);
      render();
    });

    addEventListener("message", (e) => {
      if (e.origin !== location.origin || !e.data || e.source !== frame.contentWindow) return;
      const m = e.data;
      if (m.type === "kenryu:select") { st.sel = m; render(); }
      if (m.type === "kenryu:flushed") { const r = waiting.get(m.id); waiting.delete(m.id); if (r) r(); }
      if (m.type === "kenryu:saved") {
        // The flow changed: figures that follow it are redrawn once the
        // edits settle, and a pinned figure's caption may now warn.
        clearTimeout(redrawTimer);
        redrawTimer = setTimeout(() => { ed.recheckFigures(); loadStatus(); }, 1200);
      }
    });

    $("fp-close").addEventListener("click", close);
    document.addEventListener("keydown", (e) => {
      if (e.key === "Escape" && !panel.hidden && !document.querySelector(".cm-tooltip-autocomplete")) close();
    });

    // Drag the left edge to resize; the width is remembered.
    const grip = $("fp-resize");
    grip.addEventListener("pointerdown", (e) => {
      e.preventDefault();
      grip.setPointerCapture(e.pointerId);
      grip.classList.add("dragging");
      root.classList.add("fp-dragging");
      const move = (ev) => {
        const w = Math.min(Math.max(innerWidth - ev.clientX, 360), innerWidth - 320);
        root.style.setProperty("--fp-w", w + "px");
      };
      const up = () => {
        grip.removeEventListener("pointermove", move);
        grip.classList.remove("dragging");
        root.classList.remove("fp-dragging");
        try { localStorage.setItem("kenrei-flow-width", getComputedStyle(root).getPropertyValue("--fp-w").trim()); } catch {}
      };
      grip.addEventListener("pointermove", move);
      grip.addEventListener("pointerup", up, { once: true });
    });

    return { openFigure, openPicker, close };
  })();
})();
