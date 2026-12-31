# Electron qualification probe

This is a local rendering comparison, not a Docket desktop implementation.
It runs one static local page in a sandboxed renderer, with context isolation
and Node integration disabled. The preload emits a readiness signal only
when Electron reports a sandboxed renderer and the page heading is present.
No workspace or remote content is loaded.

Use the official Electron `45.8.3` Linux amd64 archive, verify it against the
release checksum, and extract it without elevating privileges. From the
installed Ubuntu VM's normal graphical session:

```sh
/path/to/electron /path/to/spikes/desktop/electron
```

Require both readable **Docket Electron probe** text in the window and
`electron-probe-sandboxed-renderer-ready` in the terminal. Do not pass
`--no-sandbox` or change AppArmor settings. A pass qualifies this probe only;
it does not qualify a Docket package or its workspace workflow.
