const { ipcRenderer } = require("electron");

window.addEventListener("DOMContentLoaded", () => {
  if (process.sandboxed === true && document.querySelector("h1")) {
    ipcRenderer.send("probe-ready");
  }
});
