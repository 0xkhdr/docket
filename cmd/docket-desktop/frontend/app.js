import { Call } from "/wails/runtime.js";

const service = "github.com/0xkhdr/docket/cmd/docket-desktop/internal/desktop.Desktop";
const call = (method, ...args) => Call.ByName(`${service}.${method}`, ...args);
const byID = id => document.getElementById(id);
const controls = byID("controls");
const status = byID("status");
const body = byID("body");
let project;
let opened;

async function run(action) {
  controls.disabled = true;
  status.textContent = "Working…";
  try {
    status.textContent = (await action()) || "Ready.";
  } catch (error) {
    status.textContent = error?.message || String(error);
  } finally {
    controls.disabled = false;
  }
}

function button(label, action) {
  const element = document.createElement("button");
  element.type = "button";
  element.textContent = label;
  element.addEventListener("click", () => run(action));
  return element;
}

function renderList(id, items, empty, renderItem) {
  const list = byID(id);
  list.replaceChildren();
  for (const item of items ?? []) {
    const row = document.createElement("li");
    renderItem(row, item);
    list.append(row);
  }
  if (!list.children.length) {
    const row = document.createElement("li");
    row.textContent = empty;
    list.append(row);
  }
}

async function listProjects() {
  const projects = await call("ListProjects");
  renderList("projects", projects, "No projects yet.", (row, item) => {
    row.append(button(item.path, () => openProject(item)));
  });
}

async function openProject(item) {
  const dockets = await call("ListDockets", item.id);
  project = item;
  byID("project").textContent = item.path;
  byID("create-docket").hidden = false;
  renderList("dockets", dockets, "No Dockets in this project.", (row, docket) => {
    row.append(`${docket.title} `, ...["note", "spec"].map(kind =>
      button(`Open ${kind}`, () => openDocument(docket.id, docket.title, kind))));
  });
}

function dirty() {
  return opened && body.value !== opened.baseline;
}

function requireClean() {
  if (dirty()) throw new Error("Save or discard your unsaved changes before opening another revision. Copy your draft first if you need to keep it.");
}

function showDocument(docketID, title, kind, revision, text) {
  byID("editor").hidden = false;
  byID("document").textContent = `${title} · ${kind} · revision ${revision}${revision === 0 ? " (not yet saved)" : ""}`;
  body.value = text;
  // Use the textarea's normalized value for dirty checks (e.g. CRLF input).
  opened = { docketID, title, kind, revision, baseline: body.value };
}

async function openDocument(docketID, title, kind) {
  requireClean();
  const doc = await call("ReadDocument", docketID, kind);
  showDocument(docketID, title, kind, doc.revision, doc.body);
}

function onSubmit(id, action) {
  byID(id).addEventListener("submit", event => {
    event.preventDefault();
    run(action);
  });
}

onSubmit("add-project", async () => {
  const item = await call("AddProject", byID("path").value);
  byID("path").value = "";
  await listProjects();
  await openProject(item);
  return "Project added.";
});

onSubmit("create-docket", async () => {
  const docket = await call("CreateDocket", project.id, byID("title").value);
  byID("title").value = "";
  await openProject(project);
  return `Created Docket: ${docket.title}`;
});

onSubmit("search", async () => {
  const results = await call("Search", byID("query").value);
  renderList("results", results, "No matches.", (row, item) => {
    const match = item.kind || "title";
    const kind = item.kind || "note";
    row.append(button(`${item.title} · ${match} match → open ${kind}`,
      () => openDocument(item.docket_id, item.title, kind)));
  });
});

byID("refresh").addEventListener("click", () => run(listProjects));
byID("reload").addEventListener("click", () => run(() =>
  openDocument(opened.docketID, opened.title, opened.kind)));
byID("discard").addEventListener("click", () => {
  body.value = opened.baseline;
  status.textContent = "Unsaved changes discarded. Reload to read the latest saved revision.";
});
byID("save").addEventListener("click", () => run(async () => {
  const { docketID, title, kind, revision } = opened;
  if (revision > 0 && !dirty()) return "No changes to save.";
  // Always save against the loaded revision. A conflict leaves the editor intact.
  const doc = await call("SaveDocument", docketID, kind, revision, body.value);
  showDocument(docketID, title, kind, doc.revision, doc.body);
  return `Saved revision ${doc.revision}.`;
}));

run(async () => {
  byID("workspace").textContent = await call("WorkspacePath");
  await listProjects();
});
