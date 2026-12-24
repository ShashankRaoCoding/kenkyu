// The deck console's language: a small Python, read and run in the browser.
//
// run() parses a program and walks its tree. It never becomes JavaScript, and
// a program can only reach the names it is given, so it cannot touch the page,
// the library or the network. console.js supplies the names that draw.
//
// What is here: numbers, strings, f-strings, lists, tuples, dicts, slices,
// comprehensions, lambda, if / for / while / def, unpacking, keyword
// arguments, the usual built-in functions, math and random. What is not:
// classes, exceptions, with, generators, sets and imports of anything else.
// Numbers are JavaScript's, so 4 / 2 prints 2, not 2.0.
//
// No imports and no DOM: it runs under Node as it is (ui/dsl_test.go).

export class DslError extends Error {
  constructor(kind, message, line) { super(message); this.kind = kind; this.line = line; }
  toString() { return (this.line ? `line ${this.line}: ` : "") + `${this.kind}: ${this.message}`; }
}
const fail = (kind, msg, line) => { throw new DslError(kind, msg, line); };

const MAX_ITEMS = 1e6, MAX_DEPTH = 200, MAX_REPR = 20000;

// ---------- reading ----------

const KEYWORDS = new Set("and or not in is if elif else for while break continue pass def return lambda None True False global import from as".split(" "));
const MISSING = new Set("class try except finally raise with yield async await del assert nonlocal".split(" "));
const OPS = ["**=", "//=", "**", "//", "==", "!=", "<=", ">=", "+=", "-=", "*=", "/=", "%=", "->", ":=",
  "+", "-", "*", "/", "%", "<", ">", "=", "(", ")", "[", "]", "{", "}", ",", ":", ".", ";"];
const ESCAPES = { n: "\n", t: "\t", r: "\r", "\\": "\\", "'": "'", '"': '"', "0": "\0", "\n": "" };

function tokenize(src, line = 1) {
  const out = [], indents = [0];
  let i = 0, depth = 0, fresh = true;
  src = src.replace(/\r\n?/g, "\n");
  const push = (t, v) => out.push({ t, v, line });
  while (i < src.length) {
    if (fresh && !depth) {
      let col = 0;
      while (src[i] === " " || src[i] === "\t") { col += src[i] === "\t" ? 8 - (col % 8) : 1; i++; }
      if (src[i] === "#") while (i < src.length && src[i] !== "\n") i++;
      if (i >= src.length) break;
      if (src[i] === "\n") { i++; line++; continue; }
      if (col > indents.at(-1)) { indents.push(col); push("indent"); }
      while (col < indents.at(-1)) { indents.pop(); push("dedent"); }
      if (col !== indents.at(-1)) fail("IndentationError", "this line does not line up with any block above it", line);
      fresh = false;
    }
    const c = src[i];
    if (c === "\n") { if (!depth) { push("newline"); fresh = true; } i++; line++; continue; }
    if (c === " " || c === "\t" || c === "\f") { i++; continue; }
    if (c === "#") { while (i < src.length && src[i] !== "\n") i++; continue; }
    if (c === "\\" && src[i + 1] === "\n") { i += 2; line++; continue; }
    const rest = src.slice(i, i + 64);
    const str = /^([fFrRbBuU]{0,2})("""|'''|"|')/.exec(rest);
    if (str) {
      const prefix = str[1].toLowerCase(), q = str[2], start = line;
      if (prefix.includes("b")) fail("SyntaxError", "byte strings are not available here", line);
      let j = i + str[0].length, raw = "", braces = 0;
      for (;;) {
        if (j >= src.length || (q.length === 1 && src[j] === "\n")) fail("SyntaxError", "this string is never closed", start);
        // Inside an f-string's braces the same quotes may be used again.
        if (prefix.includes("f")) {
          if (!braces && src.startsWith("{{", j)) { raw += "{{"; j += 2; continue; }
          if (src[j] === "{") braces++;
          else if (src[j] === "}" && braces) braces--;
          else if (braces && (src[j] === "'" || src[j] === '"')) {
            const shut = src.indexOf(src[j], j + 1), inner = shut < 0 ? "\n" : src.slice(j, shut + 1);
            if (!inner.includes("\n")) { raw += inner; j = shut + 1; continue; }
          }
        }
        if (src.startsWith(q, j)) break;
        if (src[j] === "\\") { raw += src[j] + (src[j + 1] ?? ""); if (src[j + 1] === "\n") line++; j += 2; continue; }
        if (src[j] === "\n") line++;
        raw += src[j++];
      }
      i = j + q.length;
      const isRaw = prefix.includes("r");
      if (prefix.includes("f")) out.push({ t: "fstr", v: raw, raw: isRaw, line: start });
      else out.push({ t: "str", v: isRaw ? raw : unescape(raw), line: start });
      continue;
    }
    const num = /^(0[xX][0-9a-fA-F_]+|0[bB][01_]+|(\d[\d_]*)?\.?\d[\d_]*\.?([eE][+-]?\d+)?)/.exec(src.slice(i, i + 400));
    if (num && /^(\d|\.\d)/.test(rest)) {
      const v = Number(num[0].replace(/_/g, ""));
      if (Number.isNaN(v) || /[A-Za-z_]/.test(src[i + num[0].length] || "")) fail("SyntaxError", "this number is not written correctly", line);
      push("num", v); i += num[0].length; continue;
    }
    const name = /^[\p{L}_][\p{L}\p{N}_]*/u.exec(src.slice(i, i + 400));
    if (name) {
      if (MISSING.has(name[0])) fail("SyntaxError", `'${name[0]}' is not available in the deck console`, line);
      push(KEYWORDS.has(name[0]) ? "kw" : "name", name[0]); i += name[0].length; continue;
    }
    const op = OPS.find(o => src.startsWith(o, i));
    if (!op) fail("SyntaxError", `'${c}' does not belong here`, line);
    if ("([{".includes(op)) depth++;
    if (")]}".includes(op) && --depth < 0) fail("SyntaxError", `'${op}' has no opening bracket`, line);
    push("op", op); i += op.length;
  }
  if (depth) { const e = new DslError("SyntaxError", "a bracket is never closed", line); e.incomplete = true; throw e; }
  if (out.length && out.at(-1).t !== "newline") push("newline");
  while (indents.length > 1) { indents.pop(); push("dedent"); }
  push("end");
  return out;
}
function unescape(s) {
  return s.replace(/\\(x[0-9a-fA-F]{2}|u[0-9a-fA-F]{4}|[\s\S])/g, (m, e) =>
    (e.length > 1 ? String.fromCharCode(parseInt(e.slice(1), 16)) : e in ESCAPES ? ESCAPES[e] : m));
}

class Parser {
  constructor(src, line) { this.k = tokenize(src, line); this.p = 0; this.inDef = 0; this.inLoop = 0; }
  get cur() { return this.k[this.p]; }
  is(v) { const c = this.cur; return (c.t === "op" || c.t === "kw") && c.v === v; }
  eat(v) { if (this.is(v)) { this.p++; return true; } return false; }
  want(v, where) {
    if (!this.eat(v)) this.bad(`expected '${v}'${where ? " " + where : ""}`);
  }
  bad(msg) {
    const c = this.cur;
    const got = c.t === "end" || c.t === "newline" ? "the end of the line" : c.t === "indent" ? "extra indentation" : c.t === "dedent" ? "the end of the block" : `'${c.v}'`;
    fail(c.t === "indent" ? "IndentationError" : "SyntaxError", `${msg}, found ${got}`, c.line);
  }
  name() { if (this.cur.t !== "name") this.bad("expected a name"); return this.k[this.p++].v; }

  program() {
    const body = [];
    while (this.cur.t !== "end") body.push(...this.statement());
    return body;
  }
  block(what) {
    this.want(":", "after " + what);
    if (this.cur.t !== "newline") return this.simpleLine();
    this.p++;
    if (this.cur.t !== "indent") fail("IndentationError", `expected an indented block after ${what}`, this.cur.line);
    this.p++;
    const body = [];
    while (this.cur.t !== "dedent" && this.cur.t !== "end") body.push(...this.statement());
    if (this.cur.t === "dedent") this.p++;
    return body;
  }
  loop(what) { this.inLoop++; const b = this.block(what); this.inLoop--; return b; }
  statement() {
    const line = this.cur.line;
    if (this.eat("if")) return [this.ifRest(line)];
    if (this.eat("while")) {
      const test = this.expr(), body = this.loop("'while'");
      return [{ t: "while", test, body, line }];
    }
    if (this.eat("for")) {
      const target = this.target();
      this.want("in", "after the loop variable");
      const iter = this.exprList(), body = this.loop("'for'");
      return [{ t: "for", target, iter, body, line }];
    }
    if (this.eat("def")) {
      const name = this.name();
      this.want("(");
      const params = this.params(")");
      this.want(")");
      if (this.eat("->")) this.expr();
      const outer = this.inLoop; this.inLoop = 0; this.inDef++;
      const body = this.block("'def'");
      this.inDef--; this.inLoop = outer;
      return [{ t: "def", name, params, body, line }];
    }
    return this.simpleLine();
  }
  ifRest(line) {
    const test = this.expr(), body = this.block("'if'");
    let other = [];
    const at = this.cur.line;
    if (this.eat("elif")) other = [this.ifRest(at)];
    else if (this.eat("else")) other = this.block("'else'");
    return { t: "if", test, body, other, line };
  }
  params(close) {
    const out = [];
    let optional = false;
    while (!this.is(close)) {
      if (this.is("*") || this.is("**")) this.bad("*args and **kwargs are not available in the deck console");
      const name = this.name();
      if (out.some(p => p.name === name)) this.bad(`two parameters are called '${name}'`);
      if (close === ")" && this.eat(":")) this.expr();
      const dflt = this.eat("=") ? this.expr() : null;
      if (optional && !dflt) this.bad(`'${name}' needs a default, because one before it has one`);
      optional ||= !!dflt;
      out.push({ name, dflt });
      if (!this.eat(",")) break;
    }
    return out;
  }
  simpleLine() {
    const out = [];
    do {
      if (this.cur.t === "newline") break;
      out.push(this.simple());
    } while (this.eat(";"));
    if (this.cur.t !== "newline") this.bad("expected the end of the line");
    this.p++;
    return out;
  }
  simple() {
    const line = this.cur.line;
    if (this.eat("pass")) return { t: "pass", line };
    for (const w of ["break", "continue"]) if (this.is(w)) {
      if (!this.inLoop) fail("SyntaxError", `'${w}' outside a loop`, line);
      this.p++;
      return { t: w, line };
    }
    if (this.is("return")) {
      if (!this.inDef) fail("SyntaxError", "'return' outside a function", line);
      this.p++;
      return { t: "return", value: this.cur.t === "newline" || this.is(";") ? null : this.exprList(), line };
    }
    if (this.eat("global")) {
      const names = [this.name()];
      while (this.eat(",")) names.push(this.name());
      return { t: "global", names, line };
    }
    if (this.eat("import")) {
      const mods = [];
      do { const mod = this.name(); mods.push([mod, this.eat("as") ? this.name() : mod]); } while (this.eat(","));
      return { t: "import", mods, line };
    }
    if (this.eat("from")) {
      const mod = this.name(), names = [];
      this.want("import");
      if (this.eat("*")) return { t: "from", mod, names: null, line };
      do { const n = this.name(); names.push([n, this.eat("as") ? this.name() : n]); } while (this.eat(","));
      return { t: "from", mod, names, line };
    }
    const first = this.exprList();
    if (this.cur.t === "op" && /^(\+|-|\*|\/|%|\/\/|\*\*)=$/.test(this.cur.v)) {
      const op = this.k[this.p++].v.slice(0, -1);
      this.assignable(first, false);
      return { t: "aug", target: first, op, value: this.exprList(), line };
    }
    if (!this.is("=")) return { t: "expr", value: first, line };
    const parts = [first];
    while (this.eat("=")) parts.push(this.exprList());
    const value = parts.pop();
    parts.forEach(t => this.assignable(t, true));
    return { t: "assign", targets: parts, value, line };
  }
  assignable(n, unpack) {
    if (n.t === "name" || n.t === "attr" || n.t === "index") return n;
    if (unpack && (n.t === "tuple" || n.t === "list") && n.items.length) { n.items.forEach(i => this.assignable(i, true)); return n; }
    fail("SyntaxError", "only a name, an item or a property can be assigned to", n.line);
  }
  target() {
    const line = this.cur.line, items = [this.postfix()];
    let tuple = false;
    while (this.eat(",")) { tuple = true; if (this.is("in")) break; items.push(this.postfix()); }
    return this.assignable(tuple ? { t: "tuple", items, line } : items[0], true);
  }
  // exprList is an expression, or a tuple written without brackets.
  exprList() {
    const line = this.cur.line, first = this.expr();
    if (!this.is(",")) return first;
    const items = [first];
    while (this.eat(",")) {
      if (this.cur.t === "newline" || this.is("=") || this.is(")") || this.is(":") || this.is("]")) break;
      items.push(this.expr());
    }
    return { t: "tuple", items, line };
  }
  expr() {
    const line = this.cur.line;
    if (this.eat("lambda")) {
      const params = this.params(":");
      this.want(":");
      return { t: "lambda", params, value: this.expr(), line };
    }
    const a = this.or();
    if (this.is(":=")) this.bad("':=' is not available in the deck console");
    if (!this.eat("if")) return a;
    const test = this.or();
    this.want("else", "in 'a if test else b'");
    return { t: "ifexp", test, a, b: this.expr(), line };
  }
  or() { let a = this.and(); while (this.is("or")) { const line = this.k[this.p++].line; a = { t: "or", a, b: this.and(), line }; } return a; }
  and() { let a = this.not(); while (this.is("and")) { const line = this.k[this.p++].line; a = { t: "and", a, b: this.not(), line }; } return a; }
  not() { const line = this.cur.line; return this.eat("not") ? { t: "not", a: this.not(), line } : this.compare(); }
  compare() {
    const line = this.cur.line, first = this.sum(), ops = [], rest = [];
    for (;;) {
      let op = null;
      if (this.cur.t === "op" && ["<", ">", "<=", ">=", "==", "!="].includes(this.cur.v)) op = this.k[this.p++].v;
      else if (this.eat("in")) op = "in";
      else if (this.eat("is")) op = this.eat("not") ? "is not" : "is";
      else if (this.is("not") && this.k[this.p + 1].v === "in") { this.p += 2; op = "not in"; }
      if (!op) break;
      ops.push(op); rest.push(this.sum());
    }
    return ops.length ? { t: "compare", first, ops, rest, line } : first;
  }
  binary(next, ops) {
    let a = next();
    while (this.cur.t === "op" && ops.includes(this.cur.v)) { const { v, line } = this.k[this.p++]; a = { t: "bin", op: v, a, b: next(), line }; }
    return a;
  }
  sum() { return this.binary(() => this.term(), ["+", "-"]); }
  term() { return this.binary(() => this.unary(), ["*", "/", "//", "%"]); }
  unary() {
    const line = this.cur.line;
    if (this.eat("-")) return { t: "neg", a: this.unary(), line };
    if (this.eat("+")) return this.unary();
    const a = this.postfix(), at = this.cur.line;
    return this.eat("**") ? { t: "bin", op: "**", a, b: this.unary(), line: at } : a;
  }
  postfix() {
    let a = this.atom();
    for (;;) {
      const line = this.cur.line;
      if (this.eat(".")) a = { t: "attr", a, name: this.name(), line };
      else if (this.eat("(")) a = this.call(a, line);
      else if (this.eat("[")) {
        const part = () => (this.is(":") || this.is("]") ? null : this.expr());
        const lo = this.is(":") ? null : this.exprList();
        if (this.eat(":")) {
          const hi = part(), step = this.eat(":") ? part() : null;
          a = { t: "slice", a, lo, hi, step, line };
        } else a = { t: "index", a, i: lo, line };
        this.want("]");
      } else return a;
    }
  }
  call(fn, line) {
    const args = [], kwargs = [];
    while (!this.is(")")) {
      if (this.is("**")) this.bad("** is not available in calls here");
      if (this.eat("*")) args.push({ t: "star", a: this.expr() });
      else if (this.cur.t === "name" && this.k[this.p + 1].t === "op" && this.k[this.p + 1].v === "=") {
        const name = this.name(); this.p++;
        if (kwargs.some(k => k[0] === name)) this.bad(`'${name}' is given twice`);
        kwargs.push([name, this.expr()]);
      } else {
        if (kwargs.length) this.bad("an argument without a name cannot follow a named one");
        const e = this.expr();
        args.push(this.is("for") ? this.comprehension("listcomp", { value: e }, e.line) : e);
      }
      if (!this.eat(",")) break;
    }
    this.want(")", "to close the call");
    return { t: "call", fn, args, kwargs, line };
  }
  comprehension(t, parts, line) {
    const clauses = [];
    while (this.is("for") || this.is("if")) {
      if (this.eat("for")) {
        const target = this.target();
        this.want("in");
        clauses.push({ target, iter: this.or() });
      } else { this.p++; clauses.push({ test: this.or() }); }
    }
    return { t, ...parts, clauses, line };
  }
  atom() {
    const c = this.cur, line = c.line;
    if (c.t === "num") { this.p++; return { t: "const", v: c.v, line }; }
    if (c.t === "str" || c.t === "fstr") {
      const parts = [];
      while (this.cur.t === "str" || this.cur.t === "fstr") {
        const s = this.k[this.p++];
        if (s.t === "str") parts.push(s.v); else parts.push(...fstring(s));
      }
      return parts.every(p => typeof p === "string") ? { t: "const", v: parts.join(""), line } : { t: "fstr", parts, line };
    }
    if (c.t === "name") { this.p++; return { t: "name", name: c.v, line }; }
    for (const [w, v] of [["None", null], ["True", true], ["False", false]]) if (this.eat(w)) return { t: "const", v, line };
    if (this.eat("(")) {
      if (this.eat(")")) return { t: "tuple", items: [], line };
      const e = this.exprList();
      const r = this.is("for") ? this.comprehension("listcomp", { value: e }, line) : e;
      this.want(")");
      return r;
    }
    if (this.eat("[")) {
      if (this.eat("]")) return { t: "list", items: [], line };
      const first = this.expr();
      if (this.is("for")) { const r = this.comprehension("listcomp", { value: first }, line); this.want("]"); return r; }
      const items = [first];
      while (this.eat(",")) { if (this.is("]")) break; items.push(this.expr()); }
      this.want("]", "to close the list");
      return { t: "list", items, line };
    }
    if (this.eat("{")) {
      const items = [];
      while (!this.is("}")) {
        const k = this.expr();
        if (!this.is(":")) this.bad("expected ':' (sets are not available, only dicts)");
        this.p++;
        const v = this.expr();
        if (this.is("for")) { const r = this.comprehension("dictcomp", { key: k, value: v }, line); this.want("}"); return r; }
        items.push([k, v]);
        if (!this.eat(",")) break;
      }
      this.want("}", "to close the dict");
      return { t: "dict", items, line };
    }
    this.bad("expected a value");
  }
}
// fstring splits f"…{expr!r:spec}…" into strings and {e, conv, spec}.
function fstring(tok) {
  const s = tok.v, out = [], text = v => (tok.raw ? v : unescape(v));
  let lit = "", i = 0;
  while (i < s.length) {
    if (s.startsWith("{{", i) || s.startsWith("}}", i)) { lit += s[i]; i += 2; continue; }
    if (s[i] === "}") fail("SyntaxError", "a single '}' in an f-string: write '}}'", tok.line);
    if (s[i] !== "{") { lit += s[i++]; continue; }
    let j = i + 1, depth = 0, quote = "", end = -1;
    for (; j < s.length; j++) {
      const c = s[j];
      if (quote) { if (c === quote) quote = ""; continue; }
      if (c === "'" || c === '"') quote = c;
      else if ("([{".includes(c)) depth++;
      else if (depth && ")]}".includes(c)) depth--;
      else if (!depth && (c === "}" || c === ":" || (c === "!" && s[j + 1] !== "="))) { end = end < 0 ? j : end; break; }
    }
    if (end < 0) fail("SyntaxError", "a '{' in an f-string is never closed", tok.line);
    const code = s.slice(i + 1, end);
    if (!code.trim()) fail("SyntaxError", "an f-string has empty braces", tok.line);
    let conv = "", spec = [];
    if (s[j] === "!") { conv = s[j + 1]; j += 2; }
    if (s[j] === ":") {
      let k = j + 1, d = 0;
      for (; k < s.length && (d || s[k] !== "}"); k++) d += s[k] === "{" ? 1 : s[k] === "}" ? -1 : 0;
      spec = fstring({ v: s.slice(j + 1, k), raw: tok.raw, line: tok.line });
      j = k;
    }
    if (s[j] !== "}") fail("SyntaxError", "a '{' in an f-string is never closed", tok.line);
    if (lit) out.push(text(lit));
    lit = "";
    const p = new Parser("(" + code + ")", tok.line), e = p.exprList();
    if (p.cur.t !== "newline") p.bad("unexpected text in an f-string");
    out.push({ e, conv, spec });
    i = j + 1;
  }
  if (lit) out.push(text(lit));
  return out;
}

// ---------- values ----------
// number, string, boolean and null are themselves; a list is an array.

export class Tuple { constructor(items) { this.items = items; } }
export class Range {
  constructor(a, b, s) { this.a = a; this.b = b; this.s = s; this.length = Math.max(0, Math.ceil((b - a) / s)); }
  at(i) { return this.a + i * this.s; }
}
export class Dict {
  constructor(pairs = []) { this.m = new Map(); pairs.forEach(([k, v]) => this.set(k, v)); }
  static key(k) {
    if (k === null || typeof k === "boolean" || typeof k === "number") return k === null ? "n" : "d" + Number(k);
    if (typeof k === "string") return "s" + k;
    if (k instanceof Tuple) return "t" + JSON.stringify(k.items.map(Dict.key));
    fail("TypeError", `a ${typeName(k)} cannot be a dict key`);
  }
  set(k, v) { const h = Dict.key(k), e = this.m.get(h); if (e) e[1] = v; else this.m.set(h, [k, v]); }
  has(k) { return this.m.has(Dict.key(k)); }
  get(k) { return this.m.get(Dict.key(k))?.[1]; }
  delete(k) { this.m.delete(Dict.key(k)); }
  get size() { return this.m.size; }
  keys() { return [...this.m.values()].map(e => e[0]); }
  values() { return [...this.m.values()].map(e => e[1]); }
  items() { return [...this.m.values()].map(e => new Tuple([...e])); }
}
export class Module { constructor(name, names) { this.name = name; this.names = new Map(Object.entries(names)); } }
// Handle is a value with properties, checked by whoever makes it: a drawn
// object. get(name) and set(name, value) may fail with a DslError.
export class Handle { constructor(label, get, set) { Object.assign(this, { label, get, set }); } }
class Builtin { constructor(name, params, fn) { Object.assign(this, { name, params, fn }); } }
class Func { constructor(name, params, dflts, body, scope) { Object.assign(this, { name, params, dflts, body, scope }); } }

// builtin makes a function from its parameter names: "x" is required, "x?"
// is undefined when left out, "*xs" takes the rest.
export const builtin = (name, params, fn) => new Builtin(name, params.split(" ").filter(Boolean), fn);

export function typeName(v) {
  if (v === null || v === undefined) return "None";
  if (typeof v === "boolean") return "bool";
  if (typeof v === "number") return Number.isInteger(v) ? "int" : "float";
  if (typeof v === "string") return "str";
  if (Array.isArray(v)) return "list";
  if (v instanceof Tuple) return "tuple";
  if (v instanceof Dict) return "dict";
  if (v instanceof Range) return "range";
  if (v instanceof Module) return "module";
  if (v instanceof Handle) return v.label;
  return "function";
}

// Set for the length of a run: counts work, so that no program runs forever.
let tick = () => {};

export function repr(v, budget = { n: MAX_REPR, depth: 0 }) {
  tick();
  if (budget.n <= 0 || budget.depth > 20) return "…";
  const many = (xs, f) => {
    const out = [];
    budget.depth++;
    for (const x of xs) { if ((budget.n -= 2) <= 0) { out.push("…"); break; } out.push(f(x)); }
    budget.depth--;
    return out.join(", ");
  };
  const one = x => repr(x, budget);
  let s;
  if (v === null || v === undefined) s = "None";
  else if (typeof v === "boolean") s = v ? "True" : "False";
  else if (typeof v === "number") s = numText(v);
  else if (typeof v === "string") {
    const q = v.includes("'") && !v.includes('"') ? '"' : "'";
    s = q + v.replace(/\\/g, "\\\\").replace(/\n/g, "\\n").replace(/\t/g, "\\t").replaceAll(q, "\\" + q) + q;
  } else if (Array.isArray(v)) return "[" + many(v, one) + "]";
  else if (v instanceof Tuple) return "(" + many(v.items, one) + (v.items.length === 1 ? ",)" : ")");
  else if (v instanceof Dict) return "{" + many(v.items(), e => one(e.items[0]) + ": " + one(e.items[1])) + "}";
  else if (v instanceof Range) s = `range(${v.a}, ${v.b}${v.s === 1 ? "" : ", " + v.s})`;
  else if (v instanceof Handle) s = `<${v.label}>`;
  else s = `<${typeName(v)} ${v.name || "lambda"}>`;
  budget.n -= s.length + 2;
  return s;
}
const numText = v => (v === Infinity ? "inf" : v === -Infinity ? "-inf" : Number.isNaN(v) ? "nan" : Object.is(v, -0) ? "0" : String(v));
export const text = v => (typeof v === "string" ? v : repr(v));

const truthy = v => !(v === null || v === undefined || v === false || v === 0 || v === "" ||
  (Array.isArray(v) && !v.length) || (v instanceof Tuple && !v.items.length) || (v instanceof Dict && !v.size) || (v instanceof Range && !v.length));
const isNum = v => typeof v === "number" || typeof v === "boolean";
export function num(v, what = "this") {
  if (!isNum(v)) fail("TypeError", `${what} must be a number, not ${typeName(v)}`);
  return Number(v);
}
export function int(v, what = "this") {
  const n = num(v, what);
  if (!Number.isInteger(n)) fail("TypeError", `${what} must be a whole number, not ${numText(n)}`);
  return n;
}
const str = (v, what) => (typeof v === "string" ? v : fail("TypeError", `${what} must be text, not ${typeName(v)}`));

function* walk(v) {
  if (Array.isArray(v)) { for (let i = 0; i < v.length; i++) yield v[i]; }
  else if (v instanceof Tuple) yield* v.items;
  else if (typeof v === "string") yield* v;
  else if (v instanceof Range) for (let i = 0; i < v.length; i++) yield v.at(i);
  else if (v instanceof Dict) yield* v.keys();
  else fail("TypeError", `cannot loop over ${v === null ? "None" : "a " + typeName(v)}`);
}
// items copies anything that can be looped over into an array.
export function items(v) {
  if (v instanceof Range) sized(v.length);
  return [...walk(v)];
}
const sized = n => (n > MAX_ITEMS ? fail("MemoryError", "that would make more than a million items") : n);

function equal(a, b) {
  tick();
  if (a === b) return true;
  if (isNum(a) && isNum(b)) return Number(a) === Number(b);
  const all = (x, y) => x.length === y.length && x.every((v, i) => equal(v, y[i]));
  if (Array.isArray(a) && Array.isArray(b)) return all(a, b);
  if (a instanceof Tuple && b instanceof Tuple) return all(a.items, b.items);
  if (a instanceof Range && b instanceof Range) return a.length === b.length && (!a.length || (a.a === b.a && (a.length === 1 || a.s === b.s)));
  if (a instanceof Dict && b instanceof Dict) return a.size === b.size && a.keys().every(k => b.has(k) && equal(a.get(k), b.get(k)));
  return false;
}
function order(a, b) {
  tick();
  if (isNum(a) && isNum(b)) return Number(a) - Number(b);
  if (typeof a === "string" && typeof b === "string") return a < b ? -1 : a > b ? 1 : 0;
  const x = Array.isArray(a) && Array.isArray(b) ? [a, b] : a instanceof Tuple && b instanceof Tuple ? [a.items, b.items] : null;
  if (!x) fail("TypeError", `cannot order ${typeName(a)} and ${typeName(b)}`);
  for (let i = 0; i < Math.min(x[0].length, x[1].length); i++) if (!equal(x[0][i], x[1][i])) return order(x[0][i], x[1][i]);
  return x[0].length - x[1].length;
}
function contains(box, v) {
  if (typeof box === "string") return box.includes(str(v, "the left of 'in'"));
  if (box instanceof Dict) return box.has(v);
  if (box instanceof Range) return isNum(v) && box.length > 0 && (() => { const i = (Number(v) - box.a) / box.s; return Number.isInteger(i) && i >= 0 && i < box.length; })();
  for (const x of walk(box)) if (equal(x, v)) return true;
  return false;
}
function binary(op, a, b) {
  if (isNum(a) && isNum(b)) {
    const x = Number(a), y = Number(b);
    if ((op === "/" || op === "//" || op === "%") && y === 0) fail("ZeroDivisionError", "division by zero");
    switch (op) {
      case "+": return x + y;
      case "-": return x - y;
      case "*": return x * y;
      case "/": return x / y;
      case "//": return Math.floor(x / y);
      case "%": { const r = x % y; return r && (r < 0) !== (y < 0) ? r + y : r; }
      case "**": {
        if (x === 0 && y < 0) fail("ZeroDivisionError", "0 cannot be raised to a negative power");
        const r = x ** y;
        if (Number.isNaN(r)) fail("ValueError", "a negative number cannot be raised to a fraction here");
        return r;
      }
    }
  }
  if (op === "+") {
    if (typeof a === "string" && typeof b === "string") { sized(a.length + b.length); return a + b; }
    if (Array.isArray(a) && Array.isArray(b)) { sized(a.length + b.length); return a.concat(b); }
    if (a instanceof Tuple && b instanceof Tuple) { sized(a.items.length + b.items.length); return new Tuple(a.items.concat(b.items)); }
    if (typeof a === "string" || typeof b === "string") fail("TypeError", `cannot add ${typeName(a)} and ${typeName(b)}: use an f-string or str()`);
  }
  if (op === "*") {
    if (isNum(a)) [a, b] = [b, a];
    const xs = Array.isArray(a) ? a : a instanceof Tuple ? a.items : null;
    if (isNum(b) && (typeof a === "string" || xs)) {
      const n = Math.max(0, int(b, "the repeat count"));
      sized((xs || a).length * n);
      if (!xs) return a.repeat(n);
      const out = [];
      for (let i = 0; i < n && xs.length; i++) for (const x of xs) out.push(x);
      return Array.isArray(a) ? out : new Tuple(out);
    }
  }
  if (op === "%" && typeof a === "string") fail("TypeError", "'%' formatting is not available: use an f-string");
  fail("TypeError", `cannot use '${op}' with ${typeName(a)} and ${typeName(b)}`);
}
// Python rounds halves to the even neighbour.
function round(x, digits = 0) {
  if (digits > 0) return Number(x.toFixed(Math.min(digits, 100)));
  const k = 10 ** -digits, y = x / k, f = Math.floor(y), d = y - f;
  return (d < 0.5 ? f : d > 0.5 ? f + 1 : f % 2 ? f + 1 : f) * k;
}
function format(v, spec) {
  if (!spec) return text(v);
  const m = /^(?:(.)?([<>^]))?([+ ])?(0)?(\d+)?(,)?(?:\.(\d+))?([dfegsxb%])?$/u.exec(spec);
  if (!m) fail("ValueError", `'${spec}' is not a format this console knows`);
  let [, fill, align, sign, zero, width, comma, prec, type] = m;
  let s;
  if (isNum(v) && type !== "s") {
    const n = Number(v), p = prec === undefined ? 6 : Math.min(100, Number(prec)), a = Math.abs(n);
    if (type === "d" || type === "x" || type === "b") int(n, "a number formatted with '" + type + "'");
    s = type === "f" ? a.toFixed(p) : type === "%" ? (a * 100).toFixed(p) + "%"
      : type === "e" ? a.toExponential(p).replace(/e([+-])(\d)$/, "e$10$2")
      : type === "x" ? a.toString(16) : type === "b" ? a.toString(2)
      : type === "g" || prec !== undefined ? String(Number(a.toPrecision(Math.max(1, p)))) : numText(a);
    if (comma) s = s.replace(/^\d+/, d => d.replace(/\B(?=(\d{3})+$)/g, ","));
    const lead = n < 0 ? "-" : sign || "";
    if (zero && !align) s = s.padStart(Math.min(1000, Number(width) || 0) - lead.length, "0");
    s = lead + s;
    align ||= ">";
  } else {
    if (type && type !== "s") fail("ValueError", `'${type}' formats a number, not ${typeName(v)}`);
    s = text(v);
    if (prec !== undefined) s = s.slice(0, Number(prec));
  }
  const pad = Math.min(1000, Number(width) || 0) - s.length;
  if (pad <= 0) return s;
  fill ||= " ";
  const left = align === ">" ? pad : align === "^" ? Math.floor(pad / 2) : 0;
  return fill.repeat(left) + s + fill.repeat(pad - left);
}

// ---------- methods ----------

const position = (i, n) => (i < 0 ? Math.max(0, i + n) : Math.min(i, n));
const METHODS = {
  list: {
    append: ["x", (l, x) => { sized(l.length + 1); l.push(x); return null; }],
    extend: ["xs", (l, xs) => { const add = items(xs); sized(l.length + add.length); for (const x of add) l.push(x); return null; }],
    insert: ["i x", (l, i, x) => { l.splice(position(int(i), l.length), 0, x); return null; }],
    pop: ["i?", (l, i = -1) => { const k = int(i) < 0 ? i + l.length : i; if (k < 0 || k >= l.length) fail("IndexError", "pop from an empty list or a place it does not have"); return l.splice(k, 1)[0]; }],
    remove: ["x", (l, x) => { const i = l.findIndex(y => equal(x, y)); if (i < 0) fail("ValueError", `${repr(x)} is not in the list`); l.splice(i, 1); return null; }],
    index: ["x", (l, x) => { const i = l.findIndex(y => equal(x, y)); return i < 0 ? fail("ValueError", `${repr(x)} is not in the list`) : i; }],
    count: ["x", (l, x) => l.filter(y => equal(x, y)).length],
    reverse: ["", l => { l.reverse(); return null; }],
    copy: ["", l => l.slice()],
    clear: ["", l => { l.length = 0; return null; }],
    sort: ["key? reverse?", (l, key, reverse, call) => { const s = sorted(l, key, reverse, call); s.forEach((v, i) => (l[i] = v)); return null; }],
  },
  str: {
    upper: ["", s => s.toUpperCase()], lower: ["", s => s.toLowerCase()],
    title: ["", s => s.toLowerCase().replace(/\p{L}+/gu, w => w[0].toUpperCase() + w.slice(1))],
    capitalize: ["", s => s.slice(0, 1).toUpperCase() + s.slice(1).toLowerCase()],
    strip: ["", s => s.trim()], lstrip: ["", s => s.trimStart()], rstrip: ["", s => s.trimEnd()],
    split: ["sep?", (s, sep) => (sep === undefined || sep === null ? s.split(/\s+/).filter(Boolean) : sep === "" ? fail("ValueError", "the separator is empty") : s.split(str(sep, "the separator")))],
    splitlines: ["", s => { const l = s.split("\n"); if (l.at(-1) === "") l.pop(); return l; }],
    join: ["xs", (s, xs) => { const l = items(xs).map(x => str(x, "each joined item")); sized(l.reduce((n, x) => n + x.length + s.length, 0)); return l.join(s); }],
    replace: ["old new", (s, a, b) => { const parts = s.split(str(a, "old")); sized(s.length + parts.length * str(b, "new").length); return parts.join(b); }],
    startswith: ["x", (s, x) => s.startsWith(str(x, "the start"))], endswith: ["x", (s, x) => s.endsWith(str(x, "the end"))],
    find: ["x", (s, x) => s.indexOf(str(x, "the text"))], count: ["x", (s, x) => s.split(str(x, "the text")).length - 1],
    zfill: ["n", (s, n) => s.padStart(Math.min(int(n), 1000), "0")], isdigit: ["", s => /^\d+$/.test(s)],
  },
  dict: {
    keys: ["", d => d.keys()], values: ["", d => d.values()], items: ["", d => d.items()],
    get: ["key other?", (d, k, other = null) => (d.has(k) ? d.get(k) : other)],
    pop: ["key other?", (d, k, other) => { if (!d.has(k)) return other === undefined ? fail("KeyError", repr(k)) : other; const v = d.get(k); d.delete(k); return v; }],
    setdefault: ["key other?", (d, k, other = null) => { if (!d.has(k)) d.set(k, other); return d.get(k); }],
    update: ["other", (d, o) => { if (!(o instanceof Dict)) fail("TypeError", "update needs a dict"); o.items().forEach(e => d.set(...e.items)); return null; }],
    copy: ["", d => new Dict(d.items().map(e => e.items))],
  },
  tuple: {
    index: ["x", (t, x) => { const i = t.items.findIndex(y => equal(x, y)); return i < 0 ? fail("ValueError", `${repr(x)} is not in the tuple`) : i; }],
    count: ["x", (t, x) => t.items.filter(y => equal(x, y)).length],
  },
};
function sorted(xs, key, reverse, call) {
  const k = items(xs).map(v => [key === undefined || key === null ? v : call(key, [v]), v]);
  const dir = truthy(reverse) ? -1 : 1;
  return k.sort((a, b) => dir * order(a[0], b[0])).map(e => e[1]);
}

// ---------- built-in functions ----------

// Every builtin's fn is called with its arguments and then call(fn, args),
// for those that take a function.
function standard() {
  const best = (name, sign) => builtin(name, "*xs key? default?", (xs, key, dflt, call) => {
    const l = xs.length === 1 ? items(xs[0]) : xs;
    if (!l.length) return dflt === undefined ? fail("ValueError", `${name}() of nothing`) : dflt;
    const by = v => (key === undefined || key === null ? v : call(key, [v]));
    let top = l[0], k = by(top);
    for (const v of l.slice(1)) { const j = by(v); if (sign * order(j, k) > 0) { top = v; k = j; } }
    return top;
  });
  const f = {
    range: ["a b? step?", (a, b, s = 1) => {
      const [lo, hi] = b === undefined ? [0, a] : [a, b];
      if (int(s, "the step") === 0) fail("ValueError", "range() needs a step other than 0");
      return new Range(int(lo, "range()"), int(hi, "range()"), Number(s));
    }],
    len: ["x", x => (typeof x === "string" || Array.isArray(x) || x instanceof Range ? x.length : x instanceof Tuple ? x.items.length : x instanceof Dict ? x.size : fail("TypeError", `a ${typeName(x)} has no length`))],
    abs: ["x", x => Math.abs(num(x))],
    round: ["x digits?", (x, d) => round(num(x), d === undefined || d === null ? 0 : int(d))],
    int: ["x?", (x = 0) => { const n = typeof x === "string" && x.trim() ? Number(x) : num(x); return Number.isFinite(n) && (typeof x !== "string" || Number.isInteger(n)) ? Math.trunc(n) : fail("ValueError", `${repr(x)} is not a whole number`); }],
    float: ["x?", (x = 0) => { if (typeof x !== "string") return num(x); const n = Number(x); return x.trim() && !Number.isNaN(n) ? n : fail("ValueError", `${repr(x)} is not a number`); }],
    str: ["x?", (x = "") => text(x)], repr: ["x", x => repr(x)], bool: ["x?", (x = false) => truthy(x)],
    list: ["xs?", (xs = []) => items(xs)], tuple: ["xs?", (xs = []) => new Tuple(items(xs))],
    dict: ["pairs?", (p = []) => (p instanceof Dict ? new Dict(p.items().map(e => e.items)) : new Dict(items(p).map(e => { const l = items(e); return l.length === 2 ? l : fail("ValueError", "dict() needs pairs"); })))],
    sum: ["xs start?", (xs, start = 0) => { let t = start; for (const x of walk(xs)) { tick(); t = binary("+", t, x); } return t; }],
    any: ["xs", xs => { for (const x of walk(xs)) { tick(); if (truthy(x)) return true; } return false; }],
    all: ["xs", xs => { for (const x of walk(xs)) { tick(); if (!truthy(x)) return false; } return true; }],
    enumerate: ["xs start?", (xs, s = 0) => items(xs).map((x, i) => new Tuple([i + int(s), x]))],
    zip: ["*xs", xs => { const l = xs.map(items), n = l.length ? Math.min(...l.map(x => x.length)) : 0; return Array.from({ length: n }, (_, i) => new Tuple(l.map(x => x[i]))); }],
    reversed: ["xs", xs => items(xs).reverse()],
    sorted: ["xs key? reverse?", sorted],
    map: ["f *xs", (g, xs, call) => { const l = xs.map(items), n = l.length ? Math.min(...l.map(x => x.length)) : 0; return Array.from({ length: n }, (_, i) => call(g, l.map(x => x[i]))); }],
    filter: ["f xs", (g, xs, call) => items(xs).filter(x => truthy(g === null ? x : call(g, [x])))],
    divmod: ["a b", (a, b) => new Tuple([binary("//", num(a), num(b)), binary("%", num(a), num(b))])],
    pow: ["a b", (a, b) => binary("**", num(a), num(b))],
  };
  const out = Object.fromEntries(Object.entries(f).map(([k, [p, fn]]) => [k, builtin(k, p, fn)]));
  out.min = best("min", -1);
  out.max = best("max", 1);

  const m = (name, params, fn) => builtin(name, params, (...a) => {
    const r = fn(...a.slice(0, params.split(" ").length).map(x => (x === undefined ? x : num(x))));
    return Number.isNaN(r) ? fail("ValueError", `math.${name}() has no answer for that`) : r;
  });
  const math = { pi: Math.PI, tau: Math.PI * 2, e: Math.E, inf: Infinity };
  for (const k of ["sin", "cos", "tan", "asin", "acos", "atan", "sinh", "cosh", "tanh", "sqrt", "exp", "floor", "ceil", "trunc", "log2", "log10"]) math[k] = m(k, "x", Math[k]);
  Object.assign(math, {
    atan2: m("atan2", "y x", Math.atan2), pow: m("pow", "x y", Math.pow), dist: builtin("dist", "p q", (p, q) => { const a = items(p), b = items(q); return Math.hypot(...a.map((v, i) => num(v) - num(b[i]))); }),
    hypot: builtin("hypot", "*xs", xs => Math.hypot(...xs.map(x => num(x)))),
    log: m("log", "x base?", (x, b) => (x <= 0 ? NaN : b === undefined ? Math.log(x) : Math.log(x) / Math.log(b))),
    radians: m("radians", "x", x => (x * Math.PI) / 180), degrees: m("degrees", "x", x => (x * 180) / Math.PI),
    factorial: m("factorial", "n", n => { if (!Number.isInteger(n) || n < 0) return NaN; let r = 1; for (let i = 2; i <= Math.min(n, 171); i++) r *= i; return r; }),
    comb: m("comb", "n k", (n, k) => { if (!Number.isInteger(n) || !Number.isInteger(k) || n < 0 || k < 0) return NaN; if (k > n) return 0; let r = 1; k = Math.min(k, n - k); for (let i = 1; i <= k && r < Infinity; i++) r = (r * (n - k + i)) / i; return Math.round(r); }),
  });

  let state = (Math.random() * 2 ** 32) >>> 0;
  const next = () => {                       // mulberry32
    state = (state + 0x6d2b79f5) >>> 0;
    let t = state;
    t = Math.imul(t ^ (t >>> 15), t | 1);
    t ^= t + Math.imul(t ^ (t >>> 7), t | 61);
    return ((t ^ (t >>> 14)) >>> 0) / 2 ** 32;
  };
  const between = (a, b) => a + Math.floor(next() * (b - a + 1));
  const shuffled = l => { for (let i = l.length - 1; i > 0; i--) { const j = between(0, i); [l[i], l[j]] = [l[j], l[i]]; } return l; };
  const some = xs => { const l = items(xs); return l.length ? l : fail("IndexError", "nothing to choose from"); };
  const random = {
    seed: builtin("seed", "n?", n => { state = n === undefined || n === null ? (Math.random() * 2 ** 32) >>> 0 : Math.abs(int(n, "the seed")) >>> 0; return null; }),
    random: builtin("random", "", () => next()),
    uniform: builtin("uniform", "a b", (a, b) => num(a) + (num(b) - num(a)) * next()),
    randint: builtin("randint", "a b", (a, b) => (int(b) < int(a) ? fail("ValueError", "randint() needs a ≤ b") : between(Number(a), Number(b)))),
    choice: builtin("choice", "xs", xs => { const l = some(xs); return l[between(0, l.length - 1)]; }),
    choices: builtin("choices", "xs k?", (xs, k = 1) => { const l = some(xs); return Array.from({ length: sized(Math.max(0, int(k))) }, () => l[between(0, l.length - 1)]); }),
    sample: builtin("sample", "xs k", (xs, k) => { const l = items(xs); return int(k) < 0 || k > l.length ? fail("ValueError", "a sample cannot be larger than what it is taken from") : shuffled(l).slice(0, k); }),
    shuffle: builtin("shuffle", "xs", xs => { if (!Array.isArray(xs)) fail("TypeError", "shuffle() needs a list"); shuffled(xs); return null; }),
    gauss: builtin("gauss", "mean? sd?", (mean = 0, sd = 1) => num(mean) + num(sd) * Math.sqrt(-2 * Math.log(1 - next())) * Math.cos(2 * Math.PI * next())),
  };
  random.normalvariate = random.gauss;
  out.math = new Module("math", math);
  out.random = new Module("random", random);
  return out;
}

// ---------- running ----------

const BREAK = { b: 1 }, CONTINUE = { c: 1 };
class Return { constructor(v) { this.v = v; } }
class Scope {
  constructor(parent, func = false) { this.vars = new Map(); this.parent = parent; this.func = func; this.globals = null; }
  find(name) { for (let s = this; s; s = s.parent) if (s.vars.has(name)) return s; return null; }
}

// closest suggests the known name a mistyped one was probably meant to be.
export function closest(name, known) {
  const d = (a, b) => {
    let prev = Array.from({ length: b.length + 1 }, (_, i) => i);
    for (let i = 1; i <= a.length; i++) {
      const row = [i];
      for (let j = 1; j <= b.length; j++) row[j] = Math.min(prev[j] + 1, row[j - 1] + 1, prev[j - 1] + (a[i - 1] === b[j - 1] ? 0 : 1));
      prev = row;
    }
    return prev[b.length];
  };
  let top = "", score = Math.min(3, Math.ceil(name.length / 2));
  for (const k of known) { const s = d(name.toLowerCase(), k.toLowerCase()); if (s < score) { score = s; top = k; } }
  return top ? `. Did you mean '${top}'?` : "";
}

// An Interpreter keeps its variables between runs, as a Python prompt does,
// and only in memory.
export class Interpreter {
  constructor(names = {}, { print = () => {}, seconds = 5 } = {}) {
    this.std = standard();
    this.std.print = builtin("print", "*xs sep? end?", (xs, sep = " ", end = "\n") => { print(xs.map(text).join(text(sep)) + (end === "\n" ? "" : text(end))); return null; });
    this.builtins = new Scope(null);
    for (const [k, v] of Object.entries({ ...this.std, ...names })) this.builtins.vars.set(k, v);
    this.globals = new Scope(this.builtins);
    this.seconds = seconds;
  }

  // run executes a program and answers the value of its last line when that
  // is an expression (undefined otherwise), like a Python prompt.
  run(src) {
    this.line = 0;
    this.depth = 0;
    let work = 0;
    const until = Date.now() + this.seconds * 1000;
    tick = () => { if ((++work & 1023) === 0 && Date.now() > until) fail("TimeoutError", `stopped after ${this.seconds} seconds: is a loop missing its end?`); };
    try {
      const body = new Parser(src).program();
      const last = body.at(-1)?.t === "expr" ? body.pop() : null;
      this.block(body, this.globals);
      if (!last) return undefined;
      this.line = last.line;
      return this.eval(last.value, this.globals);
    } catch (e) {
      if (e instanceof DslError) { e.line ??= this.line || undefined; throw e; }
      if (e instanceof RangeError) fail("RecursionError", "too deeply nested, or too large", this.line || undefined);
      throw e;
    } finally {
      tick = () => {};
    }
  }

  block(body, scope) {
    for (const s of body) {
      const r = this.exec(s, scope);
      if (r) return r;
    }
    return null;
  }
  exec(s, scope) {
    tick();
    this.line = s.line;
    switch (s.t) {
      case "expr": this.eval(s.value, scope); return null;
      case "assign": { const v = this.eval(s.value, scope); s.targets.forEach(t => this.assign(t, v, scope)); return null; }
      case "aug": return this.augment(s, scope);
      case "if": return this.block(truthy(this.eval(s.test, scope)) ? s.body : s.other, scope);
      case "while":
        while (truthy(this.eval(s.test, scope))) {
          const r = this.block(s.body, scope);
          if (r === BREAK) break;
          if (r instanceof Return) return r;
          this.line = s.line;
          tick();
        }
        return null;
      case "for":
        for (const v of walk(this.eval(s.iter, scope))) {
          tick();
          this.assign(s.target, v, scope);
          const r = this.block(s.body, scope);
          if (r === BREAK) break;
          if (r instanceof Return) return r;
        }
        return null;
      case "def": this.store(s.name, this.func(s.name, s.params, s.body, scope), scope); return null;
      case "return": return new Return(s.value ? this.eval(s.value, scope) : null);
      case "break": return BREAK;
      case "continue": return CONTINUE;
      case "global": if (scope.func) { scope.globals ??= new Set(); s.names.forEach(n => scope.globals.add(n)); } return null;
      case "import": for (const [mod, as] of s.mods) this.store(as, this.module(mod), scope); return null;
      case "from": {
        const m = this.module(s.mod);
        for (const [n, as] of s.names || [...m.names.keys()].map(k => [k, k])) this.store(as, this.attr(m, n), scope);
        return null;
      }
    }
    return null;
  }
  module(name) {
    const m = this.std[name];
    return m instanceof Module ? m : fail("ModuleNotFoundError", `only math and random can be imported here, not '${name}'`);
  }
  func(name, params, body, scope) {
    return new Func(name, params, params.map(p => (p.dflt ? this.eval(p.dflt, scope) : undefined)), body, scope);
  }
  store(name, v, scope) {
    (scope.globals?.has(name) ? this.globals : scope).vars.set(name, v);
  }
  assign(t, v, scope) {
    if (t.t === "name") return this.store(t.name, v, scope);
    if (t.t === "tuple" || t.t === "list") {
      const l = items(v);
      if (l.length !== t.items.length) fail("ValueError", `cannot unpack ${l.length} value${l.length === 1 ? "" : "s"} into ${t.items.length} names`);
      t.items.forEach((x, i) => this.assign(x, l[i], scope));
      return;
    }
    const o = this.eval(t.a, scope);
    if (t.t === "attr") this.setAttr(o, t.name, v);
    else this.setItem(o, this.eval(t.i, scope), v);
  }
  setAttr(o, name, v) {
    if (!(o instanceof Handle)) fail("AttributeError", `a ${typeName(o)} has no property '${name}' to set`);
    o.set(name, v);
  }
  setItem(o, i, v) {
    if (Array.isArray(o)) o[this.at(o.length, i)] = v;
    else if (o instanceof Dict) o.set(i, v);
    else fail("TypeError", `items of a ${typeName(o)} cannot be changed`);
  }
  augment(s, scope) {
    const t = s.target;
    const mix = (a, b) => { if (s.op === "+" && Array.isArray(a)) { const add = items(b); sized(a.length + add.length); for (const x of add) a.push(x); return a; } return binary(s.op, a, b); };
    if (t.t === "name") {
      if (scope.func && !scope.vars.has(t.name) && !scope.globals?.has(t.name) && scope.find(t.name))
        fail("UnboundLocalError", `'${t.name}' is set outside this function: add 'global ${t.name}' first`);
      this.store(t.name, mix(this.eval(t, scope), this.eval(s.value, scope)), scope);
      return null;
    }
    const o = this.eval(t.a, scope);
    if (t.t === "attr") this.setAttr(o, t.name, mix(this.attr(o, t.name), this.eval(s.value, scope)));
    else { const i = this.eval(t.i, scope); this.setItem(o, i, mix(this.item(o, i), this.eval(s.value, scope))); }
    return null;
  }

  at(n, i) {
    const k = int(i, "the index");
    if (k >= n || k < -n) fail("IndexError", `there is no item ${k}: it has ${n}`);
    return k < 0 ? k + n : k;
  }
  item(o, i) {
    if (o instanceof Dict) return o.has(i) ? o.get(i) : fail("KeyError", repr(i));
    if (typeof o === "string" || Array.isArray(o)) return o[this.at(o.length, i)];
    if (o instanceof Tuple) return o.items[this.at(o.items.length, i)];
    if (o instanceof Range) return o.at(this.at(o.length, i));
    fail("TypeError", `a ${typeName(o)} has no items`);
  }
  attr(o, name) {
    if (o instanceof Handle) return o.get(name);
    if (o instanceof Module) return o.names.has(name) ? o.names.get(name) : fail("AttributeError", `${o.name} has no '${name}'${closest(name, o.names.keys())}`);
    const kind = typeName(o), m = Object.hasOwn(METHODS, kind) ? METHODS[kind] : {};
    if (!Object.hasOwn(m, name)) fail("AttributeError", `a ${kind} has no '${name}'${closest(name, Object.keys(m))}`);
    const [params, fn] = m[name];
    return builtin(name, params, (...a) => fn(o, ...a));
  }

  call(f, args, kwargs = []) {
    if (!(f instanceof Builtin || f instanceof Func)) fail("TypeError", `a ${typeName(f)} cannot be called`);
    const label = f.name || "lambda";
    const params = f instanceof Func ? f.params.map(p => p.name) : f.params.map(p => p.replace("?", ""));
    const out = new Array(params.length).fill(undefined);
    const star = params.findIndex(p => p[0] === "*");
    if (star >= 0) { for (let i = 0; i < star; i++) out[i] = args[i]; out[star] = args.slice(star); }
    else {
      if (args.length > params.length) fail("TypeError", `${label}() takes at most ${params.length} argument${params.length === 1 ? "" : "s"}, not ${args.length}`);
      args.forEach((v, i) => (out[i] = v));
    }
    for (const [k, v] of kwargs) {
      const i = params.indexOf(k);
      if (i < 0) fail("TypeError", `${label}() has no argument '${k}'${closest(k, params.filter(p => p[0] !== "*"))}`);
      if (out[i] !== undefined) fail("TypeError", `${label}() got '${k}' twice`);
      out[i] = v;
    }
    const lacks = i => fail("TypeError", `${label}() needs '${params[i]}'`);
    if (f instanceof Builtin) {
      f.params.forEach((p, i) => { if (out[i] === undefined && !p.endsWith("?") && p[0] !== "*") lacks(i); });
      const r = f.fn(...out, (g, a) => this.call(g, a));
      return r === undefined ? null : r;
    }
    const scope = new Scope(f.scope, true);
    params.forEach((p, i) => { const v = out[i] === undefined ? f.dflts[i] : out[i]; if (v === undefined) lacks(i); scope.vars.set(p, v); });
    if (++this.depth > MAX_DEPTH) fail("RecursionError", `${label}() calls itself too many times`);
    const line = this.line;
    try {
      if (!Array.isArray(f.body)) return this.eval(f.body, scope);
      const r = this.block(f.body, scope);
      this.line = line;
      return r instanceof Return ? r.v : null;
    } finally { this.depth--; }
  }

  comprehend(n, scope, emit) {
    const inner = new Scope(scope);
    const step = i => {
      if (i === n.clauses.length) return emit(inner);
      const c = n.clauses[i];
      if (c.test) { if (truthy(this.eval(c.test, inner))) step(i + 1); return; }
      for (const v of walk(this.eval(c.iter, i ? inner : scope))) { tick(); this.assign(c.target, v, inner); step(i + 1); }
    };
    step(0);
  }

  eval(n, scope) {
    tick();
    switch (n.t) {
      case "const": return n.v;
      case "name": {
        const s = scope.find(n.name);
        if (s) return s.vars.get(n.name);
        const known = [];
        for (let k = scope; k; k = k.parent) known.push(...k.vars.keys());
        return fail("NameError", `'${n.name}' is not defined${closest(n.name, known)}`, n.line);
      }
      case "fstr": return this.fstr(n.parts, scope);
      case "list": return n.items.map(i => this.eval(i, scope));
      case "tuple": return new Tuple(n.items.map(i => this.eval(i, scope)));
      case "dict": return new Dict(n.items.map(([k, v]) => [this.eval(k, scope), this.eval(v, scope)]));
      case "listcomp": { const out = []; this.comprehend(n, scope, s => { sized(out.length + 1); out.push(this.eval(n.value, s)); }); return out; }
      case "dictcomp": { const out = new Dict(); this.comprehend(n, scope, s => out.set(this.eval(n.key, s), this.eval(n.value, s))); return out; }
      case "bin": { const a = this.eval(n.a, scope), b = this.eval(n.b, scope); this.line = n.line; return binary(n.op, a, b); }
      case "neg": return -num(this.eval(n.a, scope), "the value after '-'");
      case "not": return !truthy(this.eval(n.a, scope));
      case "and": { const a = this.eval(n.a, scope); return truthy(a) ? this.eval(n.b, scope) : a; }
      case "or": { const a = this.eval(n.a, scope); return truthy(a) ? a : this.eval(n.b, scope); }
      case "ifexp": return this.eval(truthy(this.eval(n.test, scope)) ? n.a : n.b, scope);
      case "compare": {
        let a = this.eval(n.first, scope);
        for (let i = 0; i < n.ops.length; i++) {
          const b = this.eval(n.rest[i], scope);
          if (!this.compare(n.ops[i], a, b)) return false;
          a = b;
        }
        return true;
      }
      case "attr": return this.attr(this.eval(n.a, scope), n.name);
      case "index": { const o = this.eval(n.a, scope), i = this.eval(n.i, scope); this.line = n.line; return this.item(o, i); }
      case "slice": return this.slice(n, scope);
      case "lambda": return this.func("", n.params, n.value, scope);
      case "call": {
        const f = this.eval(n.fn, scope), args = [];
        for (const a of n.args) { if (a.t === "star") { for (const v of walk(this.eval(a.a, scope))) args.push(v); } else args.push(this.eval(a, scope)); }
        const kwargs = n.kwargs.map(([k, v]) => [k, this.eval(v, scope)]);
        this.line = n.line;
        return this.call(f, args, kwargs);
      }
    }
    return fail("SyntaxError", "this cannot be used here", n.line);
  }
  compare(op, a, b) {
    switch (op) {
      case "==": return equal(a, b);
      case "!=": return !equal(a, b);
      case "is": return a === b;
      case "is not": return a !== b;
      case "in": return contains(b, a);
      case "not in": return !contains(b, a);
      case "<": return order(a, b) < 0;
      case ">": return order(a, b) > 0;
      case "<=": return order(a, b) <= 0;
      default: return order(a, b) >= 0;
    }
  }
  slice(n, scope) {
    const o = this.eval(n.a, scope);
    const part = (e, what) => { const v = e ? this.eval(e, scope) : null; return v === null ? null : int(v, what); };
    if (!(typeof o === "string" || Array.isArray(o) || o instanceof Tuple || o instanceof Range)) fail("TypeError", `a ${typeName(o)} cannot be sliced`);
    const lo = part(n.lo, "a slice"), hi = part(n.hi, "a slice"), step = part(n.step, "a slice") ?? 1;
    if (!step) fail("ValueError", "a slice cannot step by 0");
    const l = items(o), len = l.length, out = [];
    const clip = (v, dflt) => (v === null ? dflt : step > 0 ? position(v, len) : v < 0 ? Math.max(-1, v + len) : Math.min(v, len - 1));
    const a = clip(lo, step > 0 ? 0 : len - 1), b = clip(hi, step > 0 ? len : -1);
    for (let i = a; step > 0 ? i < b : i > b; i += step) out.push(l[i]);
    return typeof o === "string" ? out.join("") : o instanceof Tuple ? new Tuple(out) : out;
  }
  fstr(parts, scope) {
    return parts.map(p => {
      if (typeof p === "string") return p;
      let v = this.eval(p.e, scope);
      if (p.conv === "r") v = repr(v); else if (p.conv === "s") v = text(v);
      return format(v, this.fstr(p.spec, scope));
    }).join("");
  }
}

// incomplete reports whether the program is only waiting for more lines, so
// Enter can start a new one: an open bracket, or a block with nothing in it.
export function incomplete(src) {
  if (/:\s*(#.*)?$/.test(src.split("\n").at(-1))) {
    try { new Parser(src); } catch (e) { return !!e.incomplete; }
    try { new Parser(src).program(); return false; } catch { return true; }
  }
  try { tokenize(src); return false; } catch (e) { return !!e.incomplete || /"""|'''/.test(src) && /never closed/.test(e.message); }
}
