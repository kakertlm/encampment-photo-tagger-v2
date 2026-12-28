// Packs the app into one HTML file: node build.mjs OUTPUT.html [--no-roster]
// Use --no-roster for any copy that will sit at a web address, because the
// built-in roster has cadets' names in it.
import { readFileSync, writeFileSync } from "node:fs";
const read = (f, enc = "utf8") => readFileSync(new URL(f, import.meta.url), enc);
const [out, flag] = process.argv.slice(2);
const preset = JSON.parse(read("preset.json"));
if (flag === "--no-roster") preset.photographers = [];
// The policy lets the page run its own code and show photos, and blocks every network request.
const policy = "default-src 'none'; script-src 'unsafe-inline'; style-src 'unsafe-inline'; img-src blob: data:; form-action 'none'; base-uri 'none'";
const head = `<meta http-equiv="Content-Security-Policy" content="${policy}">
<link rel="icon" href="data:image/png;base64,${read("icon.png", "base64")}">
<style>\n${read("style.css")}</style>`;
const scripts = `<script type="application/json" id="preset">${JSON.stringify(preset).replaceAll("<", "\\u003c")}</script>
<script>\n${["jpeg.js", "backend.js", "app.js"].map((f) => read(f).replace('"use strict";\n', "")).join("\n").replace(/^/, '"use strict";\n')}</script>`;
writeFileSync(out, read("index.html").replace("<!--head-->", () => head).replace("<!--scripts-->", () => scripts));
