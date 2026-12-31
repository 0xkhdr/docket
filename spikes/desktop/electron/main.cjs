// Qualification probe only. Run with stock Chromium sandbox settings.
const { app, BrowserWindow, ipcMain } = require("electron");

let ready = false;
app.whenReady().then(async () => {
  const window = new BrowserWindow({
    width: 640,
    height: 360,
    webPreferences: {
      sandbox: true,
      contextIsolation: true,
      nodeIntegration: false,
      preload: require("node:path").join(__dirname, "preload.cjs"),
    },
  });
  window.webContents.setWindowOpenHandler(() => ({ action: "deny" }));
  window.webContents.on("will-navigate", (event) => event.preventDefault());
  window.webContents.on("render-process-gone", (_event, details) => {
    console.error("electron-probe-renderer-gone:", details.reason);
    app.exit(1);
  });
  ipcMain.on("probe-ready", (event) => {
    if (event.sender !== window.webContents) return;
    ready = true;
    console.log("electron-probe-sandboxed-renderer-ready");
  });
  await window.loadFile(require("node:path").join(__dirname, "index.html"));
  setTimeout(() => app.exit(ready ? 0 : 1), 8000);
}).catch((error) => {
  console.error(error.message);
  app.exit(1);
});
