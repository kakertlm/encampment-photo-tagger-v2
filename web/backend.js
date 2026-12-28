"use strict";
// Does in the browser what the Windows app's Go program does: opens the folder,
// remembers the work, names the copies and writes them. Nothing here uses the
// network, and the page's security policy forbids it.
const Backend = (() => {
  const OUTPUT = "Tagged Photos", OLD_OUTPUT = "To Upload", ARRIVAL = "D0";
  const lower = (s) => s.toLowerCase();
  const extOf = (name) => (/\.[^.]*$/.exec(name) || [""])[0];
  const stem = (name) => name.slice(0, name.length - extOf(name).length);
  // How the app behaves on this computer. "past" holds earlier names of the
  // folder for copies, so copies in them are never taken for new photos.
  const APP = { theme: "system", advance: false, gap: 20, captionTips: true, folder: OUTPUT, past: [] };
  const isOutput = (name) => [OUTPUT, OLD_OUTPUT, L.settings.app.folder, ...L.settings.app.past].some((x) => lower(x) === lower(name));
  let notify = () => {};

  const L = { settings: null, numbers: {}, dir: null, folder: "", out: null, outFolder: OUTPUT, outName: "", photos: [], ignored: 0, busy: false, stop: false };

  // ---------- what is remembered on this device ----------
  let db;
  const request = (r) => new Promise((ok, no) => { r.onsuccess = () => ok(r.result); r.onerror = () => no(r.error); });
  async function store(mode) {
    if (!db) {
      const r = indexedDB.open("EncampmentPhotoTagger", 1);
      r.onupgradeneeded = () => r.result.createObjectStore("kv");
      db = await request(r);
    }
    return db.transaction("kv", mode).objectStore("kv");
  }
  const load = async (key) => request((await store("readonly")).get(key));
  const keep = async (key, value) => request((await store("readwrite")).put(value, key));
  // Web pages aren't told where a folder is, so photos are recognised by name,
  // size and date as well, in case two folders share a name.
  const recordKey = (p) => `${p.rel}|${p.size}|${p.modified}`;
  async function keepSession() {
    const old = await load("session:" + L.folder);
    const photos = old?.photos || {};
    for (const p of L.photos) photos[recordKey(p)] = { edit: p.edit, output: p.output, print: p.print };
    await keep("session:" + L.folder, { day: L.settings.day, photos });
  }

  // ---------- rules, as in the Windows app ----------
  function mergeTags(...lists) {
    const seen = new Set(), out = [];
    for (const t of lists.flat()) {
      const s = (t || "").replaceAll(";", " ").split(/\s+/).filter(Boolean).join(" ");
      if (s && !seen.has(lower(s))) { seen.add(lower(s)); out.push(s); }
    }
    return out;
  }
  const JUNK = /^(olympus digital camera|sony dsc|samsung( camera pictures)?|digital camera|minolta digital camera|kodak digital still camera|default|dcim\\.*)$/i;
  const person = (p) => L.settings.photographers.find((x) => x.number === (p.edit.photographer || L.settings.current));
  const dayIndex = (code, s = L.settings) => s.days.findIndex((d) => d.code === code);
  function day(p) {
    const code = p.edit.day || L.settings.day;
    if (code) return dayIndex(code) >= 0 ? code : "";
    const at = p.taken || p.edit.taken;
    if (!at || !L.settings.arrival) return "";
    const n = Math.round((Date.parse(at.slice(0, 10)) - Date.parse(L.settings.arrival)) / 864e5);
    return L.settings.days[dayIndex(ARRIVAL) + n]?.code || "";
  }
  const prefix = (p) => `${L.settings.year}-${L.settings.code}-${day(p)}-P${person(p).number}-`;
  const problem = (p) => (!person(p) ? "no photographer chosen" : L.settings.rename && !day(p) ? "no event day. Choose the day, or give it a date during the event" : "");
  // Only photos given an activity, a flight or group, or a typed tag are saved.
  function wanted(p) {
    const has = (list, t) => (list || []).some((x) => lower(x) === lower(t));
    const s = L.settings, tags = [...(p.edit.tags || []), ...p.keywords.filter((k) => !has(p.edit.removed, k))];
    return !p.edit.skip && tags.some((t) => !has(s.baseTags, t) && (has(p.edit.tags, t) || has(s.activities, t) || has(s.units, t)));
  }
  function cameraNumber(name) {
    const m = /(\d+)\D*$/.exec(stem(name).replace(/([ _-]*(\(\d+\)|copy|edit(ed)?))+$/i, ""));
    return m && [4, 5, 7].includes(m[1].length) ? +m[1].slice(-4) : 0;
  }
  const identity = (p) => `${lower(p.name)}|${p.taken}|${p.size}`;
  function fields(p) {
    const s = L.settings, gone = new Set((p.edit.removed || []).map(lower));
    return {
      title: s.title, caption: (p.edit.caption ?? p.caption).replaceAll("\r\n", "\n").trim(), who: person(p).name, copyright: s.copyright, comments: s.comments,
      tags: mergeTags(s.baseTags, p.edit.tags || [], p.keywords.filter((k) => !gone.has(lower(k)))),
      taken: !p.taken && p.edit.taken ? p.edit.taken.replaceAll("-", ":").replace("T", " ") + ":00" : "",
      stripGPS: s.stripGPS,
    };
  }
  // Changes whenever a saved copy would come out differently.
  function printOf(p) {
    if (problem(p)) return "";
    const text = JSON.stringify([p.size, p.modified, L.settings.rename ? prefix(p) : "", fields(p)]);
    let a = 0xdeadbeef, b = 0x41c6ce57;
    for (let i = 0; i < text.length; i++) {
      a = Math.imul(a ^ text.charCodeAt(i), 2654435761);
      b = Math.imul(b ^ text.charCodeAt(i), 1597334677);
    }
    return (a >>> 0).toString(36) + (b >>> 0).toString(36);
  }
  const saved = (p) => wanted(p) && !!p.output && p.print !== "" && p.print === printOf(p);

  function view() {
    return {
      settings: structuredClone(L.settings), version: JSON.parse(document.getElementById("version-data").textContent), folder: L.folder, output: L.dir ? L.outName : "", ignored: L.ignored, removable: false,
      photos: L.photos.map((p) => ({ id: p.id, rel: p.rel, taken: p.taken, caption: p.caption, keywords: p.keywords, edit: structuredClone(p.edit), output: p.output, saved: saved(p) })),
    };
  }

  // Runs fn over the list, a few at a time.
  async function each(list, width, fn) {
    let at = 0;
    await Promise.all(Array.from({ length: Math.min(width, list.length) }, async () => { while (at < list.length) await fn(list[at++]); }));
  }

  // ---------- opening ----------
  async function pick(options) {
    if (!window.showDirectoryPicker) throw new Error("This browser can’t open folders. Use Chrome on a Chromebook, Windows PC or Mac.");
    try { return await showDirectoryPicker({ mode: "readwrite", ...options }); } catch (e) {
      if (e.name === "AbortError") return null;
      throw new Error("Chrome didn’t allow that folder. Try again and press Allow when it asks.");
    }
  }
  async function scan(dir, path, found) {
    const subs = [];
    for await (const h of dir.values()) {
      if (h.name.startsWith(".") || h.name.startsWith("$")) continue;
      if (h.kind === "directory") { if (!isOutput(h.name)) subs.push(h); }
      else if (/\.jpe?g$/i.test(h.name)) found.files.push({ handle: h, name: h.name, rel: path + h.name });
      else if (!/\.crswap$/i.test(h.name)) found.ignored++;
    }
    for (const h of subs) try { await scan(h, `${path}${h.name}/`, found); } catch { /* an unreadable subfolder shouldn't block the rest */ }
  }
  async function open() {
    if (L.busy) throw new Error("Wait for the current job to finish first.");
    const dir = await pick({ id: "photos" });
    if (!dir) return { cancelled: true };
    const found = { files: [], ignored: 0 };
    await scan(dir, "", found);
    let done = 0;
    await each(found.files, 6, async (p) => {
      Object.assign(p, { size: 0, modified: 0, taken: "", subsec: "", caption: "", keywords: [], edit: {}, output: "", print: "" });
      try {
        const f = await p.handle.getFile();
        p.size = f.size; p.modified = f.lastModified;
        const m = await Jpeg.read(f);
        Object.assign(p, { taken: m.taken, subsec: m.subsec, caption: JUNK.test(m.caption) ? "" : m.caption, keywords: mergeTags(m.keywords) });
      } catch { /* a damaged photo is listed, and explained when it can't be saved */ }
      notify("reading", { done: ++done, total: found.files.length });
    });
    const order = (a, b) => (a < b ? -1 : a > b ? 1 : 0);
    found.files.sort((a, b) => !a.taken - !b.taken || order(a.taken, b.taken) || order(a.subsec, b.subsec) || order(a.rel, b.rel));
    const session = await load("session:" + dir.name);
    const outFolder = L.settings.app.folder;
    const names = await listing(await existing(dir, outFolder));
    found.files.forEach((p, id) => {
      p.id = id;
      const r = session?.photos[recordKey(p)];
      if (!r) return;
      p.edit = r.edit;
      if (r.output && names.has(lower(r.output))) { p.output = r.output; p.print = r.print; }
    });
    clearPictures();
    Object.assign(L, { dir, folder: dir.name, out: null, outFolder, outName: `${dir.name}/${outFolder}`, photos: found.files, ignored: found.ignored });
    L.settings.day = dayIndex(session?.day) >= 0 ? session.day : "";
    return view();
  }
  const existing = async (dir, name) => { try { return await dir.getDirectoryHandle(name); } catch { return null; } };
  async function listing(dir) {
    const names = new Set();
    if (dir) for await (const name of dir.keys()) names.add(lower(name));
    return names;
  }
  async function chooseOutput() {
    if (L.busy) throw new Error("Wait for the current job to finish first.");
    const dir = await pick({ id: "copies" });
    if (!dir) return { cancelled: true };
    if (await dir.isSameEntry(L.dir)) throw new Error("Choose a different folder from the originals, so they stay untouched.");
    const inside = await L.dir.resolve(dir);
    if (inside && inside.join("/") !== L.outFolder) throw new Error("Choose a folder outside the one with the originals.");
    L.out = dir;
    L.outName = inside ? `${L.folder}/${L.outFolder}` : dir.name;
    for (const p of L.photos) p.output = p.print = "";
    await keepSession();
    return view();
  }

  const mergeNames = (list, name) => (list.some((x) => lower(x) === lower(name)) ? list : [...list, name]);
  async function clear() {
    if (L.busy) throw new Error("Wait for the current job to finish first.");
    await request((await store("readwrite")).clear());
  }

  // ---------- changes ----------
  async function putSettings(s) {
    s = structuredClone(s);
    s.title = s.title.trim(); s.year = s.year.trim(); s.code = s.code.trim().toUpperCase();
    if (/[\\/:*?"<>|]/.test(s.year + s.code)) throw new Error('The year and code go into file names, so they can’t contain \\ / : * ? " < > |');
    if (s.rename && (!s.year || !s.code)) throw new Error("Renaming needs a year and an event code.");
    const seen = new Set();
    for (const p of s.photographers) {
      if (p.number < 1 || !p.name.trim() || seen.has(p.number)) throw new Error(`Each photographer needs a name and a number of their own (check P${p.number}).`);
      seen.add(p.number);
    }
    for (const d of s.days) if (!d.code || /[\\/:*?"<>|. ]/.test(d.code)) throw new Error(`Each day needs a short code that works in a file name (check “${d.code}”).`);
    if (s.days.filter((d) => d.code === ARRIVAL).length !== 1) throw new Error(`Keep exactly one ${ARRIVAL} line, because it marks arrival day.`);
    if (dayIndex(s.day, s) < 0) s.day = "";
    for (const k of ["baseTags", "activities", "units"]) s[k] = mergeTags(s[k]);
    const was = L.settings.app;
    s.app.folder = s.app.folder.trim();
    if (!s.app.folder || /[\\/:*?"<>|\x00-\x1f]|^\.|\.$|^\$|^(con|prn|aux|nul|com\d|lpt\d)$/i.test(s.app.folder)) throw new Error('The folder for saved copies needs a name that works on every computer, without \\ / : * ? " < > | or a dot at either end.');
    s.app.past = mergeNames(was.past, was.folder).filter((x) => lower(x) !== lower(s.app.folder));
    L.settings = s;
    await keep("settings", { ...s, day: "" });
    if (L.dir) await keepSession();
    return view();
  }
  async function putEdits({ folder, edits }) {
    if (folder !== L.folder) throw new Error("A different folder is open now.");
    const result = {};
    for (const [id, e] of Object.entries(edits)) {
      const p = L.photos[id];
      p.edit = { ...structuredClone(e), tags: mergeTags(e.tags || []), taken: p.taken ? "" : e.taken || "" };
      result[id] = saved(p);
    }
    await keepSession();
    return { saved: result };
  }

  // ---------- saving ----------
  function reason(e) {
    if (e.name === "QuotaExceededError") return "this device is out of space";
    if (e.name === "NotFoundError") return "the photo or folder has been moved or removed";
    if (e.name === "NotAllowedError" || e.name === "NoModificationAllowedError") return "Chrome isn’t allowed to save there. Open the folder again and allow changes";
    if (e.name === "NotReadableError") return "the photo couldn’t be read";
    return e.message;
  }
  async function save() {
    if (L.busy || !L.dir) throw new Error("Open a folder first, or wait for the current job to finish.");
    L.busy = true; L.stop = false;
    const started = performance.now();
    const res = { saved: 0, unchanged: 0, removed: 0, stopped: false, failures: [], output: L.outName };
    try {
      const out = L.out || (await L.dir.getDirectoryHandle(L.outFolder, { create: true }).catch((e) => { throw new Error(`Couldn’t create the “${L.outFolder}” folder: ${reason(e)}.`); }));
      const jobs = await plan(out, res);
      await keep("numbers", L.numbers);
      await keepSession();
      let done = 0;
      await each(jobs, 3, async (j) => {
        if (L.stop) { res.stopped = true; return; }
        try {
          await writeCopy(j, out);
          res.saved++;
          j.photo.print = j.print;
        } catch (e) { res.failures.push({ id: j.photo.id, reason: reason(e) }); }
        notify("saving", { done: ++done, total: jobs.length });
      });
      await keepSession();
    } finally { L.busy = false; }
    res.seconds = (performance.now() - started) / 1000;
    return { result: res };
  }
  async function writeCopy(j, out) {
    const copy = await Jpeg.write(await j.photo.handle.getFile(), j.fields);
    const target = await out.getFileHandle(j.target, { create: true });
    let w;
    try {
      w = await target.createWritable();
      await w.write(copy);
      await w.close(); // the finished file only appears now
    } catch (e) {
      await w?.abort().catch(() => {});
      if (!j.replaces) await out.removeEntry(j.target).catch(() => {}); // don't leave an empty photo to upload
      throw e;
    }
  }
  // Names every copy and lists the photos that need writing.
  async function plan(out, res) {
    const onDisk = await listing(out);
    const taken = new Set([...onDisk].map(stem));
    const { rename } = L.settings;
    const remove = async (p) => {
      try { await out.removeEntry(p.output); } catch (e) { if (e.name !== "NotFoundError") throw e; }
      onDisk.delete(lower(p.output));
      p.output = p.print = "";
    };
    const todo = [];
    for (const p of L.photos) {
      if (!wanted(p)) {
        if (!p.output) continue;
        // The copy would otherwise still be sitting with the tagged photos.
        const name = lower(stem(p.output));
        try { await remove(p); taken.delete(name); res.removed++; } catch (e) { res.failures.push({ id: p.id, reason: "couldn’t remove the copy that’s no longer wanted: " + reason(e) }); }
        continue;
      }
      const why = problem(p);
      if (why) res.failures.push({ id: p.id, reason: why });
      else if (saved(p) && onDisk.has(lower(p.output))) res.unchanged++;
      else todo.push(p);
    }
    // Photos with a camera number claim it first; the rest fill in from 0001.
    const names = new Map();
    const assign = (p, name) => { names.set(p, name); taken.add(lower(name)); };
    const free = (p, name) => (!L.numbers[name] || L.numbers[name] === identity(p)) && !taken.has(lower(name));
    const numbered = (p, n) => prefix(p) + String(n).padStart(4, "0");
    for (const p of todo) {
      if (p.output && (rename ? stem(p.output).startsWith(prefix(p)) : lower(stem(p.output)) === lower(stem(p.name)))) names.set(p, stem(p.output));
    }
    for (const p of todo) {
      if (names.has(p)) continue;
      if (rename) {
        const n = cameraNumber(p.name);
        if (n && free(p, numbered(p, n))) assign(p, numbered(p, n));
        continue;
      }
      let name = stem(p.name);
      for (let n = 2; taken.has(lower(name)); n++) name = `${stem(p.name)}-${n}`;
      assign(p, name);
    }
    const next = {}, jobs = [];
    for (const p of todo) {
      if (!names.has(p)) {
        const pre = prefix(p);
        do next[pre] = (next[pre] || 0) + 1; while (!free(p, numbered(p, next[pre])));
        assign(p, numbered(p, next[pre]));
      }
      if (rename) L.numbers[names.get(p)] = identity(p);
      const target = names.get(p) + lower(extOf(p.name));
      // Renamed since the last save, e.g. a corrected day: the old copy goes.
      if (p.output && p.output !== target) await remove(p).catch(() => {});
      p.output = target;
      p.print = "";
      jobs.push({ photo: p, target, replaces: onDisk.has(lower(target)), print: printOf(p), fields: fields(p) });
    }
    return jobs;
  }

  // ---------- pictures ----------
  const thumbs = new Map(); // id -> promise of an address for the <img>
  let big = "", generation = 0;
  function clearPictures() {
    for (const t of thumbs.values()) t.then(URL.revokeObjectURL, () => {});
    thumbs.clear();
    generation++;
  }
  function thumb(id) {
    if (!thumbs.has(id)) thumbs.set(id, (async () => {
      const bmp = await createImageBitmap(await L.photos[id].handle.getFile(), { resizeWidth: 640, resizeQuality: "medium" });
      const c = new OffscreenCanvas(bmp.width, bmp.height);
      c.getContext("2d").drawImage(bmp, 0, 0);
      bmp.close();
      return URL.createObjectURL(await c.convertToBlob({ type: "image/jpeg", quality: 0.8 }));
    })());
    return thumbs.get(id);
  }
  async function full(id) {
    const f = await L.photos[id].handle.getFile();
    URL.revokeObjectURL(big);
    return (big = URL.createObjectURL(f));
  }

  async function start() {
    const preset = JSON.parse(document.getElementById("preset").textContent);
    const kept = await load("settings");
    L.settings = { ...preset, ...kept, app: { ...APP, ...kept?.app }, day: "" };
    L.numbers = (await load("numbers")) || {};
    return view();
  }
  return {
    start, open, clear, chooseOutput, putSettings, putEdits, save, view, thumb, full, mergeTags, cameraNumber,
    stop: () => { L.stop = true; }, busy: () => L.busy, onProgress: (fn) => { notify = fn; },
  };
})();
