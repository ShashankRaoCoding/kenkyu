// Tests of the deck console, run by TestDeckConsole (ui/console_test.go) or
// by hand: node --test ui/testdata/console_test.mjs
import test from "node:test";
import assert from "node:assert/strict";
import { Interpreter, repr, incomplete } from "../static/deck/dsl.js";
import { Deck, report } from "../static/deck/console.js";
import { normalize, between } from "../static/deck/engine.js";

const value = src => { const v = new Interpreter().run(src); return v === undefined ? undefined : repr(v); };
const error = (src, re) => assert.throws(() => new Interpreter({}, { seconds: 0.2 }).run(src), e => re.test(String(e)) || assert.fail(String(e)));
const deck = () => {
  const scene = normalize({ slides: [{ objects: [{ id: "title", type: "textbox", text: "Hi", size: 40, w: 300 }] }] });
  return { scene, d: new Deck(scene) };
};
const plain = scene => JSON.stringify(scene);

test("Python's answers", () => {
  for (const [src, want] of [
    ["1 + 2 * 3 ** 2", "19"], ["-2 ** 2", "-4"], ["-7 // 2, -7 % 3", "(-4, 2)"], ["round(2.5), round(3.5)", "(2, 4)"],
    ["1 < 2 < 3, not 1, 3 in [1, 3]", "(True, False, True)"],
    ["[x * y for x in range(3) for y in range(3) if x != y]", "[0, 0, 0, 2, 0, 2]"],
    ["{i: str(i) for i in range(2)}", "{0: '0', 1: '1'}"],
    ["a, (b, c) = 1, (2, 3)\na + b + c", "6"], ["xs = [3, 1, 2]\nxs[::-1], xs[-1], xs[1:]", "([2, 1, 3], 2, [1, 2])"],
    ["sorted(['b', 'A'], key=lambda s: s.lower())", "['A', 'b']"],
    ["def f(n, k=2):\n    if n < 2:\n        return 1\n    return n * f(n - 1)\nf(5)", "120"],
    ["def f():\n    global t\n    t += 1\nt = 1\nf()\nt", "2"],
    [`f"{3.14159:.2f} {7:03d} {'a'!r} {"b":>3} {{x}} {1234567:,}"`, `"3.14 007 'a'   b {x} 1,234,567"`],
    ["t = 0\nfor i in range(10):\n    if i == 2: continue\n    if i == 5: break\n    t += i\nt", "8"],
    ["from math import pi as p\nmath.floor(p)", "3"], ["d = {(1, 2): 3}\nd[1, 2]", "3"],
    ["a = []\na.append(a)\nlen(a)", "1"],
  ]) assert.equal(value(src), want, src);
});

test("errors name the line and never reach JavaScript", () => {
  error("x = 1\ny = 1 / 0", /^line 2: ZeroDivisionError/);
  error("for i in range(3) print(i)", /SyntaxError: expected ':'/);
  error("if 1:\nx = 1", /IndentationError/);
  error("prnt(1)", /Did you mean 'print'/);
  error("while True: pass", /TimeoutError/);
  error("a = [1]\nwhile True: a = a + a", /MemoryError/);
  error("def f(): return f()\nf()", /RecursionError/);
  error("t = 0\ndef f():\n    t += 1\nf()", /UnboundLocalError/);
  error("import numpy", /only math and random/);
  for (const s of ["''.constructor", "[].__proto__", "math.constructor", "constructor", "(lambda: 1).call", "{}.toString", "window", "globalThis"]) error(s, /AttributeError|NameError/);
});

test("Enter waits for the rest of a block", () => {
  for (const s of ["for i in x:", "box(1,", "def f():  # note"]) assert.ok(incomplete(s), s);
  for (const s of ["box(1)", "for i in x: box(i)", "x[1:]", "for i in x:\n    y"]) assert.ok(!incomplete(s), s);
});

test("loops draw ordinary objects, and no code is kept", () => {
  const { scene, d } = deck();
  const { run } = d.execute("for i in range(100):\n    for x in range(100):\n        box(i, x)", 0);
  assert.equal(scene.slides[0].objects.length, 10001);
  const { id, type, x, y } = scene.slides[0].objects[1];
  assert.deepEqual({ id, type, x, y }, { id: "box1", type: "box", x: 0, y: 720 });
  assert.equal(report(run), "10,000 objects on slide 1");
  assert.ok(!plain(scene).includes("range"));
});

test("a failing program leaves the deck as it was", () => {
  const { scene, d } = deck(), was = plain(scene);
  assert.throws(() => d.execute(`get("title").x = 5\nbox(1, 1, id="title")\ncopy_slide()\nbox(1, 1)\nbox(1 / 0)`, 0), /division by zero/);
  assert.equal(plain(scene), was);
});

test("undo takes back the run and keeps edits made by hand", () => {
  const { scene, d } = deck();
  const { run } = d.execute(`get("title").rot = 9\nbox(1, 1)\nnew_slide()\nbox(2, 2)`, 0);
  scene.slides[0].objects.push({ id: "hand", type: "box" });
  run.undo();
  assert.equal(scene.slides.length, 1);
  assert.deepEqual(scene.slides[0].objects.map(o => o.id), ["title", "hand"]);
  assert.equal(scene.slides[0].objects[0].rot, 0);
});

test("undo removes a copied slide whose objects were replaced", () => {
  const { scene, d } = deck(), was = plain(scene);
  d.execute(`copy_slide()\nbox(1, 1, id="title")`, 0).run.undo();
  assert.equal(plain(scene), was);
});

test("the same id on the next slide morphs", () => {
  const { scene, d } = deck();
  d.execute(`box(100, 100, id="a")\ncopy_slide()\nbox(300, 100, id="a")`, 0);
  const mid = between(scene.slides[0].objects, scene.slides[1].objects, 0.5).filter(o => o.id === "a");
  assert.equal(mid.length, 1);
  assert.equal(mid[0].x, 200);
});

test("objects are checked before they reach the slide", () => {
  const { d } = deck();
  const bad = (src, re) => assert.throws(() => d.execute(src, 0), e => re.test(String(e)) || assert.fail(String(e)));
  bad("box(1, 1, fill='acent')", /Did you mean 'accent'/);
  bad("box(1, 1, opacty=1)", /Did you mean 'opacity'/);
  bad("box('a', 1)", /x must be a number/);
  bad("box(math.inf, 1)", /finite/);
  bad("box(1, 1, step=1.5)", /whole number/);
  bad("for i in range(2): box(i, 1, id='b')", /used twice/);
  bad("b = box(1, 1)\nb.nope = 1", /has no 'nope'/);
  bad("for i in range(20001): box(i, 1)", /20,000 objects/);
});

test("variables stay between runs", () => {
  const { scene, d } = deck();
  d.execute("b = box(1, 1)", 0);
  d.execute("b.x += 9", 0);
  assert.equal(scene.slides[0].objects[1].x, 10);
});

test("lines run between their two points", () => {
  const { scene, d } = deck();
  d.execute("arrow(500, 400, 100, 100)", 0);
  const o = scene.slides[0].objects[1];
  const ends = o.points.map(p => [o.x + p[0] * o.w, o.y + p[1] * o.h]);
  assert.deepEqual(ends, [[500, 320], [100, 620]]);           // the scene counts down
});

test("y counts up from the bottom of the slide", () => {
  const { scene, d } = deck();
  const { value } = d.execute("b = box(10, 20)\nb.y += 5\nb.y", 0);
  assert.equal(value, 25);
  assert.equal(scene.slides[0].objects[1].y, 695);
});
