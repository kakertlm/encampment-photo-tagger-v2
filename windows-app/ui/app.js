"use strict";
const $ = (id) => document.getElementById(id);
const el = (tag, cls, text) => {
  const e = document.createElement(tag);
  if (cls) e.className = cls;
  if (text != null) e.textContent = text;
  return e;
};

let S = { settings: {}, photos: [], folder: "" };
let sel = new Set();      // ids of selected photos
let cursor = -1;          // last photo touched
let anchor = -1;          // where a Shift selection starts
let filter = "all";
let groups = [];          // [{ids}] in display order
let shown = [];           // ids in display order after filtering
let tiles = new Map();    // id -> element
let undo = [];
let sending = Promise.resolve();
let edits = 0;            // counts changes, to spot any made during a save
let saving = false;
let lastRough = "";       // offered again for the next undated photos
let roughTyped = false;   // a rough date has been typed but not set yet

// ---------- server ----------
async function call(path, body) {
  const r = await fetch(path, body === undefined ? {} : { method: "POST", body: JSON.stringify(body) });
  const j = await r.json();
  if (!r.ok) throw new Error(j.error);
  return j;
}
const report = (e) => toast(e instanceof TypeError ? "The app has stopped. Close this window and start it again." : e.message, 7000);

let toastTimer;
function toast(text, ms = 3500) {
  $("toast").textContent = text;
  $("toast").hidden = false;
  clearTimeout(toastTimer);
  toastTimer = setTimeout(() => ($("toast").hidden = true), ms);
}

new EventSource("/api/events").onmessage = (m) => {
  const { kind, data } = JSON.parse(m.data);
  if (kind === "saving") {
    $("savingText").textContent = `Saving ${data.done} of ${data.total}`;
    $("savingBar").max = data.total;
    $("savingBar").value = data.done;
    return;
  }
  if ($("progress").hidden) return;
  $("progressText").textContent = `Reading photos: ${data.done} of ${data.total}`;
  $("progressBar").max = data.total;
  $("progressBar").value = data.done;
};
function showProgress(text) {
  $("progressText").textContent = text;
  $("progressBar").removeAttribute("value");
  $("progress").hidden = false;
}

// ---------- rules shared with the server ----------
const low = (s) => s.toLowerCase();
const has = (list, t) => (list || []).some((x) => low(x) === low(t));
const drop = (list, t) => (list || []).filter((x) => low(x) !== low(t));
function tagsOf(p) {
  const kept = p.keywords.filter((k) => !has(p.edit.removed, k));
  return [...(p.edit.tags || []), ...kept.filter((k) => !has(p.edit.tags, k))].filter((t) => !has(S.settings.baseTags, t));
}
const captionOf = (p) => p.edit.caption ?? p.caption;
const whoOf = (p) => S.settings.photographers.find((x) => x.number === (p.edit.photographer || S.settings.current));
const arrivalCode = "D0";
const dayIndex = (code) => S.settings.days.findIndex((d) => d.code === code);
function dateDay(p) {
  if (!S.settings.arrival || !when(p)) return "";
  const n = Math.round((Date.parse(when(p).slice(0, 10)) - Date.parse(S.settings.arrival)) / 864e5);
  return S.settings.days[dayIndex(arrivalCode) + n]?.code || "";
}
function dayOf(p) {
  const code = p.edit.day || S.settings.day || dateDay(p);
  return dayIndex(code) < 0 ? "" : code;
}
const problemOf = (p) => (!whoOf(p) ? "no photographer" : S.settings.rename && !dayOf(p) ? noDay(p) : "");
const noDay = (p) =>
  !S.settings.arrival ? "no day. Choose the day, or set the arrival date in Event Configuration."
  : !when(p) ? "no date. Set a rough date, or choose the day."
  : `its date, ${shortDate(when(p))}, isn’t one of the event’s days. Correct the date, or choose the day.`;
// Tagged means an activity, a flight or group, or a tag typed here. Other
// keywords the camera or another program left in the file don't count.
const isTagged = (p) => tagsOf(p).some((t) => has(p.edit.tags, t) || has(S.settings.activities, t) || has(S.settings.units, t));
// Only these are saved.
const isPicked = (p) => !p.edit.skip && isTagged(p);

const when = (p) => p.taken || p.edit.taken || "";

// ---------- drawing ----------
const time = (t) => new Date(t).toLocaleTimeString([], { hour: "numeric", minute: "2-digit" });
const gap = () => S.settings.app.gap * 60e3; // a quiet spell this long starts a new group

const span = (a, b) => [...new Set([time(when(a)), time(when(b))])].join(" to ");
const shortDate = (t) => new Date(t).toLocaleDateString([], { weekday: "short", month: "short", day: "numeric" });

function regroup() {
  groups = [];
  let last = null;
  const order = [...S.photos].sort((a, b) => {
    const x = when(a), y = when(b);
    return x === y ? a.id - b.id : !x ? 1 : !y ? -1 : Date.parse(x) - Date.parse(y) || a.id - b.id;
  });
  for (const p of order) {
    const t = when(p) ? Date.parse(when(p)) : null;
    const g = groups.at(-1);
    const split = !g || (t === null) !== (last === null) || (t !== null && (t - last > gap() || when(p).slice(0, 10) !== g.date));
    if (split) groups.push({ ids: [p.id], date: when(p).slice(0, 10) });
    else g.ids.push(p.id);
    last = t;
  }
}
const visible = (p) =>
  filter === "all" ? true : filter === "skipped" ? p.edit.skip : filter === "untagged" ? !p.edit.skip && !isTagged(p) : isPicked(p) && (filter === "tagged" || !!problemOf(p));

function drawGrid() {
  tiles.clear();
  nearby.disconnect();
  wanted.clear();
  shown = [];
  const frag = document.createDocumentFragment();
  groups.forEach((g, i) => {
    const ids = g.ids.filter((id) => visible(S.photos[id]));
    if (!ids.length) return;
    shown.push(...ids);
    const box = el("section", "group");
    const first = S.photos[ids[0]], last = S.photos[ids.at(-1)];
    const h = el("h4");
    h.dataset.group = i;
    h.append(when(first) ? `${shortDate(when(first))}, ${span(first, last)}` : "No date");
    h.append(el("span", "", `${ids.length} photo${ids.length > 1 ? "s" : ""}`), el("span", "pick", "Select group"));
    const wrap = el("div", "tiles");
    for (const id of ids) wrap.append(makeTile(S.photos[id]));
    box.append(h, wrap);
    frag.append(box);
  });
  if (!shown.length) frag.append(el("p", "quiet", filter === "untagged" ? "Every photo is tagged." : filter === "tagged" ? "No photos are tagged yet." : "Nothing here."));
  $("grid").replaceChildren(frag);
  sel = new Set([...sel].filter((id) => tiles.has(id)));
  for (const id of sel) tiles.get(id).classList.add("sel");
}
// Thumbnails load a few at a time, and one at a time during a save, so they
// never hold up saving or tagging.
const wanted = new Set(), loading = new Set();
const nearby = new IntersectionObserver((seen) => {
  for (const { target, isIntersecting } of seen) {
    const img = target.querySelector("img[data-src]");
    if (!img) nearby.unobserve(target);
    else if (isIntersecting) wanted.add(img);
    else wanted.delete(img);
  }
  loadThumbs();
}, { root: $("grid"), rootMargin: "400px 0px" });
function loadThumbs() {
  for (const img of wanted) {
    if (loading.size >= (saving ? 1 : 3)) return;
    wanted.delete(img);
    if (!img.isConnected || !img.dataset.src) continue;
    loading.add(img);
    img.src = img.dataset.src;
    delete img.dataset.src;
  }
}
function thumbDone(img) {
  loading.delete(img);
  loadThumbs();
}
function makeTile(p) {
  const t = el("div", "tile");
  t.dataset.id = p.id;
  const pic = el("div", "pic");
  const img = el("img");
  img.alt = p.rel;
  img.draggable = false;
  img.dataset.src = `/thumb/${p.id}?f=${encodeURIComponent(S.folder)}`;
  img.onload = () => thumbDone(img);
  img.onerror = () => { thumbDone(img); pic.replaceChildren(`No preview (${p.rel.split(".").pop().toUpperCase()})`); };
  pic.append(img);
  nearby.observe(t);
  t.append(pic, el("div", "meta"));
  tiles.set(p.id, t);
  drawTile(p);
  return t;
}
function drawTile(p) {
  const t = tiles.get(p.id);
  if (!t) return;
  const tags = el("span", "tags", tagsOf(p).join(", "));
  tags.title = tags.textContent;
  const name = el("span", "name", p.saved ? p.output : p.rel.split("/").pop());
  name.title = p.rel;
  t.querySelector(".meta").replaceChildren(name, tags);
  t.classList.toggle("skip", !!p.edit.skip);
  t.classList.toggle("tagged", isPicked(p));
  for (const old of t.querySelectorAll(".badge")) old.remove();
  if (isPicked(p)) {
    const flag = el("span", "badge flag", "⚑");
    flag.title = "Tagged, so it will be saved";
    flag.setAttribute("role", "img");
    flag.setAttribute("aria-label", "Tagged");
    t.append(flag);
  }
  const b = p.edit.skip ? ["skipped", "Skipped"] : p.saved ? ["saved", "Saved"] : captionOf(p) ? ["", "Caption"] : null;
  if (b) t.append(el("span", "badge " + b[0], b[1]));
}

function options(select, list, value) {
  select.replaceChildren(...list.map(([v, label]) => new Option(label, v)));
  select.value = String(value);
}
const people = () => S.settings.photographers.map((p) => [p.number, `P${p.number} ${p.name}`]);
function dayDate(i) {
  if (!S.settings.arrival) return "";
  const date = (at) => {
    const d = new Date(S.settings.arrival + "T12:00");
    d.setDate(d.getDate() + at - dayIndex(arrivalCode));
    return d.toLocaleDateString([], { month: "short", day: "numeric" });
  };
  const last = S.settings.days.findLastIndex((d) => d.code === S.settings.days[i].code);
  return `, ${date(i)}${last > i ? ` to ${date(last)}` : ""}`;
}
// A code shared by several dates is one choice.
const days = () => S.settings.days.map((d, i) => [d.code, `${d.code} ${d.name}${dayDate(i)}`]).filter(([code], i) => dayIndex(code) === i);

function drawTop() {
  const live = S.photos.filter((p) => !p.edit.skip);
  const picked = S.photos.filter(isPicked);
  const pending = picked.filter((p) => !p.saved).length;
  $("folderName").textContent = S.folder ? S.folder.split(/[\\/]/).filter(Boolean).pop() : "No folder open";
  $("where").title = S.folder;
  drawTimeline();
  $("folderInfo").textContent = S.folder ? `${S.photos.length} photos` + (S.ignored ? `, ${S.ignored} other file${S.ignored === 1 ? "" : "s"} left alone` : "") : "";
  options($("photographer"), [[0, "Choose…"], ...people()], S.settings.current);
  $("photographer").classList.toggle("need", !whoOf({ edit: {} }));
  options($("day"), [["", S.settings.arrival ? "From photo dates" : "Choose…"], ...days()], S.settings.day);
  $("day").classList.toggle("need", S.settings.rename && !S.settings.day && !S.settings.arrival);
  // With nothing tagged, saving still clears out copies of photos untagged since.
  $("save").disabled = saving || !(picked.length || S.photos.some((p) => p.output));
  $("open").disabled = saving;
  $("save").replaceChildren(pending ? `Save ${pending} tagged photo${pending === 1 ? "" : "s"}` : "Save tagged photos", el("kbd", "", "Ctrl+S"));
  const n = { all: S.photos.length, tagged: picked.length, untagged: live.length - picked.length, skipped: S.photos.length - live.length, problem: picked.filter(problemOf).length };
  const names = { all: "All", tagged: "Tagged", untagged: "Untagged", skipped: "Skipped", problem: "Can’t save yet" };
  for (const b of $("filters").children) {
    const f = b.dataset.f;
    b.textContent = `${names[f]} ${n[f]}`;
    b.classList.toggle("on", f === filter);
    b.hidden = f === "problem" && !n.problem && filter !== "problem";
  }
  const c = $("common");
  c.replaceChildren();
  for (const [k, v] of [["Title", S.settings.title], ["Tags", S.settings.baseTags.join("; ")], ["Comments", S.settings.comments], ["Copyright", S.settings.copyright], ["Copies go to", S.output]]) {
    if (!v) continue;
    const dd = el("dd", "", v);
    if (k === "Copies go to") {
      const b = el("button", "", "Change…");
      b.onclick = chooseOutput;
      if (S.removable) dd.append(el("p", "warn", "This is a memory card or USB drive. Saving is quicker to a folder on this computer."));
      dd.append(el("br"), b);
    }
    c.append(el("dt", "", k), dd);
  }
}

function drawTimeline() {
  const oneDate = new Set(groups.map((g) => g.date).filter(Boolean)).size < 2;
  $("timeline").replaceChildren(...groups.map((g, i) => {
    const ps = g.ids.map((id) => S.photos[id]);
    const live = ps.filter((p) => !p.edit.skip);
    const picked = live.filter(isTagged), left = live.length - picked.length;
    const names = S.settings.activities.filter((a) => live.some((p) => has(tagsOf(p), a)));
    const [state, cls] = !g.date ? ["Set a rough date", "warn"] : !live.length ? ["Skipped", ""] :
      !picked.length ? ["No tags yet", ""] : picked.every((p) => p.saved) ? [left ? `${picked.length} saved, ${left} untagged` : "Saved", "ok"] :
      left ? [`${picked.length} tagged, ${left} untagged`, ""] : [names.join(", ") || "All tagged", ""];
    const b = el("button", g.ids.includes(cursor) ? "on" : "");
    b.append(el("b", "", g.date ? (oneDate ? "" : `${shortDate(g.date + "T12:00")}, `) + span(ps[0], ps.at(-1)) : "No date"), el("span", "", ps.length), el("span", "state " + cls, state));
    b.onclick = () => goTo(i);
    return b;
  }));
}
function goTo(i) {
  if (!groups[i].ids.some((id) => tiles.has(id))) { filter = "all"; drawGrid(); }
  const ids = groups[i].ids.filter((id) => tiles.has(id));
  select(ids, ids[0]);
  tiles.get(ids[0]).closest(".group").scrollIntoView({ block: "start" });
  $("grid").focus();
}

const chosen = () => [...sel].map((id) => S.photos[id]);
function same(list, fn) {
  const first = fn(list[0]);
  return list.every((p) => fn(p) === first) ? first : undefined;
}
function drawPanel() {
  const ps = chosen();
  $("editor").hidden = !ps.length;
  $("outName").hidden = true;
  if (!ps.length) {
    $("selTitle").textContent = "Nothing selected";
    $("selInfo").textContent = "Click a group heading to select everything in it, or click photos. Hold Ctrl to add photos, or Shift for a range.";
    return;
  }
  $("selTitle").textContent = ps.length === 1 ? ps[0].rel.split("/").pop() : `${ps.length} photos selected`;
  if (ps.length === 1) {
    const p = ps[0], w = whoOf(p), d = dayOf(p);
    const why = problemOf(p);
    $("selInfo").textContent = why ? `Can’t be saved yet: ${why}` : when(p) ? `${p.taken ? "Taken" : "Taken about"} ${shortDate(when(p))}, ${time(when(p))}` : "No date taken";
    $("outName").hidden = !!why || !isPicked(p);
    if (!why && isPicked(p)) {
      $("outName").children[0].textContent = p.saved ? "Saved as" : "Will be saved as";
      $("outName").children[2].textContent = p.saved || !S.settings.rename ? p.output || p.rel.split("/").pop() : `${S.settings.year}-${S.settings.code}-${d}-P${w.number}-####`;
    }
  } else $("selInfo").textContent = "Changes apply to all of them.";

  const counts = new Map();
  for (const p of ps) for (const t of tagsOf(p)) counts.set(low(t), [t, (counts.get(low(t))?.[1] || 0) + 1]);
  const chip = (t, key) => {
    const n = counts.get(low(t))?.[1] || 0;
    const b = el("button", n === ps.length ? "on" : n ? "some" : "");
    b.setAttribute("aria-pressed", n === ps.length ? "true" : n ? "mixed" : "false");
    if (key) b.append(el("kbd", "", key));
    b.append(t);
    b.onclick = () => tagAndMove(t);
    return b;
  };
  $("activities").replaceChildren(...S.settings.activities.map((t, i) => chip(t, i < 10 ? String((i + 1) % 10) : "")));
  $("units").replaceChildren(...S.settings.units.map((t) => chip(t)));
  $("others").replaceChildren(...[...counts.values()].map(([t]) => t).filter((t) => !has(S.settings.activities, t) && !has(S.settings.units, t)).map((t) => chip(t)));

  if (document.activeElement !== $("caption")) {
    const c = same(ps, captionOf);
    $("caption").value = c ?? "";
    $("caption").dataset.was = $("caption").value;
    $("caption").placeholder = c === undefined ? "These photos have different captions. Typing here replaces them all." : "Who, what, when, where and why";
  }
  checkCaption();
  $("rough").hidden = ps.some((p) => p.taken);
  if (document.activeElement !== $("roughDate") && !roughPending()) $("roughDate").value = same(ps, (p) => p.edit.taken || "") || lastRough;
  const all = (fn) => same(ps, fn) ?? "";
  options($("selPhotographer"), [[0, "Same as folder"], ...people()], all((p) => p.edit.photographer || 0));
  options($("selDay"), [["", "Same as folder"], ...days()], same(ps, (p) => p.edit.day || "") ?? "mixed");
  $("skip").textContent = ps.every((p) => p.edit.skip) ? "Include again (X)" : "Skip, don’t save (X)";
}

// Reminders from the newsletter page of the cheat sheet.
const style = [
  [/\bC\/\w/, "Write out “Cadet” for the public instead of “C/”."],
  [/\([A-Z]{2,}\)/, "Leave abbreviations in parentheses out."],
  [/\b(Lt Col|LTC|Lt Gen|Maj Gen|Brig Gen|(?:1st|2d|2nd) Lt|Capt|Maj|Col)\b(?!\.)(?= [A-Z])/, "Use periods in grades for the public, such as “Lt. Col.”"],
  [/\bCessna\b/i, "Say “CAP aircraft” instead of the brand."],
  [/\bhere\b/i, "Name the place instead of “here.”"],
  [/(?<!auxiliary )\bAirm[ae]n\b/, "Use “auxiliary airman,” in lowercase."],
];
function checkCaption() {
  const hit = S.settings.app.captionTips && style.find(([re]) => re.test($("caption").value));
  $("captionHint").textContent = hit ? hit[1] : "";
  $("captionHint").classList.toggle("warn", !!hit);
}
function redraw() { drawTop(); drawPanel(); drawViewer(); }

// ---------- editing ----------
function change(ids, fn) {
  if (!ids.length) return;
  const before = {}, after = {};
  for (const id of ids) {
    before[id] = S.photos[id].edit;
    after[id] = fn(structuredClone(S.photos[id].edit), S.photos[id]);
  }
  undo.push(before);
  if (undo.length > 100) undo.shift();
  push(after);
}
function push(changed) {
  edits++;
  const moved = Object.entries(changed).some(([id, e]) => (e.taken || "") !== (S.photos[id].edit.taken || ""));
  for (const [id, e] of Object.entries(changed)) {
    S.photos[id].edit = e;
    S.photos[id].saved = false;
    drawTile(S.photos[id]);
  }
  if (moved) {
    regroup();
    drawGrid();
    tiles.get(cursor)?.scrollIntoView({ block: "center" });
  }
  redraw();
  const folder = S.folder;
  sending = sending.then(() => call("/api/edits", { folder, edits: changed })).then((r) => {
    if (S.folder !== folder) return;
    for (const [id, saved] of Object.entries(r.saved)) if (saved) { S.photos[id].saved = true; drawTile(S.photos[id]); }
    drawTop();
  }).catch(report);
}
function toggleTag(tag) {
  const on = chosen().every((p) => has(tagsOf(p), tag));
  change([...sel], (e, p) => {
    e.tags = drop(e.tags, tag);
    e.removed = drop(e.removed, tag);
    if (on) { if (has(p.keywords, tag)) e.removed.push(tag); }
    else if (!has(p.keywords, tag)) e.tags.push(tag);
    return e;
  });
}
// Half a date, such as one with no time, reads as empty but is marked as bad.
const roughHalf = () => $("roughDate").validity.badInput;
const roughPending = () => roughTyped || roughHalf();
// Returns false, and says why, when what was typed can't be used.
function applyRough() {
  const v = $("roughDate").value.slice(0, 16);
  if (roughHalf()) toast("The rough date wasn’t set. It needs a full date and a time, including AM or PM.", 7000);
  else if (v && (+v.slice(0, 4) < 2000 || v.indexOf("-") !== 4)) toast("The rough date wasn’t set. Check the year.", 7000);
  else {
    roughTyped = false;
    if (v) lastRough = v;
    change([...sel], (e) => ({ ...e, taken: v }));
    return true;
  }
  return false;
}
// With the app setting on, tagging a single photo goes on to the next one.
// Taking a tag off stays put.
function tagAndMove(...tags) {
  const adding = sel.size === 1 && tags.some((t) => !chosen().every((p) => has(tagsOf(p), t)));
  for (const t of tags) toggleTag(t);
  if (adding && S.settings.app.advance) move(1);
}
function setRough() { if (applyRough()) $("grid").focus(); }
// Keeps a date that was typed without pressing Set. A date that was only
// offered, not typed, is never applied.
function commitRough() {
  if (!sel.size || $("rough").hidden || !roughPending()) return true;
  return applyRough();
}
function forgetRough() {
  roughTyped = false;
  $("roughDate").value = "2000-01-01T00:00"; // clears a half-typed date, which "" alone doesn't
  $("roughDate").value = "";
}
function commitCaption() {
  const v = $("caption").value;
  if (v === $("caption").dataset.was || !sel.size) return;
  $("caption").dataset.was = v;
  change([...sel], (e) => ({ ...e, caption: v }));
}
function toggleSkip() {
  const on = !chosen().every((p) => p.edit.skip);
  change([...sel], (e) => ({ ...e, skip: on }));
}

// ---------- selecting ----------
function select(ids, at, keepAnchor) {
  commitCaption();
  commitRough();
  forgetRough();
  if (document.activeElement === $("caption")) $("caption").blur();
  for (const id of sel) tiles.get(id)?.classList.remove("sel");
  sel = new Set(ids);
  for (const id of sel) tiles.get(id)?.classList.add("sel");
  if (at !== undefined) { cursor = at; if (!keepAnchor) anchor = at; }
  redraw();
}
function range(a, b) {
  const i = shown.indexOf(a), j = shown.indexOf(b);
  return i < 0 ? [b] : shown.slice(Math.min(i, j), Math.max(i, j) + 1);
}
function move(step, extend) {
  if (!shown.length) return;
  const i = shown.indexOf(cursor);
  const id = shown[i < 0 ? 0 : Math.max(0, Math.min(shown.length - 1, i + step))];
  if (extend) select(range(anchor, id), id, true); else select([id], id);
  tiles.get(id).scrollIntoView({ block: "nearest" });
}
function rowStep(dir) {
  const here = tiles.get(cursor);
  if (!here) return move(0);
  const r = here.getBoundingClientRect();
  let i = shown.indexOf(cursor) + dir;
  let rowTop = null, best = null;
  for (; i >= 0 && i < shown.length; i += dir) {
    const q = tiles.get(shown[i]).getBoundingClientRect();
    if (Math.abs(q.top - r.top) < 2) continue;
    if (rowTop === null) rowTop = q.top;
    if (Math.abs(q.top - rowTop) > 2) break;
    if (best === null || Math.abs(q.left - r.left) < best.d) best = { i, d: Math.abs(q.left - r.left) };
  }
  if (best) move(best.i - shown.indexOf(cursor), false);
}
function nextGroup() {
  const at = groups.findIndex((g) => g.ids.includes(cursor));
  for (let k = 1; k <= groups.length; k++) {
    const g = groups[(at + k + groups.length) % groups.length];
    const ids = g.ids.filter((id) => tiles.has(id) && !S.photos[id].edit.skip && !isTagged(S.photos[id]));
    if (!ids.length) continue;
    select(ids, ids[0]);
    tiles.get(ids[0]).closest(".group").scrollIntoView({ block: "start" });
    return;
  }
  toast("Every photo is tagged.");
}

// ---------- large view ----------
function drawViewer() {
  if ($("viewer").hidden) return;
  const p = S.photos[cursor];
  if (!p) return closeViewer();
  const src = `/full/${p.id}?f=${encodeURIComponent(S.folder)}`;
  if ($("big").getAttribute("src") !== src) {
    $("big").hidden = false;
    $("bigError").hidden = true;
    $("big").src = src;
  }
  $("viewerBar").textContent = `${shown.indexOf(p.id) + 1} of ${shown.length}. Arrow keys to move, Esc to go back.` + (p.edit.skip ? " Skipped." : isTagged(p) ? " ⚑ Tagged." : "");
}
function openViewer() { if (S.photos[cursor]) { $("viewer").hidden = false; drawViewer(); } }
function closeViewer() { $("viewer").hidden = true; $("big").removeAttribute("src"); }

// ---------- folder, saving, details ----------
function load(state, keep) {
  $("toast").hidden = true;
  S = state;
  if (!keep) { forgetRough(); sel.clear(); cursor = anchor = -1; undo = []; filter = "all"; }
  document.documentElement.dataset.theme = S.settings.app.theme;
  for (const e of document.querySelectorAll(".saveFolder")) e.textContent = S.settings.app.folder;
  $("empty").hidden = !!S.folder;
  $("nextGroup").hidden = !S.folder;
  $("size").value = 9 - S.settings.columns;
  $("grid").style.setProperty("--columns", S.settings.columns);
  $("bar").hidden = $("panel").hidden = $("grid").hidden = !S.folder;
  regroup();
  drawGrid();
  redraw();
}
async function openFolder(path = "") {
  showProgress(path ? "Reading photos" : "Choose a folder in the window that opened");
  try {
    commitRough();
    await sending;
    const s = await call("/api/open", { path });
    if (!s.cancelled) {
      load(s);
      if (!S.photos.length) toast("No JPG, PNG, TIFF or HEIC photos in that folder.");
    }
  } catch (e) { report(e); }
  $("progress").hidden = true;
}
async function chooseOutput() {
  try { const s = await call("/api/output", { path: "" }); if (!s.cancelled) load(s, true); } catch (e) { report(e); }
}
async function putSettings(patch) {
  const step = sending.then(() => call("/api/settings", { ...S.settings, ...patch }));
  sending = step.then((s) => { load(s, true); edits++; }, () => {}); // a save waits for this too
  await step;
}
async function save() {
  commitCaption();
  if (!commitRough()) return;
  await sending;
  if (saving) return;
  if ($("save").disabled) return toast(S.folder ? "Tag the photos you want to save first." : "Open a folder first.");
  const picked = S.photos.filter(isPicked), stuck = picked.filter(problemOf);
  if (stuck.length && stuck.length === picked.length)
    return toast(whoOf(stuck[0]) ? `Can’t save yet: ${problemOf(stuck[0])}` : "Choose the photographer on the left first.", 7000);
  saving = true;
  $("savingText").textContent = "Saving";
  $("savingBar").removeAttribute("value");
  $("saving").hidden = false;
  drawTop();
  let result;
  try { ({ result } = await call("/api/save", {})); } catch (e) { report(e); }
  saving = false;
  $("saving").hidden = true;
  loadThumbs();
  try { await refreshSaved(); } catch (e) { report(e); }
  drawTop();
  if (result) showResult(result);
}
// Picks up what was saved without disturbing tagging that went on meanwhile.
async function refreshSaved() {
  for (;;) {
    await sending;
    const seen = edits;
    const fresh = await call("/api/state");
    if (seen !== edits) continue;
    for (const f of fresh.photos) {
      const p = S.photos[f.id];
      const changed = p.saved !== f.saved || p.output !== f.output;
      p.saved = f.saved;
      p.output = f.output;
      if (changed) drawTile(p);
    }
    return drawPanel();
  }
}
const spell = (s) => (s < 90 ? `${Math.max(1, Math.round(s))} second${Math.round(s) > 1 ? "s" : ""}` : `${(s / 60).toFixed(1)} minutes`);
function showResult(r) {
  const waiting = S.photos.filter((p) => isPicked(p) && !p.saved).length - r.failures.length;
  const text = `${r.stopped ? "Stopped after" : "Saved"} ${r.saved} photo${r.saved === 1 ? "" : "s"} in ${spell(r.seconds)}`;
  $("resultTitle").textContent = text;
  const b = $("resultBody");
  b.replaceChildren();
  if (r.unchanged) b.append(el("p", "", `${r.unchanged} were already up to date.`));
  if (r.removed) b.append(el("p", "", `${r.removed} cop${r.removed === 1 ? "y" : "ies"} of photos now untagged or skipped ${r.removed === 1 ? "was" : "were"} taken out of the folder.`));
  if (waiting > 0) b.append(el("p", "", `${waiting} still need${waiting === 1 ? "s" : ""} saving${r.stopped ? "" : " after changes made during the save"}.`));
  if (r.failures.length) {
    b.append(el("p", "error", `${r.failures.length} couldn’t be saved:`));
    const ul = el("ul");
    for (const f of r.failures.slice(0, 200)) ul.append(el("li", "", `${S.photos[f.id].rel}: ${f.reason}`));
    b.append(ul);
  }
  b.append(el("p", "quiet", r.output));
  $("resultDialog").showModal();
}

const form = $("setupForm");
function sample() {
  $("sample").textContent = `${form.year.value}-${form.code.value.toUpperCase()}-D1-P1-####`;
}
function fillSetup(s) {
  for (const k of ["title", "year", "code", "arrival", "comments", "copyright"]) form.elements[k].value = s[k];
  form.baseTags.value = s.baseTags.join("; ");
  form.activities.value = s.activities.join("\n");
  form.days.value = s.days.map((d) => `${d.code} ${d.name}`).join("\n");
  form.units.value = s.units.join("\n");
  form.photographers.value = s.photographers.map((p) => `P${p.number} ${p.name}`).join("\n");
  form.rename.checked = s.rename;
  form.stripGPS.checked = s.stripGPS;
  $("setupError").textContent = "";
  sample();
}
function openSetup() {
  fillSetup(S.settings);
  $("profile").value = "";
  $("setupNote").textContent = "";
  $("setupDialog").showModal();
}
// What the form says now, whether or not it has been saved.
function readSetup() {
  const lines = (n) => form.elements[n].value.split("\n").map((x) => x.trim()).filter(Boolean);
  const photographers = [];
  for (const l of lines("photographers")) {
    const m = l.match(/^P?\s*(\d+)\s*[-–.:)]*\s*(.+)$/i);
    if (!m) throw new Error(`Start each photographer with a number, such as “P1 Cadet Jane Doe”. Check “${l}”.`);
    photographers.push({ number: +m[1], name: m[2] });
  }
  const days = lines("days").map((l) => {
    const [, code, name] = l.match(/^(\S+)\s*(.*)$/);
    return { code: code.toUpperCase(), name };
  });
  const patch = { photographers, days, activities: lines("activities"), units: lines("units"), baseTags: form.baseTags.value.split(";"), rename: form.rename.checked, stripGPS: form.stripGPS.checked };
  for (const k of ["title", "year", "code", "arrival", "comments", "copyright"]) patch[k] = form.elements[k].value.trim();
  return patch;
}
form.oninput = sample;
form.onsubmit = async (ev) => {
  ev.preventDefault();
  try { await putSettings(readSetup()); $("setupDialog").close(); } catch (e) { $("setupError").textContent = e.message; }
};

// A configuration file holds what the form shows. The chosen photographer, day
// and photo size stay with each computer.
const configKind = "photo-tagger-event-configuration";
// A profile is a reusable starting point, so it leaves out what differs each
// time: the photographers, the year and the arrival date.
const profileKind = "photo-tagger-event-profile";
function exportSetup(asProfile) {
  $("setupError").textContent = $("setupNote").textContent = "";
  let settings;
  try { settings = readSetup(); } catch (e) { return ($("setupError").textContent = e.message); }
  settings.baseTags = settings.baseTags.map((t) => t.trim()).filter(Boolean);
  const { year, code } = settings;
  if (asProfile) for (const k of ["photographers", "year", "arrival"]) delete settings[k];
  const a = el("a");
  a.href = URL.createObjectURL(new Blob([JSON.stringify({ kind: asProfile ? profileKind : configKind, version: 1, settings }, null, 2)], { type: "application/json" }));
  a.download = (asProfile ? `Event Profile ${code}` : `Event Configuration ${year} ${code}`).replace(/[\\/:*?"<>|]/g, "-").trim() + ".json";
  a.click();
  setTimeout(() => URL.revokeObjectURL(a.href), 60000);
  $("setupNote").textContent = `Exported as “${a.download}”.`;
}
function checkSetup(file) {
  const profile = file?.kind === profileKind;
  if ((!profile && file?.kind !== configKind) || !file.settings) throw new Error("That file isn’t an event configuration exported from this app.");
  if (file.version !== 1) throw new Error("That file came from a newer version of this app.");
  const s = profile ? { ...file.settings, photographers: [], year: String(new Date().getFullYear()), arrival: "" } : file.settings;
  const text1 = (x) => typeof x === "string";
  const list = (x, ok) => Array.isArray(x) && x.every(ok);
  const good = ["title", "year", "code", "arrival", "comments", "copyright"].every((k) => text1(s[k]))
    && (!s.arrival || /^\d{4}-\d\d-\d\d$/.test(s.arrival))
    && ["baseTags", "activities", "units"].every((k) => list(s[k], text1))
    && list(s.days, (d) => text1(d?.code) && text1(d.name))
    && list(s.photographers, (p) => Number.isInteger(p?.number) && text1(p.name))
    && ["rename", "stripGPS"].every((k) => typeof s[k] === "boolean");
  if (!good) throw new Error("That configuration file is damaged or incomplete, so nothing was imported.");
  return s;
}
// Shows a configuration or profile in the form without saving it.
function applySetup(file, name) {
  const s = checkSetup(file);
  const kept = form.photographers.value;
  fillSetup(s);
  if (file.kind === profileKind) form.photographers.value = kept;
  $("setupNote").textContent = file.kind === profileKind
    ? `Filled in from the “${name}” profile. Check the title and year, add the arrival date and photographers, then press Save configuration.`
    : `Filled in from “${name}”. Check it, then press Save configuration.`;
}
let profiles = [];
async function loadProfiles() {
  profiles = await (await fetch("profiles.json")).json();
  options($("profile"), [["", "Choose…"], ...profiles.map((p, i) => [i, p.name])], "");
  $("profileRow").hidden = !profiles.length;
}
function chooseProfile() {
  $("setupError").textContent = $("setupNote").textContent = "";
  const p = profiles[$("profile").value];
  if (p) try { applySetup(p, p.name); } catch (e) { $("setupError").textContent = e.message; }
}
async function importSetup(file) {
  $("setupError").textContent = $("setupNote").textContent = "";
  try {
    let data;
    try { data = JSON.parse(await file.text()); } catch { /* checkSetup explains */ }
    applySetup(data, file.name.replace(/\.json$/i, ""));
    $("profile").value = "";
  } catch (e) { $("setupError").textContent = e.message; }
}

// ---------- app settings ----------
const appForm = $("appForm");
function openApp() {
  const a = S.settings.app;
  for (const k of ["theme", "gap", "folder"]) appForm.elements[k].value = a[k];
  for (const k of ["advance", "captionTips"]) appForm.elements[k].checked = a[k];
  $("version").textContent = S.version;
  $("appError").textContent = "";
  $("appDialog").showModal();
}
appForm.onsubmit = async (ev) => {
  ev.preventDefault();
  const f = appForm.elements;
  const app = { ...S.settings.app, theme: f.theme.value, gap: +f.gap.value, folder: f.folder.value.trim(), advance: f.advance.checked, captionTips: f.captionTips.checked };
  try { await putSettings({ app }); $("appDialog").close(); } catch (e) { $("appError").textContent = e.message; }
};
async function clearData() {
  try {
    await sending;
    await call("/api/clear", {});
    location.reload();
  } catch (e) { $("clearError").textContent = e.message; }
}

// ---------- events ----------
$("appSettings").onclick = openApp;
$("appCancel").onclick = () => $("appDialog").close();
$("clearData").onclick = () => { $("clearError").textContent = ""; $("clearDialog").showModal(); };
$("clearCancel").onclick = () => $("clearDialog").close();
$("clearConfirm").onclick = clearData;
$("open").onclick = $("open2").onclick = () => openFolder();
$("setup").onclick = openSetup;
$("setupCancel").onclick = () => $("setupDialog").close();
$("setupExport").onclick = () => exportSetup(false);
$("profileExport").onclick = () => exportSetup(true);
$("profile").onchange = chooseProfile;
$("setupImport").onclick = () => $("setupFile").click();
$("setupFile").onchange = (e) => {
  const file = e.target.files[0];
  e.target.value = ""; // so the same file can be chosen again
  if (file) importSetup(file);
};
$("save").onclick = save;
$("stop").onclick = () => call("/api/stop", {}).catch(report);
$("resultClose").onclick = () => $("resultDialog").close();
$("reveal").onclick = () => { $("resultDialog").close(); call("/api/reveal", {}).catch(report); };
$("photographer").onchange = (e) => putSettings({ current: +e.target.value }).catch(report);
$("day").onchange = (e) => putSettings({ day: e.target.value }).catch(report);
$("nextGroup").onclick = nextGroup;
$("skip").onclick = toggleSkip;
// Right is bigger: 6 on the slider means 3 across.
$("size").oninput = (e) => $("grid").style.setProperty("--columns", 9 - e.target.value);
$("size").onchange = (e) => putSettings({ columns: 9 - e.target.value }).catch(report);
$("roughSet").onclick = setRough;
$("roughDate").oninput = () => (roughTyped = true);
$("roughDate").onkeydown = (e) => { if (e.key === "Enter") setRough(); };
$("big").onerror = () => { if ($("big").getAttribute("src")) { $("big").hidden = true; $("bigError").hidden = false; } };
$("filters").onclick = (e) => { if (e.target.dataset.f) { filter = e.target.dataset.f; drawGrid(); redraw(); } };
$("selPhotographer").onchange = (e) => change([...sel], (x) => ({ ...x, photographer: +e.target.value }));
$("selDay").onchange = (e) => change([...sel], (x) => ({ ...x, day: e.target.value }));
$("caption").oninput = checkCaption;
$("caption").onblur = commitCaption;
$("caption").onkeydown = (e) => { if (e.key === "Enter" && e.ctrlKey) $("grid").focus(); };
$("newTag").onkeydown = (e) => {
  if (e.key !== "Enter") return;
  tagAndMove(...e.target.value.split(";").map((x) => x.trim()).filter((t) => t && !chosen().every((p) => has(tagsOf(p), t))));
  e.target.value = "";
};
$("grid").onmousedown = (e) => { if (e.shiftKey) e.preventDefault(); };
$("grid").onclick = (e) => {
  const h = e.target.closest("h4");
  if (h) {
    const ids = groups[h.dataset.group].ids.filter((id) => tiles.has(id));
    return select(e.ctrlKey || e.metaKey ? [...sel, ...ids] : ids, ids[0]);
  }
  const t = e.target.closest(".tile");
  if (!t) return select([]);
  const id = +t.dataset.id;
  if (e.shiftKey) select(range(anchor, id), id, true);
  else if (e.ctrlKey || e.metaKey) { const s = new Set(sel); s.has(id) ? s.delete(id) : s.add(id); select(s, id); }
  else select([id], id);
};
$("grid").ondblclick = (e) => { if (e.target.closest(".tile")) openViewer(); };
$("viewer").onclick = closeViewer;

document.onkeydown = (e) => {
  if (!$("progress").hidden || document.querySelector("dialog[open]")) return;
  const ctrl = e.ctrlKey || e.metaKey;
  if (ctrl && low(e.key) === "s") { e.preventDefault(); return save(); }
  if (e.target.matches("input:not([type=range]), textarea, select")) { if (e.key === "Escape") $("grid").focus(); return; }
  if (!S.folder) return;
  const digit = /^Digit(\d)$/.exec(e.code);
  let used = true;
  if (ctrl && low(e.key) === "a") select(shown, cursor < 0 ? shown[0] : cursor);
  else if (ctrl && low(e.key) === "z") { const u = undo.pop(); u ? push(u) : toast("Nothing to undo."); }
  else if (ctrl || e.altKey) used = false;
  else if (digit) {
    const i = (+digit[1] + 9) % 10, t = (e.shiftKey ? S.settings.units : S.settings.activities)[i];
    if (t && sel.size) tagAndMove(t);
  } else if (e.key === "ArrowRight") move(1, e.shiftKey);
  else if (e.key === "ArrowLeft") move(-1, e.shiftKey);
  else if (e.key === "ArrowDown") $("viewer").hidden ? rowStep(1) : move(1);
  else if (e.key === "ArrowUp") $("viewer").hidden ? rowStep(-1) : move(-1);
  else if (low(e.key) === "n") nextGroup();
  else if (low(e.key) === "x") { if (sel.size) toggleSkip(); }
  else if (low(e.key) === "c") { if (sel.size) $("caption").focus(); }
  else if (e.key === "Enter" && !e.target.matches("button")) $("viewer").hidden ? openViewer() : closeViewer();
  else if (e.key === "Escape") $("viewer").hidden ? select([]) : closeViewer();
  else used = false;
  if (used) e.preventDefault();
};

call("/api/state").then((s) => load(s)).catch(report);
loadProfiles().catch(report);
