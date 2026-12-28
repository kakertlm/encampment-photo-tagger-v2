"use strict";
// Reads and writes the photo details inside JPEG files, following the same
// field list as the Windows app. The picture data itself is never decoded or
// changed: a copy is a new header followed by the original's remaining bytes.
const Jpeg = (() => {
  const EXIF = "Exif\0\0", XMP = "http://ns.adobe.com/xap/1.0/\0", PS = "Photoshop 3.0\0";
  const MAX_PAYLOAD = 65533;
  const utf8 = new TextEncoder();
  const bytes = (s) => Uint8Array.from(s, (c) => c.charCodeAt(0));
  const startsWith = (b, s) => b.length >= s.length && [...s].every((c, i) => b[i] === c.charCodeAt(0));
  const concat = (parts) => {
    const out = new Uint8Array(parts.reduce((n, p) => n + p.length, 0));
    let at = 0;
    for (const p of parts) { out.set(p, at); at += p.length; }
    return out;
  };
  const text = (b) => {
    try { return new TextDecoder("utf-8", { fatal: true }).decode(b); } catch { return new TextDecoder("windows-1252").decode(b); }
  };
  const clean = (s) => s.replace(/\0+$/, "").trim();

  // ---------- segments ----------
  // Returns the segments before the image data, and where the rest starts.
  async function split(file) {
    let size = 128 * 1024;
    for (;;) {
      const b = new Uint8Array(await file.slice(0, size).arrayBuffer());
      const whole = b.length >= file.size;
      if (b.length < 4 || b[0] !== 0xff || b[1] !== 0xd8) throw new Error("this isn’t a valid JPEG photo");
      const segs = [];
      let at = 2;
      for (;;) {
        if (at + 4 > b.length) break;
        const m = b[at + 1];
        if (b[at] !== 0xff || m < 0xc0 || (m >= 0xd0 && m <= 0xd9) || m === 0xff) throw new Error("this photo is damaged");
        if (m < 0xe0 || m === 0xfe) return { segs, rest: at };
        const end = at + 2 + ((b[at + 2] << 8) | b[at + 3]);
        if (end < at + 4) throw new Error("this photo is damaged");
        if (end > b.length) break;
        segs.push({ marker: m, raw: b.subarray(at, end), data: b.subarray(at + 4, end) });
        at = end;
      }
      if (whole) throw new Error("this photo is damaged");
      size *= 4;
    }
  }
  const is = (s, marker, header) => s.marker === marker && startsWith(s.data, header);
  function segment(marker, payload) {
    if (payload.length > MAX_PAYLOAD) throw new Error("this photo has no room for more details");
    const n = payload.length + 2;
    return concat([Uint8Array.of(0xff, marker, n >> 8, n & 255), payload]);
  }

  // ---------- EXIF ----------
  // Edited by adding to the end of the block: nothing already in it moves, so
  // maker notes and previews stay valid.
  const BYTE = 1, ASCII = 2, SHORT = 3, LONG = 4, RATIONAL = 5, UNDEFINED = 7;
  const SIZES = [0, 1, 1, 2, 4, 8, 1, 1, 2, 4, 8, 4, 8, 4];

  class Tiff {
    constructor(block) {
      this.b = new Uint8Array(block); // a copy
      const mark = String.fromCharCode(...this.b.subarray(0, 2));
      this.le = mark === "II";
      this.v = new DataView(this.b.buffer);
      if (this.b.length < 8 || (!this.le && mark !== "MM") || this.v.getUint16(2, this.le) !== 42) throw new Error("its camera details are damaged");
    }
    static empty() { return new Tiff(Uint8Array.of(0x4d, 0x4d, 0, 42, 0, 0, 0, 0)); }
    u16(at) { return this.v.getUint16(at, this.le); }
    u32(at) { return this.v.getUint32(at, this.le); }
    num(size, n) {
      const d = new DataView(new ArrayBuffer(size));
      size === 2 ? d.setUint16(0, n, this.le) : d.setUint32(0, n, this.le);
      return new Uint8Array(d.buffer);
    }
    // Entries are {tag, type, count, raw (4 bytes) | value}.
    dir(at) {
      if (at < 8 || at + 2 > this.b.length) throw new Error("its camera details are damaged");
      const n = this.u16(at), end = at + 2 + n * 12;
      if (n > 500 || end > this.b.length) throw new Error("its camera details are damaged");
      const entries = [];
      for (let i = at + 2; i < end; i += 12) {
        const tag = this.u16(i);
        if (entries.some((e) => e.tag === tag)) continue;
        entries.push({ tag, type: this.u16(i + 2), count: this.u32(i + 4), raw: this.b.slice(i + 8, i + 12) });
      }
      return { entries: entries.sort((x, y) => x.tag - y.tag), next: end + 4 <= this.b.length ? this.u32(end) : 0 };
    }
    root() { return this.dir(this.u32(4)); }
    pointer(e) { return new DataView(e.raw.buffer).getUint32(0, this.le); }
    // The bytes an entry's value occupies, or null when it points nowhere.
    data(e) {
      const size = (SIZES[e.type] || 0) * e.count;
      if (!size) return null;
      if (size <= 4) return e.raw.subarray(0, size);
      const at = this.pointer(e);
      return at < 8 || at + size > this.b.length ? null : this.b.subarray(at, at + size);
    }
    // Clears a replaced value, so text the user changed doesn't linger.
    wipe(e) { if ((SIZES[e.type] || 0) * e.count > 4) this.data(e)?.fill(0); }
    set(entries, tag, type, value, count = value?.length / SIZES[type]) {
      const old = entries.findIndex((e) => e.tag === tag);
      if (old >= 0) this.wipe(entries.splice(old, 1)[0]);
      if (!value) return;
      const at = entries.findIndex((e) => e.tag > tag);
      entries.splice(at < 0 ? entries.length : at, 0, { tag, type, count, value });
    }
    append(part) {
      this.b = concat([this.b, new Uint8Array(this.b.length % 2), part]);
      this.v = new DataView(this.b.buffer);
      return this.b.length - part.length;
    }
    write(entries, next) {
      const rows = entries.map((e) => {
        let raw = e.raw;
        if (e.value) {
          raw = new Uint8Array(4);
          if (e.value.length <= 4) raw.set(e.value);
          else raw = this.num(4, this.append(e.value));
        }
        return concat([this.num(2, e.tag), this.num(2, e.type), this.num(4, e.count), raw]);
      });
      return this.append(concat([this.num(2, entries.length), ...rows, this.num(4, next)]));
    }
  }

  function utf16(s, le) {
    const d = new DataView(new ArrayBuffer(s.length * 2));
    for (let i = 0; i < s.length; i++) d.setUint16(i * 2, s.charCodeAt(i), le);
    return new Uint8Array(d.buffer);
  }
  const ascii = (s) => (s ? concat([utf8.encode(s), new Uint8Array(1)]) : null);
  const xp = (s) => (s ? concat([utf16(s, true), new Uint8Array(2)]) : null);

  function writeExif(block, f, jfif) {
    // Damaged camera details no program could read are left out of the copy, so
    // that one bad pointer doesn't stop the photo being saved.
    let t, root0;
    try { if (block) { t = new Tiff(block); root0 = t.root(); } } catch { block = null; }
    if (!block) { t = Tiff.empty(); root0 = { entries: [], next: 0 }; }
    const { entries: main, next } = root0;
    if (!block) {
      const ratio = (n) => concat([t.num(4, n), t.num(4, 1)]);
      const [unit, x, y] = jfif && jfif.data[7] ? [jfif.data[7] + 1, (jfif.data[8] << 8) | jfif.data[9], (jfif.data[10] << 8) | jfif.data[11]] : [2, 72, 72];
      t.set(main, 0x011a, RATIONAL, ratio(x));
      t.set(main, 0x011b, RATIONAL, ratio(y));
      t.set(main, 0x0128, SHORT, t.num(2, unit));
      t.set(main, 0x0213, SHORT, t.num(2, 1));
    }
    let at = main.find((e) => e.tag === 0x8769), sub = { entries: [], next: 0 };
    try { if (at) sub = t.dir(t.pointer(at)); } catch { main.splice(main.indexOf(at), 1); at = undefined; }
    if (!at) { // the entries the EXIF standard requires
      t.set(sub.entries, 0x9000, UNDEFINED, bytes("0232"));
      t.set(sub.entries, 0x9101, UNDEFINED, Uint8Array.of(1, 2, 3, 0));
      t.set(sub.entries, 0xa000, UNDEFINED, bytes("0100"));
      t.set(sub.entries, 0xa001, SHORT, t.num(2, 0xffff));
    }
    t.set(main, 0x010e, ASCII, ascii(f.caption));
    t.set(main, 0x013b, ASCII, ascii(f.who));
    t.set(main, 0x8298, ASCII, ascii(f.copyright));
    t.set(main, 0x9c9b, BYTE, xp(f.title));
    t.set(main, 0x9c9c, BYTE, xp(f.comments));
    t.set(main, 0x9c9d, BYTE, xp(f.who));
    t.set(main, 0x9c9e, BYTE, xp(f.tags.join(";")));
    t.set(main, 0x9c9f, BYTE, xp(f.title));
    t.set(sub.entries, 0x9286, UNDEFINED, !f.comments ? null
      : /^[\x00-\x7e]*$/.test(f.comments) ? concat([bytes("ASCII\0\0\0"), bytes(f.comments)])
      : concat([bytes("UNICODE\0"), utf16(f.comments, t.le)]));
    if (f.taken) t.set(sub.entries, 0x9003, ASCII, ascii(f.taken));
    if (f.stripGPS) {
      const gps = main.findIndex((e) => e.tag === 0x8825);
      if (gps >= 0) {
        const start = t.pointer(main[gps]), dir = t.dir(start);
        dir.entries.forEach((e) => t.wipe(e));
        t.b.fill(0, start, start + 2 + t.u16(start) * 12);
        main.splice(gps, 1);
      }
    }
    // In place, not replaced, so the directory it points to isn't wiped.
    const subAt = t.write(sub.entries, sub.next);
    if (at) Object.assign(at, { raw: t.num(4, subAt) });
    else t.set(main, 0x8769, LONG, t.num(4, subAt));
    const root = t.write(main, next); // replaces t.v, so it has to finish first
    t.v.setUint32(4, root, t.le);
    return t.b;
  }

  function readExif(block, out) {
    const t = new Tiff(block);
    const main = t.root().entries;
    const get = (list, tag) => { const e = list.find((x) => x.tag === tag); return e && t.data(e); };
    const str = (list, tag) => { const d = get(list, tag); return d ? clean(text(d)) : ""; };
    const at = main.find((e) => e.tag === 0x8769);
    let sub = [];
    try { if (at) sub = t.dir(t.pointer(at)).entries; } catch { /* the rest is still useful */ }
    out.exifCaption = str(main, 0x010e);
    const kw = get(main, 0x9c9e);
    out.exifTags = kw ? clean(new TextDecoder("utf-16le").decode(kw)).split(";") : [];
    out.taken = exifTime(str(sub, 0x9003)) || exifTime(str(sub, 0x9004));
    out.subsec = str(sub, 0x9291);
  }
  function exifTime(s) {
    const m = /^(\d{4}):(\d\d):(\d\d) (\d\d):(\d\d):(\d\d)/.exec(s);
    if (!m || +m[1] <= 1990) return "";
    const iso = `${m[1]}-${m[2]}-${m[3]}T${m[4]}:${m[5]}:${m[6]}`;
    const d = new Date(iso + "Z");
    return isNaN(d) || d.toISOString().slice(0, 19) !== iso ? "" : iso;
  }

  // ---------- XMP ----------
  const RDF = "http://www.w3.org/1999/02/22-rdf-syntax-ns#", DC = "http://purl.org/dc/elements/1.1/";
  const PSNS = "http://ns.adobe.com/photoshop/1.0/", IPTCNS = "http://iptc.org/std/Iptc4xmpCore/1.0/xmlns/";
  const EXIFNS = "http://ns.adobe.com/exif/1.0/", XMLNS = "http://www.w3.org/2000/xmlns/", XML = "http://www.w3.org/XML/1998/namespace";
  const BLANK = `<x:xmpmeta xmlns:x="adobe:ns:meta/"><rdf:RDF xmlns:rdf="${RDF}"><rdf:Description rdf:about=""/></rdf:RDF></x:xmpmeta>`;

  function parseXmp(data) {
    let s = data ? text(data) : BLANK;
    const m = /<(\w+:)?(xmpmeta|xapmeta)[\s>][\s\S]*<\/\1\2>/.exec(s) || /<(\w+:)?RDF[\s>][\s\S]*<\/\1RDF>/.exec(s);
    const doc = m && new DOMParser().parseFromString(m[0], "application/xml");
    const rdf = doc && !doc.querySelector("parsererror") && doc.getElementsByTagNameNS(RDF, "RDF")[0];
    if (!rdf) throw new Error("its existing caption details are damaged");
    return { doc, rdf, nodes: () => [...rdf.children].filter((e) => e.namespaceURI === RDF && e.localName === "Description") };
  }
  function writeXmp(data, f) {
    const { doc, rdf, nodes } = parseXmp(data);
    if (!nodes().length) {
      const d = doc.createElementNS(RDF, "rdf:Description");
      d.setAttributeNS(RDF, "rdf:about", "");
      rdf.append(d);
    }
    const home = nodes()[0];
    const remove = (ns, match) => {
      for (const d of nodes()) {
        for (const e of [...d.children]) if (e.namespaceURI === ns && match(e.localName)) e.remove();
        for (const a of [...d.attributes]) if (a.namespaceURI === ns && match(a.localName)) d.removeAttributeNode(a);
      }
    };
    const put = (ns, name, list, values) => {
      const local = name.split(":")[1];
      remove(ns, (n) => n === local);
      values = values.filter(Boolean);
      if (!values.length) return;
      home.setAttributeNS(XMLNS, "xmlns:" + name.split(":")[0], ns);
      const e = doc.createElementNS(ns, name);
      if (!list) e.textContent = values[0];
      else {
        const box = doc.createElementNS(RDF, "rdf:" + list);
        for (const v of values) {
          const li = doc.createElementNS(RDF, "rdf:li");
          if (list === "Alt") li.setAttributeNS(XML, "xml:lang", "x-default");
          li.textContent = v;
          box.append(li);
        }
        e.append(box);
      }
      home.append(e);
    };
    put(DC, "dc:title", "Alt", [f.title]);
    put(DC, "dc:description", "Alt", [f.caption]);
    put(DC, "dc:creator", "Seq", [f.who]);
    put(DC, "dc:rights", "Alt", [f.copyright]);
    put(DC, "dc:subject", "Bag", f.tags);
    put(PSNS, "photoshop:Headline", "", [f.title]);
    put(IPTCNS, "Iptc4xmpCore:Location", "", [f.comments]);
    if (f.stripGPS) remove(EXIFNS, (n) => n.startsWith("GPS"));
    const body = new XMLSerializer().serializeToString(doc.documentElement);
    return utf8.encode(`<?xpacket begin="\uFEFF" id="W5M0MpCehiHzreSzNTczkc9d"?>\n${body}\n<?xpacket end="w"?>`);
  }
  function readXmp(data, out) {
    const { nodes } = parseXmp(data);
    const list = (local) => {
      for (const d of nodes()) {
        const e = [...d.children].find((x) => x.namespaceURI === DC && x.localName === local);
        if (e) {
          const li = [...e.getElementsByTagNameNS(RDF, "li")];
          li.sort((a, b) => (b.getAttributeNS(XML, "lang") === "x-default") - (a.getAttributeNS(XML, "lang") === "x-default"));
          return li.length ? li.map((x) => x.textContent.trim()) : [e.textContent.trim()];
        }
        const a = d.getAttributeNS(DC, local);
        if (a) return [a.trim()];
      }
      return [];
    };
    out.xmpCaption = list("description")[0] || "";
    out.xmpTags = list("subject");
  }

  // ---------- IPTC, inside Photoshop's block ----------
  function resources(data) {
    const out = [];
    for (let at = 0; at + 12 <= data.length;) {
      const nameEnd = at + 7 + data[at + 6] + ((data[at + 6] + 1) % 2);
      const size = nameEnd + 4 <= data.length ? new DataView(data.buffer, data.byteOffset + nameEnd, 4).getUint32(0) : Infinity;
      const end = nameEnd + 4 + size;
      if (end > data.length || !/^(8BIM|PHUT|DCSR|AgHg|MeSa)$/.test(String.fromCharCode(...data.subarray(at, at + 4)))) throw new Error("its existing caption details are damaged");
      out.push({ id: (data[at + 4] << 8) | data[at + 5], head: data.subarray(at, nameEnd), data: data.subarray(nameEnd + 4, end) });
      at = end + (size % 2);
    }
    return out;
  }
  function records(data) {
    const out = [];
    for (let at = 0; at + 5 <= data.length && data[at] === 0x1c;) {
      const n = (data[at + 3] << 8) | data[at + 4];
      if (n & 0x8000 || at + 5 + n > data.length) throw new Error("its existing caption details are damaged");
      out.push({ key: data[at + 1] * 1000 + data[at + 2], data: data.subarray(at + 5, at + 5 + n) });
      at += 5 + n;
    }
    return out;
  }
  // Cuts at IPTC's length limit without splitting a character.
  function limit(s, max) {
    const b = utf8.encode(s);
    let n = Math.min(b.length, max);
    while (n < b.length && n > 0 && (b[n] & 0xc0) === 0x80) n--;
    return b.subarray(0, n);
  }
  const UTF8_MARK = "\x1b%G";
  function writeIptc(data, f) {
    const all = data ? resources(data) : [];
    const old = all.filter((r) => r.id === 0x0404).flatMap((r) => records(r.data));
    const replaced = new Set([1090, 2005, 2025, 2080, 2092, 2105, 2116, 2120]);
    const list = old.filter((r) => !replaced.has(r.key));
    // Other text already there has to match the character set declared below.
    if (!old.some((r) => r.key === 1090 && startsWith(r.data, UTF8_MARK)))
      for (const r of list) if (r.key > 2000 && r.key < 2200 && r.data.some((c) => c > 127)) r.data = utf8.encode(text(r.data));
    const add = (key, value, max) => { if (value) list.push({ key, data: limit(value, max) }); };
    if (!list.some((r) => r.key === 1000)) list.push({ key: 1000, data: Uint8Array.of(0, 4) });
    if (!list.some((r) => r.key === 2000)) list.push({ key: 2000, data: Uint8Array.of(0, 4) });
    list.push({ key: 1090, data: bytes(UTF8_MARK) });
    add(2005, f.title, 64);
    for (const t of f.tags) add(2025, t, 64);
    add(2080, f.who, 32);
    if (utf8.encode(f.comments).length <= 32) add(2092, f.comments, 32); // the full text is in XMP
    add(2105, f.title, 256);
    add(2116, f.copyright, 128);
    add(2120, f.caption, 2000);
    list.sort((a, b) => a.key - b.key);
    const iptc = concat(list.flatMap(({ key, data: d }) => [Uint8Array.of(0x1c, Math.floor(key / 1000), key % 1000, d.length >> 8, d.length & 255), d]));
    // 0x0425 is a checksum of the old IPTC; without it, readers trust both copies.
    const keep = all.filter((r) => r.id !== 0x0404 && r.id !== 0x0425);
    const parts = [{ head: concat([bytes("8BIM"), Uint8Array.of(4, 4, 0, 0)]), data: iptc }, ...keep].flatMap((r) => {
      const n = new Uint8Array(4);
      new DataView(n.buffer).setUint32(0, r.data.length);
      return [r.head, n, r.data, new Uint8Array(r.data.length % 2)];
    });
    return concat(parts);
  }
  function readIptc(data, out) {
    const list = resources(data).filter((r) => r.id === 0x0404).flatMap((r) => records(r.data));
    const get = (key) => list.filter((r) => r.key === key).map((r) => clean(text(r.data)));
    out.iptcCaption = get(2120)[0] || "";
    out.iptcTags = get(2025);
  }

  // ---------- whole files ----------
  function sort(segs) {
    const s = { head: [], tail: [], ps: [] };
    for (const x of segs) {
      if (is(x, 0xe1, EXIF) && !s.exif) s.exif = x.data.subarray(EXIF.length);
      else if (is(x, 0xe1, XMP) && !s.xmp) s.xmp = x.data.subarray(XMP.length);
      else if (is(x, 0xed, PS)) s.ps.push(x.data.subarray(PS.length));
      else if (is(x, 0xe0, "JFIF\0") && !s.tail.length) { s.head.push(x.raw); s.jfif = x; }
      else {
        // Offsets in this block are measured from itself to previews after the
        // photo, so everything that changes size is written ahead of it.
        s.tail.push(x.raw);
      }
    }
    s.ps = s.ps.length ? concat(s.ps) : null;
    return s;
  }

  // What the file already says, with the same order of preference as the Windows app.
  async function read(file) {
    const s = sort((await split(file)).segs);
    const out = {};
    const attempt = (fn, data) => { try { if (data) fn(data, out); } catch { /* shown again if saving fails */ } };
    attempt(readExif, s.exif);
    attempt(readXmp, s.xmp);
    attempt(readIptc, s.ps);
    return {
      caption: out.xmpCaption || out.iptcCaption || out.exifCaption || "",
      keywords: [...(out.xmpTags?.length ? out.xmpTags : out.iptcTags || []), ...(out.exifTags || [])],
      taken: out.taken || "", subsec: out.subsec || "",
    };
  }

  // Returns the finished copy without loading the picture into memory.
  async function write(file, fields) {
    const { segs, rest } = await split(file);
    const end = new Uint8Array(await file.slice(-12).arrayBuffer());
    if (startsWith(end, "AXS") || [0xa1, 0xb2, 0xc3, 0xd4].every((c, i) => end[i + 8] === c))
      throw new Error("it was captioned in another program in a way the web version can’t update");
    const mpf = segs.findIndex((s) => is(s, 0xe2, "MPF\0"));
    if (mpf >= 0 && segs.slice(mpf).some((s) => is(s, 0xe1, EXIF) || is(s, 0xe1, XMP) || is(s, 0xed, PS)))
      throw new Error("its built-in preview is stored in an unusual place");
    const s = sort(segs);
    const ps = writeIptc(s.ps, fields), psParts = [];
    for (let at = 0; at < ps.length; at += MAX_PAYLOAD - PS.length)
      psParts.push(segment(0xed, concat([bytes(PS), ps.subarray(at, at + MAX_PAYLOAD - PS.length)])));
    const header = [
      Uint8Array.of(0xff, 0xd8), ...s.head,
      segment(0xe1, concat([bytes(EXIF), writeExif(s.exif, fields, s.jfif)])),
      segment(0xe1, concat([bytes(XMP), writeXmp(s.xmp, fields)])),
      ...psParts, ...s.tail,
    ];
    return new Blob([...header, file.slice(rest)], { type: "image/jpeg" });
  }
  return { read, write };
})();
