// Player: steps through a deck's keyframes the way a speaker does. A click
// (or → or Space) plays the transition into the next keyframe; ← jumps back
// with no animation. Slides set to advance on a timer move on by themselves.
//
// The presenter page and the exported .html file both use it; the exported
// file inlines this file and engine.js, so it imports nothing but the engine.

import { W, H, keyframes, transition, stepsOf } from "./engine.js";

export class Player {
  // canvas: where to draw; renderer: an engine Renderer for the scene.
  // onChange(player) is called whenever the current keyframe changes.
  constructor(canvas, renderer, { onChange } = {}) {
    this.canvas = canvas;
    this.ctx = canvas.getContext("2d");
    this.r = renderer;
    this.onChange = onChange || (() => {});
    this.kfs = keyframes(renderer.scene);
    this.i = 0;          // current keyframe
    this.anim = null;    // {from, to, start, dur}
    this.timer = null;
    this.r.measureAll();
    this.resize();
  }

  // The canvas keeps the deck's 16:9 shape and draws at the screen's pixel
  // density, so text stays sharp full screen.
  resize() {
    const box = this.canvas.parentElement.getBoundingClientRect();
    const k = Math.min(box.width / W, box.height / H) || 1;
    const dpr = window.devicePixelRatio || 1;
    this.canvas.style.width = W * k + "px";
    this.canvas.style.height = H * k + "px";
    this.canvas.width = Math.round(W * k * dpr);
    this.canvas.height = Math.round(H * k * dpr);
    this.scale = k * dpr;
    this.draw();
  }

  get kf() { return this.kfs[this.i]; }
  get slideIndex() { return this.kf.si; }
  get slideCount() { return this.r.scene.slides.length; }
  get stepLabel() {
    const kf = this.kf, k = stepsOf(kf.slide);
    return `${kf.si + 1} / ${this.slideCount}` + (k ? ` · step ${kf.step + 1} of ${k + 1}` : "");
  }

  draw(frame) {
    const f = frame || { objects: this.kf.objects, camera: this.kf.camera };
    this.r.drawFrame(this.ctx, f, { scale: this.scale });
  }

  // Jump to the first keyframe of slide si (or a keyframe index), no animation.
  goSlide(si) {
    const i = this.kfs.findIndex(kf => kf.si === si);
    this.jump(i < 0 ? 0 : i);
  }
  jump(i) {
    this.stop();
    this.i = Math.max(0, Math.min(this.kfs.length - 1, i));
    this.draw();
    this.changed();
  }

  next() {
    if (this.anim) { this.finish(); return; }        // a second click skips the animation
    if (this.i >= this.kfs.length - 1) return;
    this.play(this.i, this.i + 1);
  }
  prev() {
    if (this.anim) { this.stop(); this.draw(); this.changed(); return; }
    this.jump(this.i - 1);
  }

  play(from, to) {
    this.stop();
    const dur = Math.max(0.01, this.kfs[from].next) * 1000;
    this.anim = { from, to, start: performance.now(), dur };
    const tick = now => {
      if (!this.anim) return;
      const t = Math.min(1, (now - this.anim.start) / this.anim.dur);
      this.draw(transition(this.kfs[this.anim.from], this.kfs[this.anim.to], t, this.r.theme.palette));
      if (t < 1) this.raf = requestAnimationFrame(tick);
      else this.finish();
    };
    this.raf = requestAnimationFrame(tick);
  }
  finish() {
    if (!this.anim) return;
    this.i = this.anim.to;
    this.anim = null;
    cancelAnimationFrame(this.raf);
    this.draw();
    this.changed();
  }
  stop() {
    this.anim = null;
    cancelAnimationFrame(this.raf);
    clearTimeout(this.timer);
  }

  changed() {
    clearTimeout(this.timer);
    const kf = this.kf;
    // Timer slides move on after their hold; only the last step of a slide
    // waits for the slide's own setting, build steps always wait for a click
    // unless the slide is on a timer.
    if (kf.advance === "auto" && this.i < this.kfs.length - 1) {
      this.timer = setTimeout(() => this.next(), Math.max(0, kf.hold) * 1000);
    }
    this.onChange(this);
  }

  // Wire keys, clicks and resizing to the player. Returns a function that
  // unwires them.
  bind(target = window) {
    const key = e => {
      if (e.target.closest?.("input, textarea, select")) return;
      const k = e.key;
      if (k === "ArrowRight" || k === "ArrowDown" || k === " " || k === "PageDown" || k === "Enter") { e.preventDefault(); this.next(); }
      else if (k === "ArrowLeft" || k === "ArrowUp" || k === "PageUp" || k === "Backspace") { e.preventDefault(); this.prev(); }
      else if (k === "Home") this.jump(0);
      else if (k === "End") this.jump(this.kfs.length - 1);
      else if (k === "f" || k === "F") {
        if (document.fullscreenElement) document.exitFullscreen();
        else document.documentElement.requestFullscreen?.();
      }
    };
    const click = e => { if (e.button === 0) this.next(); };
    const ctx = e => { e.preventDefault(); this.prev(); };
    const rs = () => this.resize();
    target.addEventListener("keydown", key);
    this.canvas.addEventListener("click", click);
    this.canvas.addEventListener("contextmenu", ctx);
    window.addEventListener("resize", rs);
    return () => {
      target.removeEventListener("keydown", key);
      this.canvas.removeEventListener("click", click);
      this.canvas.removeEventListener("contextmenu", ctx);
      window.removeEventListener("resize", rs);
    };
  }
}

// notesWindow opens (or reuses) a small window showing the current slide's
// speaker notes, the next slide's number and a clock.
export function notesWindow(player) {
  const w = window.open("", "kenrei-notes", "width=520,height=420");
  if (!w) return null;
  w.document.title = "Speaker notes";
  w.document.body.innerHTML = `<style>
    body{font:18px/1.5 system-ui,sans-serif;margin:0;padding:18px;background:#1c1a17;color:#e6e0d4}
    h1{font-size:14px;font-weight:600;color:#9b9487;margin:0 0 8px;display:flex;justify-content:space-between}
    #n{white-space:pre-wrap} #n:empty::before{content:"No notes for this slide.";color:#9b9487}
  </style><h1><span id="c"></span><span id="t"></span></h1><div id="n"></div>`;
  const started = Date.now();
  const tick = () => {
    if (w.closed) return;
    const s = Math.floor((Date.now() - started) / 1000);
    w.document.getElementById("t").textContent = `${Math.floor(s / 60)}:${String(s % 60).padStart(2, "0")}`;
    setTimeout(tick, 1000);
  };
  tick();
  const update = p => {
    if (w.closed) return;
    w.document.getElementById("c").textContent = p.stepLabel;
    w.document.getElementById("n").textContent = p.kf.slide.notes || "";
  };
  update(player);
  return update;
}
