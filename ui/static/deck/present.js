// The presenter page: the deck full screen, stepped through with the keys
// or the mouse. ?slide=3 starts on the third slide.

import { normalize, newScene, Renderer, citationGroups } from "./engine.js";
import { Player, notesWindow } from "./player.js";
import { readBoot, fetchCites } from "./common.js";

const boot = readBoot();
const scene = normalize(boot.scene || newScene());
const renderer = new Renderer(scene, { onLoad: () => player?.draw() });
const groups = citationGroups(scene);
const warn = document.getElementById("pr-warn");
const count = document.getElementById("pr-count");
let player = null, notes = null;

const rendered = await fetchCites(boot.style, groups);
renderer.setCites(groups, rendered);
await renderer.ready();

const problems = [];
if (rendered?.missing?.length) problems.push(`Not in the library: ${rendered.missing.join(", ")}`);
for (const e of renderer.images.values()) if (e.failed) { problems.push("A picture could not be loaded"); break; }
if (!rendered && groups.length) problems.push("Citations could not be formatted");
warn.textContent = problems.join(" · ");

player = new Player(document.getElementById("pr-canvas"), renderer, {
  onChange: p => {
    count.textContent = p.stepLabel;
    notes?.(p);
    try { localStorage.setItem("kenrei-deck-" + boot.id + "-slide", String(p.slideIndex)); } catch {}
  },
});
player.bind();
const start = parseInt(new URLSearchParams(location.search).get("slide") || "1", 10) - 1;
player.goSlide(Math.max(0, Math.min(scene.slides.length - 1, start || 0)));

window.addEventListener("keydown", e => {
  if (e.key === "n" || e.key === "N") notes = notesWindow(player);
});

// The bar fades away while presenting and comes back when the mouse moves.
const bar = document.getElementById("pr-bar");
let hide;
const show = () => { bar.classList.add("shown"); clearTimeout(hide); hide = setTimeout(() => bar.classList.remove("shown"), 2500); };
window.addEventListener("mousemove", show);
show();
