// Small helpers shared by the deck editor and the presenter page.

// readBoot reads the deck the server put in the page. html/template may
// encode it once more as a string, so a string is parsed again.
export function readBoot() {
  const el = document.getElementById("deck-boot");
  let v = JSON.parse(el.textContent);
  if (typeof v === "string") v = JSON.parse(v);
  return v;
}

// fetchCites formats citation groups with the server's reference styles.
// Answers cite.Rendered, or null when the server cannot be reached.
export async function fetchCites(style, groups) {
  if (!groups.length) return { style: { key: style }, inText: [], refs: {}, order: [], missing: [] };
  try {
    const r = await fetch("/api/cite", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ style, groups }),
    });
    return r.ok ? await r.json() : null;
  } catch {
    return null;
  }
}

// cleanScene is the scene as it is saved: without the layouts and sizes
// the renderer caches on objects (keys starting with "_").
export function cleanScene(scene) {
  return JSON.parse(JSON.stringify(scene, (k, v) => (k.startsWith("_") ? undefined : v)));
}
