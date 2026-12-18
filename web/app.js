"use strict";
// Skyrim Loading Screen Maker: UI logic. Talks to the local Go server.

const TOKEN = document.querySelector('meta[name="token"]').content;
const VERSION = document.querySelector('meta[name="version"]').content;
const $ = (s) => document.querySelector(s);
const $$ = (s) => Array.from(document.querySelectorAll(s));

const ASPECTS = ["16:9", "16:10", "21:9", "32:9", "4:3"];
const DEFAULTS = {
  modName: "CustomLoadingScreens", pluginName: "", author: "",
  aspect: "", customAspect: "", mode: "fit", maxSize: 2048, format: "bc1",
  mipmaps: true, prefer: true, mainMenu: true, light: true, zip: true, fov: 75,
  sizePct: 100, shiftX: 0, shiftY: 0,
  outputDir: "", outputAuto: true, recursive: false, lastFolder: "",
};
const MODE_HELP = {
  fit: "Shows the whole image. Black bars fill any space left over.",
  fill: "Covers the whole screen. Edges that don't fit are cropped.",
  stretch: "Stretches the image to the screen. Proportions change.",
};

const state = { images: [], sel: -1, folder: "", building: false, since: 0, undo: null };
const SETTINGS_VERSION = 2;
let settings = loadJSON("lsm.settings", {});
if ((settings.version || 1) < 2) settings.prefer = true; // 1.0.1: replacing vanilla screens became the default
settings = Object.assign({}, DEFAULTS, settings, { version: SETTINGS_VERSION });
const savedCaptions = loadJSON("lsm.captions", {});

function loadJSON(key, fallback) {
  try { return JSON.parse(localStorage.getItem(key)) || fallback; } catch { return fallback; }
}
function saveJSON(key, value) {
  try { localStorage.setItem(key, JSON.stringify(value)); } catch { /* storage full or blocked */ }
}
const saveSettings = () => saveJSON("lsm.settings", settings);
let captionTimer = 0;
function saveCaptions() {
  clearTimeout(captionTimer);
  captionTimer = setTimeout(() => saveJSON("lsm.captions", savedCaptions), 300);
}

// ---------- server calls ----------
async function api(name, body) {
  const r = await fetch("/api/" + name, {
    method: "POST",
    headers: { "Content-Type": "application/json", "X-Token": TOKEN },
    body: JSON.stringify(body || {}),
  });
  let data = {};
  try { data = await r.json(); } catch { /* empty */ }
  if (!r.ok) throw new Error(data.error || r.statusText);
  return data;
}
const thumbURL = (path, size) => `/thumb?t=${TOKEN}&s=${size}&p=${encodeURIComponent(path)}`;

// ---------- helpers ----------
function parseRatio(text) {
  if (!text) return NaN;
  const t = String(text).trim();
  if (t.includes(":")) {
    const [a, b] = t.split(":").map(Number);
    return a > 0 && b > 0 ? a / b : NaN;
  }
  const v = Number(t);
  return v > 0 ? v : NaN;
}
function screenAspect() {
  const r = window.screen.width / window.screen.height;
  return ASPECTS.reduce((best, a) => Math.abs(parseRatio(a) - r) < Math.abs(parseRatio(best) - r) ? a : best);
}
function currentRatio() {
  if (settings.aspect === "custom") return parseRatio(settings.customAspect);
  return parseRatio(settings.aspect);
}
function parentDir(p) {
  const trimmed = p.replace(/[\\/]+$/, "");
  const i = Math.max(trimmed.lastIndexOf("\\"), trimmed.lastIndexOf("/"));
  return i > 0 ? trimmed.slice(0, i) : trimmed;
}
const stem = (name) => name.replace(/\.[^.]+$/, "");
const usable = (img) => !img.error;
const ticked = () => state.images.filter((i) => i.enabled && usable(i));
const esc = (s) => String(s).replace(/[&<>"]/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;" }[c]));

// ---------- log & toasts ----------
function log(text, kind) {
  const box = $("#log");
  const line = document.createElement("div");
  if (kind) line.className = kind;
  else if (/^Skipped/.test(text)) line.className = "warn";
  line.textContent = text;
  box.appendChild(line);
  box.scrollTop = box.scrollHeight;
}

function toast(text, kind, actions = [], ms = 6000) {
  const el = document.createElement("div");
  el.className = "toast" + (kind ? " " + kind : "");
  const p = document.createElement("p");
  p.textContent = text;
  el.appendChild(p);
  for (const [label, fn] of actions) {
    const b = document.createElement("button");
    b.className = "link";
    b.textContent = label;
    b.onclick = () => { fn(); el.remove(); };
    el.appendChild(b);
  }
  $("#toasts").appendChild(el);
  if (ms) setTimeout(() => el.remove(), ms);
}
const fail = (e) => toast(e.message || String(e), "bad");

// ---------- loading images ----------
function addImages(list, replace) {
  if (replace) state.images = [];
  const have = new Set(state.images.map((i) => i.path.toLowerCase()));
  let added = 0;
  for (const info of list) {
    if (have.has(info.path.toLowerCase())) continue;
    have.add(info.path.toLowerCase());
    const caption = info.path in savedCaptions ? savedCaptions[info.path] : info.caption || "";
    state.images.push({ ...info, caption, enabled: !info.error });
    added++;
  }
  if (state.sel < 0 || state.sel >= state.images.length) state.sel = state.images.length ? 0 : -1;
  renderList();
  renderPreview();
  return added;
}

async function scanFolder(folder, quiet) {
  folder = (folder || "").trim();
  if (!folder) return;
  try {
    const res = await api("scan", { folder, recursive: settings.recursive });
    state.folder = res.folder;
    $("#folderPath").value = res.folder;
    settings.lastFolder = res.folder;
    if (settings.outputAuto || !settings.outputDir) {
      settings.outputDir = parentDir(res.folder);
      settings.outputAuto = true;
      $("#outputDir").value = settings.outputDir;
    }
    saveSettings();
    state.sel = -1;
    addImages(res.images, true);
    const bad = res.images.filter((i) => i.error).length;
    log(`Opened ${res.folder}: ${res.images.length} image${res.images.length === 1 ? "" : "s"}` +
      (bad ? `, ${bad} can't be read` : ""), "dim");
    if (!res.images.length && !quiet) toast("No images in that folder. Tick Subfolders to look deeper.", "");
  } catch (e) {
    if (!quiet) fail(e);
  }
}

async function pickFolder() {
  try {
    const res = await api("pick-folder", { title: "Choose the folder with your images", initial: state.folder || settings.lastFolder });
    if (res.path) await scanFolder(res.path);
  } catch (e) {
    fail(e);
    $("#folderPath").focus();
  }
}

async function pickImages() {
  try {
    const res = await api("pick-images", { initial: state.folder || settings.lastFolder });
    if (!res.images.length) return;
    const n = addImages(res.images, false);
    log(`Added ${n} image${n === 1 ? "" : "s"}`, "dim");
  } catch (e) { fail(e); }
}

// ---------- image list ----------
function visibleIndexes() {
  const q = $("#filter").value.trim().toLowerCase();
  return state.images.map((_, i) => i).filter((i) => !q || state.images[i].name.toLowerCase().includes(q));
}

function rowHTML(img, i) {
  const size = img.error ? `<span class="err">${esc(img.error)}</span>` : `<span>${img.width}×${img.height}</span>`;
  const tag = img.caption ? `<span class="tag" title="${esc(img.caption)}">${esc(img.caption)}</span>` : "";
  return `<div class="row${i === state.sel ? " sel" : ""}${img.enabled ? "" : " off"}" data-i="${i}" role="option" aria-selected="${i === state.sel}">
    <input type="checkbox" ${img.enabled ? "checked" : ""} ${img.error ? "disabled" : ""} aria-label="Include ${esc(img.name)}">
    <img class="thumb" loading="lazy" alt="" src="${img.error ? "" : thumbURL(img.path, 160)}">
    <div><div class="name" title="${esc(img.path)}">${esc(img.name)}</div><div class="sub">${size}${tag}</div></div>
  </div>`;
}

function renderList() {
  const list = $("#list");
  const has = state.images.length > 0;
  list.hidden = !has;
  $("#empty").hidden = has;
  list.innerHTML = visibleIndexes().map((i) => rowHTML(state.images[i], i)).join("");
  renderCount();
}

function renderCount() {
  const n = ticked().length;
  $("#count").textContent = state.images.length ? `${n} of ${state.images.length} ticked` : "";
  $("#buildLabel").textContent = state.building ? "Cancel" : n ? `Build ${n} loading screen${n === 1 ? "" : "s"}` : "Build";
}

function updateRow(i) {
  const old = $(`#list .row[data-i="${i}"]`);
  if (!old) return;
  const tmp = document.createElement("div");
  tmp.innerHTML = rowHTML(state.images[i], i);
  old.replaceWith(tmp.firstElementChild);
}

function select(i, scroll) {
  if (i < 0 || i >= state.images.length) return;
  const prev = state.sel;
  state.sel = i;
  if (prev >= 0) updateRow(prev);
  updateRow(i);
  if (scroll) $(`#list .row[data-i="${i}"]`)?.scrollIntoView({ block: "nearest" });
  renderPreview();
}

function step(dir) {
  const vis = visibleIndexes();
  if (!vis.length) return;
  const at = vis.indexOf(state.sel);
  const next = vis[Math.min(vis.length - 1, Math.max(0, at < 0 ? 0 : at + dir))];
  select(next, true);
}

// ---------- preview ----------
function renderPreview() {
  const stage = $("#stage");
  const ratio = currentRatio();
  stage.style.setProperty("--ratio", ratio > 0 ? ratio : 16 / 9);
  stage.classList.toggle("fill", settings.mode === "fill");
  stage.classList.toggle("stretch", settings.mode === "stretch");

  const img = state.images[state.sel];
  const imgEl = $("#stageImg");
  const one = $("#captionOne");
  $("#stageEmpty").hidden = !!img;
  imgEl.hidden = !img || !!img.error;
  if (img && !img.error) {
    const url = thumbURL(img.path, 1600);
    if (imgEl.dataset.src !== url) { imgEl.src = url; imgEl.dataset.src = url; }
  }
  $("#stageCaption").textContent = img ? img.caption : "";
  $("#stageName").textContent = img ? img.name : "";
  const vis = visibleIndexes();
  $("#stagePos").textContent = img ? `${vis.indexOf(state.sel) + 1} of ${vis.length}` : "";
  $("#prev").disabled = $("#next").disabled = !img;
  if (document.activeElement !== one) one.value = img ? img.caption : "";
  one.disabled = !img;
  $("#captionCount").textContent = img && img.caption ? `${img.caption.length} / 1000` : "";

  let note = "Close to what you'll see in game. Skyrim adds its own mist, and UI mods can move the text.";
  if (img && img.error) note = `This file can't be used: ${img.error}`;
  else if (img && !img.enabled) note = "This image is unticked and won't be built.";
  $("#stageNote").textContent = note;
}

// ---------- captions ----------
function setCaption(i, text) {
  const img = state.images[i];
  img.caption = text;
  savedCaptions[img.path] = text;
}

function bulkCaptions(fn, message) {
  const targets = ticked();
  if (!targets.length) { toast("Tick some images first.", ""); return; }
  const before = state.images.map((i) => i.caption);
  let changed = 0;
  for (const img of targets) {
    const next = fn(img);
    if (next !== undefined && next !== img.caption) {
      setCaption(state.images.indexOf(img), next);
      changed++;
    }
  }
  saveCaptions();
  renderList();
  renderPreview();
  if (!changed) { toast("Nothing to change.", ""); return; }
  toast(message(changed), "", [["Undo", () => {
    before.forEach((c, i) => setCaption(i, c));
    saveCaptions();
    renderList();
    renderPreview();
  }]]);
}
const plural = (n) => `${n} screen${n === 1 ? "" : "s"}`;

// ---------- settings ----------
function renderSettings() {
  for (const el of $$("[data-key]")) {
    const key = el.dataset.key;
    if (el.classList.contains("seg")) {
      for (const b of el.querySelectorAll("button")) b.setAttribute("aria-pressed", String(b.dataset.v === String(settings[key])));
    } else if (el.type === "checkbox") {
      el.checked = !!settings[key];
    } else if (document.activeElement !== el) {
      el.value = settings[key] ?? "";
    }
  }
  $("#customAspect").hidden = settings.aspect !== "custom";
  $("#detected").textContent = `Your screen looks like ${screenAspect()}.`;
  $("#modeHelp").textContent = MODE_HELP[settings.mode] || "";
  $("#pluginName").placeholder = (settings.modName.trim() || "CustomLoadingScreens").replace(/[^A-Za-z0-9_-]+/g, "_") + ".esp";
  $("#recursive").checked = !!settings.recursive;
  if (document.activeElement !== $("#outputDir")) $("#outputDir").value = settings.outputDir;
}

function setSetting(key, value) {
  if (["maxSize", "fov", "sizePct", "shiftX", "shiftY"].includes(key)) value = Number(value);
  settings[key] = value;
  saveSettings();
  renderSettings();
  renderPreview();
}

// ---------- build ----------
function buildOptions(outputDir, ratio) {
  return {
    modName: settings.modName, pluginName: settings.pluginName, outputDir, author: settings.author,
    screenRatio: ratio, mode: settings.mode, maxSize: settings.maxSize, format: settings.format,
    mipmaps: settings.mipmaps, prefer: settings.prefer, mainMenu: settings.mainMenu,
    light: settings.light, zip: settings.zip, fov: settings.fov,
    placement: { sizePct: settings.sizePct || 100, shiftX: settings.shiftX || 0, shiftY: settings.shiftY || 0 },
  };
}

async function startJob(body, message) {
  try {
    await api("build", body);
  } catch (e) { fail(e); return; }
  state.building = true;
  state.since = 0;
  log(message, "dim");
  setBuilding(true);
  poll();
}

async function buildTest() {
  if (state.building) return;
  const outputDir = $("#outputDir").value.trim();
  if (!outputDir) { toast("Choose where to save the mod first.", ""); $("#outputDir").focus(); return; }
  const ratio = currentRatio();
  if (!(ratio > 0)) { toast("The custom aspect ratio should look like 21:9 or 2.33.", "bad"); return; }
  await startJob({ options: buildOptions(outputDir, ratio), items: [], test: true },
    `Building the placement test into ${outputDir}`);
}

async function build() {
  if (state.building) {
    await api("cancel").catch(fail);
    return;
  }
  const items = ticked().map((i) => ({ path: i.path, caption: i.caption }));
  if (!items.length) { toast(state.images.length ? "Tick at least one image to build." : "Open a folder of images first.", ""); return; }
  const outputDir = $("#outputDir").value.trim();
  if (!outputDir) { toast("Choose where to save the mod.", ""); $("#outputDir").focus(); return; }
  const ratio = currentRatio();
  if (!(ratio > 0)) { toast("The custom aspect ratio should look like 21:9 or 2.33.", "bad"); switchTab("settings"); return; }

  await startJob({ options: buildOptions(outputDir, ratio), items }, `Building ${plural(items.length)} into ${outputDir}`);
}

function setBuilding(on) {
  const b = $("#build");
  b.classList.toggle("running", on);
  b.querySelector("use").setAttribute("href", on ? "#i-stop" : "#i-play");
  $("#progress").hidden = !on;
  if (on) $("#bar").style.width = "0";
  for (const id of ["#openFolder", "#addImages", "#rescan", "#emptyOpen", "#buildTest"]) $(id).disabled = on;
  renderCount();
}

async function poll() {
  let st;
  try { st = await api("status", { since: state.since }); } catch (e) { fail(e); setTimeout(poll, 1000); return; }
  for (const line of st.log || []) log(line);
  state.since = st.next || state.since;
  if (st.total) $("#bar").style.width = `${(100 * st.done) / st.total}%`;
  if (st.running) { setTimeout(poll, 250); return; }

  state.building = false;
  setBuilding(false);
  if (st.error) {
    log(st.error === "cancelled" ? "Build cancelled." : "Build failed: " + st.error, st.error === "cancelled" ? "warn" : "bad");
    if (st.error !== "cancelled") toast("Build failed: " + st.error, "bad");
    return;
  }
  const r = st.result;
  const name = r.pluginPath.split(/[\\/]/).pop();
  log(`Done: ${plural(r.count)} in ${name}${r.light ? " (ESL flagged)" : ""}`, "good");
  if (r.zipPath) log(`Install with your mod manager: ${r.zipPath}`, "good");
  else log(`Mod folder: ${r.modDir}`, "good");
  const actions = [["Open mod folder", () => api("reveal", { path: r.modDir }).catch(fail)]];
  if (r.zipPath) actions.push(["Show zip", () => api("reveal", { path: r.zipPath }).catch(fail)]);
  toast(`Built ${plural(r.count)}.`, "good", actions, 12000);
}

// ---------- tabs ----------
function switchTab(name) {
  for (const t of $$(".tab")) t.setAttribute("aria-selected", String(t.dataset.tab === name));
  $("#page-preview").hidden = name !== "preview";
  $("#page-settings").hidden = name !== "settings";
}

// ---------- wiring ----------
function wire() {
  $("#version").textContent = VERSION === "dev" ? "development build" : "v" + VERSION;
  $("#openFolder").onclick = pickFolder;
  $("#emptyOpen").onclick = pickFolder;
  $("#addImages").onclick = pickImages;
  $("#rescan").onclick = () => scanFolder($("#folderPath").value);
  $("#folderForm").onsubmit = (e) => { e.preventDefault(); scanFolder($("#folderPath").value); };
  $("#recursive").onchange = (e) => { settings.recursive = e.target.checked; saveSettings(); if (state.folder) scanFolder(state.folder); };
  $("#filter").oninput = () => { renderList(); renderPreview(); };

  $("#checkAll").onclick = () => { state.images.forEach((i) => { if (usable(i)) i.enabled = true; }); renderList(); renderPreview(); };
  $("#checkNone").onclick = () => { state.images.forEach((i) => { i.enabled = false; }); renderList(); renderPreview(); };

  const list = $("#list");
  list.addEventListener("click", (e) => {
    const row = e.target.closest(".row");
    if (!row) return;
    const i = Number(row.dataset.i);
    if (e.target.matches("input[type=checkbox]")) {
      state.images[i].enabled = e.target.checked;
      updateRow(i);
      renderCount();
      if (i === state.sel) renderPreview();
      return;
    }
    select(i);
    list.focus({ preventScroll: true });
  });
  list.addEventListener("keydown", (e) => {
    if (e.key === "ArrowDown") { step(1); e.preventDefault(); }
    else if (e.key === "ArrowUp") { step(-1); e.preventDefault(); }
    else if (e.key === " " && state.sel >= 0 && usable(state.images[state.sel])) {
      const img = state.images[state.sel];
      img.enabled = !img.enabled;
      updateRow(state.sel);
      renderCount();
      renderPreview();
      e.preventDefault();
    }
  });
  $("#prev").onclick = () => step(-1);
  $("#next").onclick = () => step(1);

  $("#captionOne").addEventListener("input", (e) => {
    if (state.sel < 0) return;
    setCaption(state.sel, e.target.value);
    saveCaptions();
    $("#stageCaption").textContent = e.target.value;
    $("#captionCount").textContent = e.target.value ? `${e.target.value.length} / 1000` : "";
    updateRow(state.sel);
  });
  const allText = () => $("#captionAll").value.trim();
  $("#applyAll").onclick = () => {
    const t = allText();
    if (!t) { toast("Write the text first, in “Text for every screen”.", ""); $("#captionAll").focus(); return; }
    bulkCaptions(() => t, (n) => `Text applied to ${plural(n)}.`);
  };
  $("#applyEmpty").onclick = () => {
    const t = allText();
    if (!t) { toast("Write the text first, in “Text for every screen”.", ""); $("#captionAll").focus(); return; }
    bulkCaptions((img) => (img.caption ? undefined : t), (n) => `Text added to ${plural(n)} that had none.`);
  };
  $("#useNames").onclick = () => bulkCaptions((img) => stem(img.name).replace(/[_]+/g, " ").trim(),
    (n) => `File names used as text on ${plural(n)}.`);
  $("#clearAll").onclick = () => bulkCaptions(() => "", (n) => `Text cleared from ${plural(n)}.`);

  for (const t of $$(".tab")) t.onclick = () => switchTab(t.dataset.tab);

  for (const seg of $$(".seg[data-key]")) {
    seg.addEventListener("click", (e) => {
      const b = e.target.closest("button");
      if (!b) return;
      const key = seg.dataset.key;
      setSetting(key, key === "maxSize" ? Number(b.dataset.v) : b.dataset.v);
      if (key === "aspect" && b.dataset.v === "custom") $("#customAspect").focus();
    });
  }
  for (const el of $$("input[data-key]")) {
    el.addEventListener(el.type === "checkbox" ? "change" : "input", () =>
      setSetting(el.dataset.key, el.type === "checkbox" ? el.checked : el.value));
  }
  $("#outputDir").addEventListener("input", (e) => { settings.outputDir = e.target.value; settings.outputAuto = false; saveSettings(); });
  $("#pickOutput").onclick = async () => {
    try {
      const res = await api("pick-folder", { title: "Where should the mod be saved?", initial: settings.outputDir });
      if (res.path) { settings.outputDir = res.path; settings.outputAuto = false; saveSettings(); renderSettings(); }
    } catch (e) { fail(e); $("#outputDir").focus(); }
  };
  $("#resetSettings").onclick = () => {
    const keep = { outputDir: settings.outputDir, outputAuto: settings.outputAuto, lastFolder: settings.lastFolder };
    settings = Object.assign({}, DEFAULTS, keep, { aspect: screenAspect(), version: SETTINGS_VERSION });
    saveSettings();
    renderSettings();
    renderPreview();
    toast("Settings reset.", "");
  };
  $("#build").onclick = build;
  $("#buildTest").onclick = buildTest;

  window.addEventListener("keydown", (e) => {
    if ((e.ctrlKey || e.metaKey) && e.key === "o") { e.preventDefault(); pickFolder(); }
  });
}

// ---------- start ----------
if (!settings.aspect) settings.aspect = screenAspect();
wire();
renderSettings();
renderList();
renderPreview();
log("Open a folder of images, tick the ones you want, then build.", "dim");
if (settings.lastFolder) scanFolder(settings.lastFolder, true);
