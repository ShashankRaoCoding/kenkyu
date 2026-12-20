// buildHTML packs a deck into one .html file that presents offline in any
// browser, animations included: the engine and the player are inlined, the
// citations are already formatted, and every picture becomes a data URL.
//
// The file needs nothing from kenkyu, so it can be emailed, put on a USB
// stick for a conference laptop, or opened years later.

const esc = s => String(s).replace(/[&<>"]/g, c => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;" }[c]));

// One classic script from the ES modules: imports and export keywords go,
// since everything ends up in the same scope.
function inline(src) {
  return src
    .replace(/^import[^;]*;\s*$/gm, "")
    .replace(/^export\s*\{[^}]*\};?\s*$/gm, "")
    .replace(/^export\s+(?=(const|let|function|class|async)\b)/gm, "");
}

// JSON inside a <script> element must not contain "</script" or "<!--".
const scriptJSON = v => JSON.stringify(v).replace(/</g, "\\u003c");

async function dataURL(src) {
  const res = await fetch(src);
  if (!res.ok) throw new Error(`${src}: ${res.status}`);
  const blob = await res.blob();
  return new Promise((ok, fail) => {
    const r = new FileReader();
    r.onload = () => ok(r.result);
    r.onerror = () => fail(r.error);
    r.readAsDataURL(blob);
  });
}

export async function buildHTML({ title, scene, groups, rendered }) {
  const [engine, player] = await Promise.all(["/static/deck/engine.js", "/static/deck/player.js"].map(async u => {
    const r = await fetch(u);
    if (!r.ok) throw new Error("could not read " + u);
    return inline(await r.text());
  }));
  const pictures = {};
  const srcs = new Set();
  for (const s of scene.slides) for (const o of s.objects) if (o.src) srcs.add(o.src);
  const failed = [];
  await Promise.all([...srcs].map(async src => {
    try { pictures[src] = await dataURL(src); } catch { failed.push(src); }
  }));
  if (failed.length) throw new Error(`could not read ${failed.length} picture${failed.length > 1 ? "s" : ""} (${failed[0]})`);

  const data = { title, scene, groups, rendered, pictures };
  return `<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<meta name="generator" content="kenkyu">
<title>${esc(title)}</title>
<style>
  html, body { margin: 0; height: 100%; background: #000; overflow: hidden; }
  main { position: fixed; inset: 0; display: grid; place-items: center; }
  canvas { display: block; cursor: pointer; }
  #bar { position: fixed; left: 0; right: 0; bottom: 0; display: flex; gap: 1.5rem; padding: .5rem 1rem;
    font: 13px system-ui, sans-serif; color: #ddd; background: rgba(0,0,0,.55); opacity: 0; transition: opacity .3s; }
  #bar.shown { opacity: 1; }
  #bar span:last-child { margin-left: auto; color: #999; }
</style>
</head>
<body>
<main><canvas id="c" aria-label="Slide"></canvas></main>
<div id="bar"><span id="count"></span><span>→ / Space / click: next · ← back · F full screen · N notes</span></div>
<script type="application/json" id="deck">${scriptJSON(data)}</script>
<script>
${engine}
${player}
(async () => {
  const d = JSON.parse(document.getElementById("deck").textContent);
  const scene = normalize(d.scene);
  let p = null, notes = null;
  const r = new Renderer(scene, {
    image: src => Object.assign(new Image(), { src: d.pictures[src] || src }),
    onLoad: () => p && p.draw(),
  });
  r.setCites(d.groups, d.rendered);
  await r.ready();
  p = new Player(document.getElementById("c"), r, {
    onChange: pl => { document.getElementById("count").textContent = pl.stepLabel; notes && notes(pl); },
  });
  p.bind();
  p.jump(0);
  addEventListener("keydown", e => { if (e.key === "n" || e.key === "N") notes = notesWindow(p); });
  const bar = document.getElementById("bar");
  let hide;
  addEventListener("mousemove", () => { bar.classList.add("shown"); clearTimeout(hide); hide = setTimeout(() => bar.classList.remove("shown"), 2500); });
})();
</script>
</body>
</html>
`;
}
