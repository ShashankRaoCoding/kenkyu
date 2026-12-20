// GIF encoder, moved from ryusei: a popularity quantizer and GIF-flavoured
// LZW, no libraries. Each frame gets its own 256-colour palette.

export class GifWriter {
  constructor(w, h) {
    this.w = w; this.h = h;
    this.bytes = [];
    this.put("GIF89a");
    this.u16(w); this.u16(h);
    this.bytes.push(0, 0, 0);                                     // no global palette
    this.bytes.push(0x21, 0xff, 11); this.put("NETSCAPE2.0");     // loop forever
    this.bytes.push(3, 1, 0, 0, 0);
  }
  put(str) { for (const ch of str) this.bytes.push(ch.charCodeAt(0)); }
  u16(v) { this.bytes.push(v & 255, (v >> 8) & 255); }

  frame(rgba, delayCs) {
    const { palette, indices } = quantize(rgba);
    this.bytes.push(0x21, 0xf9, 4, 0x04);                        // graphic control: keep frame
    this.u16(Math.max(2, delayCs));
    this.bytes.push(0, 0);
    this.bytes.push(0x2c); this.u16(0); this.u16(0); this.u16(this.w); this.u16(this.h);
    this.bytes.push(0x87);                                       // local palette, 256 colours
    for (let i = 0; i < 256; i++) this.bytes.push(...(palette[i] || [0, 0, 0]));
    this.bytes.push(8);                                          // LZW minimum code size
    const data = lzw(indices);
    for (let i = 0; i < data.length; i += 255) {
      const block = data.subarray(i, i + 255);
      this.bytes.push(block.length);
      for (const b of block) this.bytes.push(b);
    }
    this.bytes.push(0);
  }
  finish() { this.bytes.push(0x3b); return new Uint8Array(this.bytes); }
}

// Popularity quantizer: bucket colours to 5 bits per channel, keep the 256
// most common buckets, map every bucket to its nearest kept colour.
function quantize(rgba) {
  const counts = new Uint32Array(32768), sums = new Float64Array(32768 * 3);
  const n = rgba.length / 4, keys = new Uint16Array(n);
  for (let i = 0, p = 0; i < n; i++, p += 4) {
    const k = ((rgba[p] >> 3) << 10) | ((rgba[p + 1] >> 3) << 5) | (rgba[p + 2] >> 3);
    keys[i] = k; counts[k]++;
    sums[k * 3] += rgba[p]; sums[k * 3 + 1] += rgba[p + 1]; sums[k * 3 + 2] += rgba[p + 2];
  }
  const used = [];
  for (let k = 0; k < 32768; k++) if (counts[k]) used.push(k);
  used.sort((a, b) => counts[b] - counts[a]);
  const palette = used.slice(0, 256).map(k => [0, 1, 2].map(c => Math.round(sums[k * 3 + c] / counts[k])));
  const map = new Int16Array(32768).fill(-1);
  const indices = new Uint8Array(n);
  for (let i = 0; i < n; i++) {
    const k = keys[i];
    if (map[k] < 0) {
      const r = ((k >> 10) << 3) + 4, g = (((k >> 5) & 31) << 3) + 4, b = ((k & 31) << 3) + 4;
      let best = 0, bd = Infinity;
      palette.forEach(([pr, pg, pb], j) => {
        const d = (pr - r) ** 2 + (pg - g) ** 2 + (pb - b) ** 2;
        if (d < bd) { bd = d; best = j; }
      });
      map[k] = best;
    }
    indices[i] = map[k];
  }
  return { palette, indices };
}

// GIF-flavoured LZW (8-bit symbols, variable code size up to 12 bits).
function lzw(indices) {
  const CLEAR = 256, EOI = 257;
  const out = [];
  let acc = 0, bits = 0, size = 9, next = EOI + 1;
  const emit = code => {
    acc |= code << bits; bits += size;
    while (bits >= 8) { out.push(acc & 255); acc >>>= 8; bits -= 8; }
  };
  let dict = new Map();
  emit(CLEAR);
  let prefix = indices[0];
  for (let i = 1; i < indices.length; i++) {
    const k = indices[i], key = (prefix << 8) | k;
    const hit = dict.get(key);
    if (hit !== undefined) { prefix = hit; continue; }
    emit(prefix);
    if (next === 4096) {
      emit(CLEAR);
      dict = new Map(); size = 9; next = EOI + 1;
    } else {
      if (next >= 1 << size) size++;
      dict.set(key, next++);
    }
    prefix = k;
  }
  emit(prefix);
  emit(EOI);
  if (bits > 0) out.push(acc & 255);
  return new Uint8Array(out);
}
