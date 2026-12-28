// Packs the app into one HTML file: node build.mjs OUTPUT.html [--no-roster]
// Use --no-roster for any copy that will sit at a web address, because the
// built-in roster has cadets' names in it.
import { execFileSync } from "node:child_process";
import { readdirSync, readFileSync, writeFileSync } from "node:fs";
const read = (f, enc = "utf8") => readFileSync(new URL(f, import.meta.url), enc);
const [out, flag] = process.argv.slice(2);
const preset = JSON.parse(read("preset.json"));
if (flag === "--no-roster") preset.photographers = [];

// Event profiles come from ../profiles, one exported file each, listed by file
// name. The Windows app gets a copy of the list, which its own build packs in.
const profiles = readdirSync(new URL("../profiles/", import.meta.url)).filter((f) => /^[^.].*\.json$/i.test(f)).sort().map((f) => {
  const fail = (why) => { console.error(`profiles/${f}: ${why}`); process.exit(1); };
  let p;
  try { p = JSON.parse(read(`../profiles/${encodeURIComponent(f)}`)); } catch (e) { fail(e.message); }
  const s = p?.settings;
  if (p?.kind !== "photo-tagger-event-profile" || p.version !== 1 || !s) fail("not a profile. In the app, use Export as profile.");
  if ("photographers" in s) fail("profiles can’t contain photographers’ names. Use Export as profile, which leaves them out.");
  const texts = (x) => Array.isArray(x) && x.every((t) => typeof t === "string");
  if (!["title", "code", "comments", "copyright"].every((k) => typeof s[k] === "string") || !["baseTags", "activities", "units"].every((k) => texts(s[k]))
    || !Array.isArray(s.days) || !s.days.every((d) => typeof d?.code === "string" && typeof d.name === "string")
    || typeof s.rename !== "boolean" || typeof s.stripGPS !== "boolean") fail("a detail is missing or damaged.");
  if (s.days.filter((d) => d.code === "D0").length !== 1) fail("needs exactly one D0 day, which marks arrival day.");
  return { name: f.replace(/\.json$/i, ""), kind: p.kind, version: p.version, settings: s };
});
writeFileSync(new URL("../windows-app/ui/profiles.json", import.meta.url), JSON.stringify(profiles, null, 2) + "\n");
// Shown in App Settings, in the same form as the Windows app's.
function version() {
  const git = (...args) => execFileSync("git", args, { cwd: new URL(".", import.meta.url), env: { ...process.env, TZ: "UTC" }, encoding: "utf8", stdio: ["ignore", "pipe", "ignore"] }).trim();
  try {
    const [day, commit] = git("log", "-1", "--date=format-local:%Y-%m-%d", "--format=%cd %H").split(" ");
    return `${day} (${commit.slice(0, 7)}${git("status", "--porcelain") ? ", with later changes" : ""})`;
  } catch { return "unknown"; }
}
// The policy lets the page run its own code and show photos, and blocks every network request.
const policy = "default-src 'none'; script-src 'unsafe-inline'; style-src 'unsafe-inline'; img-src blob: data:; form-action 'none'; base-uri 'none'";
const head = `<meta http-equiv="Content-Security-Policy" content="${policy}">
<link rel="icon" href="data:image/png;base64,${read("icon.png", "base64")}">
<style>\n${read("style.css")}</style>`;
const scripts = `<script type="application/json" id="preset">${JSON.stringify(preset).replaceAll("<", "\\u003c")}</script>
<script type="application/json" id="version-data">${JSON.stringify(version())}</script>
<script type="application/json" id="profiles">${JSON.stringify(profiles).replaceAll("<", "\\u003c")}</script>
<script>\n${["jpeg.js", "backend.js", "app.js"].map((f) => read(f).replace('"use strict";\n', "")).join("\n").replace(/^/, '"use strict";\n')}</script>`;
writeFileSync(out, read("index.html").replace("<!--head-->", () => head).replace("<!--scripts-->", () => scripts));
