// One-click copy for citekeys: any element with data-copy="..." copies it.
document.addEventListener("click", async (ev) => {
  const btn = ev.target.closest("[data-copy]");
  if (!btn) return;
  const text = btn.dataset.copy;
  try {
    await navigator.clipboard.writeText(text);
  } catch {
    const ta = Object.assign(document.createElement("textarea"), { value: text });
    document.body.append(ta);
    ta.select();
    document.execCommand("copy");
    ta.remove();
  }
  const label = btn.textContent;
  btn.textContent = "copied";
  btn.classList.add("copied");
  setTimeout(() => { btn.textContent = label; btn.classList.remove("copied"); }, 900);
});


// The "+ kenrei" bookmarklet link is meant to be dragged to the bookmarks
// bar; clicking it on kenrei's own page would do nothing useful.
document.addEventListener("click", (ev) => {
  const a = ev.target.closest("[data-bookmarklet]");
  if (!a) return;
  ev.preventDefault();
  const hint = a.parentElement.querySelector("[data-bookmarklet-hint]");
  if (hint) hint.hidden = false;
});

// ---------- remembered settings ----------
const store = {
  // "kenkyu-" keys are from before the rename to kenrei, read until they're next saved.
  get: (k) => { try { return localStorage.getItem("kenrei-" + k) ?? localStorage.getItem("kenkyu-" + k); } catch { return null; } },
  set: (k, v) => { try { v == null ? localStorage.removeItem("kenrei-" + k) : localStorage.setItem("kenrei-" + k, v); } catch {} },
};
const root = document.documentElement;

// ---------- sidebar and suggestions panel ----------
// Wide screens: the sidebar sits beside the page and hiding it is
// remembered. Narrow screens: it slides over the page and closes again.
const narrow = matchMedia("(max-width: 800px)");
function toggleSidebar() {
  if (narrow.matches) { root.classList.toggle("sidebar-open"); return; }
  const closed = root.classList.toggle("sidebar-closed");
  store.set("sidebar", closed ? "closed" : null);
}
function togglePanel() {
  const closed = root.classList.toggle("panel-closed");
  store.set("panel", closed ? "closed" : null);
}
document.addEventListener("click", (ev) => {
  if (ev.target.closest("[data-toggle-sidebar]")) toggleSidebar();
  else if (ev.target.closest("[data-toggle-panel]")) togglePanel();
  else if (narrow.matches && ev.target.closest(".sidebar a")) root.classList.remove("sidebar-open");
});

// ---------- theme: system → light → dark ----------
const THEMES = [[null, "Theme: system"], ["light", "Theme: light"], ["dark", "Theme: dark"]];
function showTheme() {
  const t = root.dataset.theme || null;
  const label = (THEMES.find(([v]) => v === t) || THEMES[0])[1];
  document.querySelectorAll("[data-theme-toggle]").forEach((b) => (b.textContent = label));
}
document.addEventListener("click", (ev) => {
  if (!ev.target.closest("[data-theme-toggle]")) return;
  const i = THEMES.findIndex(([v]) => v === (root.dataset.theme || null));
  const next = THEMES[(i + 1) % THEMES.length][0];
  if (next) root.dataset.theme = next; else delete root.dataset.theme;
  store.set("theme", next);
  showTheme();
});
showTheme();
document.addEventListener("htmx:afterSwap", showTheme);

// ---------- quick switcher (Ctrl/Cmd+K) ----------
const switcher = (() => {
  const box = () => document.getElementById("switcher");
  const input = () => document.getElementById("switcher-input");
  const list = () => document.getElementById("switcher-list");
  let items = [], shown = [], sel = 0, loaded = 0;
  const KIND = { doc: "Document", paper: "Paper", claim: "Claim", action: "" };

  async function load() {
    if (Date.now() - loaded < 5000) return;
    try {
      items = await (await fetch("/api/switcher")).json();
      loaded = Date.now();
    } catch { /* keep the last list */ }
  }

  // Every word must appear; earlier and word-start matches rank higher.
  function score(it, words) {
    const hay = (it.title + " " + (it.sub || "")).toLowerCase();
    let s = 0;
    for (const w of words) {
      const i = hay.indexOf(w);
      if (i < 0) return -1;
      s += i === 0 ? 3 : /\W/.test(hay[i - 1]) ? 2 : 1;
    }
    return s + (it.kind === "doc" || it.kind === "deck" ? 1.5 : it.kind === "paper" ? 1 : 0);
  }

  function actions(q) {
    if (!q) return [
      { kind: "action", title: "New document", run: () => newDoc("") },
      { kind: "action", title: "New deck", run: () => newDoc("", "/decks") },
      { kind: "action", title: "Add a paper", url: "/papers/new" },
      { kind: "action", title: "Add a claim", url: "/claims/new" },
    ];
    const enc = encodeURIComponent(q);
    const out = [{ kind: "action", title: `Search claims for “${q}”`, url: "/?q=" + enc }];
    if (/^(10\.\d{4,}\/|https?:\/\/|doi:|pmid:|arxiv:)/i.test(q)) out.push({ kind: "action", title: "Add the paper at this link", url: "/papers/new?link=" + enc });
    out.push({ kind: "action", title: `New document “${q}”`, run: () => newDoc(q) });
    out.push({ kind: "action", title: `New deck “${q}”`, run: () => newDoc(q, "/decks") });
    const docMatch = location.pathname.match(/^\/write\/(\d+)$/);
    if (docMatch) out.push({ kind: "action", title: "Make slides from this draft", run: () => newDoc("", "/decks", docMatch[1]) });
    out.push({ kind: "action", title: "Add this as a claim", url: "/claims/new?text=" + enc });
    return out;
  }

  function newDoc(title, action = "/write", from = "") {
    const f = Object.assign(document.createElement("form"), { method: "post", action });
    if (from) f.append(Object.assign(document.createElement("input"), { type: "hidden", name: "from", value: from }));
    f.setAttribute("hx-boost", "false");
    f.append(Object.assign(document.createElement("input"), { type: "hidden", name: "title", value: title }));
    document.body.append(f);
    f.submit();
  }

  function render() {
    const q = input().value.trim();
    const words = q.toLowerCase().split(/\s+/).filter(Boolean);
    let found = items;
    if (words.length) {
      found = items.map((it) => [score(it, words), it]).filter(([s]) => s >= 0)
        .sort((a, b) => b[0] - a[0]).map(([, it]) => it);
    } else {
      found = items.filter((it) => it.kind === "doc" || it.kind === "deck");
    }
    const acts = actions(q);
    shown = words.length ? [...found.slice(0, 40), ...acts] : [...found.slice(0, 12), ...acts];
    sel = Math.min(sel, Math.max(shown.length - 1, 0));
    list().replaceChildren(...shown.map((it, i) => {
      const li = document.createElement("li");
      li.setAttribute("role", "option");
      li.id = "sw-" + i;
      li.className = "sw-item" + (i === sel ? " active" : "") + (it.kind === "action" ? " sw-action" : "");
      li.setAttribute("aria-selected", i === sel);
      const main = Object.assign(document.createElement("span"), { className: "sw-title", textContent: it.title });
      li.append(main);
      if (it.sub || KIND[it.kind]) li.append(Object.assign(document.createElement("span"), { className: "sw-sub", textContent: [it.sub, KIND[it.kind]].filter(Boolean).join(" · ") }));
      li.addEventListener("mousemove", () => { if (sel !== i) { sel = i; mark(); } });
      li.addEventListener("click", () => go(i));
      return li;
    }));
    input().setAttribute("aria-activedescendant", "sw-" + sel);
  }
  function mark() {
    list().querySelectorAll(".sw-item").forEach((li, i) => {
      li.classList.toggle("active", i === sel);
      li.setAttribute("aria-selected", i === sel);
    });
    input().setAttribute("aria-activedescendant", "sw-" + sel);
    const a = list().children[sel];
    if (a) a.scrollIntoView({ block: "nearest" });
  }
  function go(i) {
    const it = shown[i];
    if (!it) return;
    close();
    if (it.run) it.run(); else location.href = it.url;
  }
  async function open() {
    const b = box();
    if (!b) return;
    b.hidden = false;
    input().value = "";
    sel = 0;
    render();
    input().focus();
    await load();
    if (!b.hidden) render();
  }
  function close() {
    const b = box();
    if (b) b.hidden = true;
  }
  document.addEventListener("input", (ev) => { if (ev.target.id === "switcher-input") { sel = 0; render(); } });
  document.addEventListener("keydown", (ev) => {
    const k = ev.key.toLowerCase();
    if ((ev.ctrlKey || ev.metaKey) && (k === "k" || k === "o" || k === "p") && !ev.shiftKey && !ev.altKey) {
      ev.preventDefault();
      box() && !box().hidden ? close() : open();
      return;
    }
    if ((ev.ctrlKey || ev.metaKey) && ev.key === "\\") { ev.preventDefault(); toggleSidebar(); return; }
    if (!box() || box().hidden) return;
    if (ev.key === "Escape") { ev.preventDefault(); close(); }
    else if (ev.key === "ArrowDown") { ev.preventDefault(); sel = (sel + 1) % Math.max(shown.length, 1); mark(); }
    else if (ev.key === "ArrowUp") { ev.preventDefault(); sel = (sel - 1 + shown.length) % Math.max(shown.length, 1); mark(); }
    else if (ev.key === "Enter") { ev.preventDefault(); go(sel); }
  });
  document.addEventListener("click", (ev) => {
    if (ev.target.closest("[data-open-switcher]")) { open(); return; }
    if (ev.target.id === "switcher") close(); // the dimmed backdrop
  });
  return { open, close };
})();
