// The Write page: autosave, live suggestions, citation pills and the
// reference list. The editor itself is static/editor.js (source: ui/editor).
(() => {
  const data = JSON.parse(document.getElementById("doc-data").textContent);
  const papers = new Map(); // citekey -> paper
  const $ = (id) => document.getElementById(id);
  const titleEl = $("doc-title"), stateEl = $("save-state"), sugEl = $("suggestions");
  const K = window.KenkyuEditor;

  // ---------- saving ----------
  let dirty = false, saveTimer = null, saving = false;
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
    } catch (e) {
      dirty = true;
      stateEl.textContent = "Not saved: is kenkyu still running?";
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
    document.title = t + " · kenkyu";
    const crumb = document.querySelector("[data-crumb-title]");
    if (crumb) crumb.textContent = t;
    const link = document.querySelector(`.sb-docs a[href="/write/${data.id}"]`);
    if (link) link.lastChild.textContent = t;
    scheduleSave();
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
  let sugSeq = 0;
  async function suggest(sentence) {
    const seq = ++sugSeq;
    const body = new URLSearchParams({ q: sentence });
    try {
      const res = await fetch("/write/suggest", { method: "POST", body });
      const html = await res.text();
      if (seq === sugSeq) sugEl.innerHTML = html;
    } catch { /* kenkyu stopped; the save indicator says so */ }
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
})();
