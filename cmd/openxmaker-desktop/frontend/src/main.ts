import "./style.css";
import { cameraStateLabel, decideFrame, shouldRequestFrame, type CameraStatus, type ShownCamera } from "./camera_present";

const app = document.querySelector<HTMLDivElement>("#app");
if (!app) {
  throw new Error("missing app root");
}

app.innerHTML = `
  <div class="window">
    <section class="panel connection">
      <h1>Printer connection</h1>
      <div class="connect-row">
        <input id="address" type="text" spellcheck="false" autocomplete="off" placeholder="Printer IP address" />
        <button id="connect" class="primary" type="button">Connect</button>
        <button id="disconnect" class="secondary" type="button">Disconnect</button>
      </div>
      <div class="status-line">
        <span id="dot" class="dot"></span>
        <span id="connection-label">Disconnected</span>
      </div>
      <div id="identity" class="identity">—</div>
      <div class="meta">Last successful update: <span id="last-update">—</span></div>
      <div id="error" class="error" hidden></div>
    </section>

    <section class="split">
      <article class="panel">
        <h2>Nozzle temperature</h2>
        <div id="nozzle-current" class="metric warm">—</div>
        <div class="meta">Target: <span id="nozzle-target">—</span></div>
      </article>
      <article class="panel">
        <h2>Printer status</h2>
        <div id="ready-label" class="metric">—</div>
        <div id="status-message" class="meta">—</div>
        <div id="recovery" class="meta">—</div>
      </article>
    </section>

    <section class="panel">
      <div class="progress-head">
        <h2>Print progress</h2>
        <span id="progress-percent">—</span>
      </div>
      <div class="bar"><div id="progress-bar"></div></div>
      <div class="progress-meta">
        <div>
          <div class="meta">Last reported file</div>
          <div id="current-file">—</div>
        </div>
        <div>
          <div class="meta">Elapsed time</div>
          <div id="elapsed">—</div>
        </div>
      </div>
    </section>

    <section class="panel model-panel">
      <h2>Model preparation</h2>
      <div class="meta">Source file</div>
      <div class="connect-row">
        <input id="model-source" type="text" readonly placeholder="No file selected" />
        <button id="model-browse" class="primary" type="button">Browse</button>
      </div>
      <div class="model-meta">
        <div>
          <div class="meta">Model dimensions</div>
          <div id="model-dimensions">—</div>
        </div>
        <div>
          <div class="meta">Layers</div>
          <div id="model-layers">—</div>
        </div>
        <div>
          <div class="meta">Estimated print time</div>
          <div id="model-time">—</div>
        </div>
        <div>
          <div class="meta">Estimated filament</div>
          <div id="model-filament">—</div>
        </div>
      </div>
      <div class="model-actions">
        <button id="model-action" class="primary grow" type="button">Convert &amp; Validate</button>
        <button id="model-clear" class="secondary" type="button">Clear</button>
      </div>
      <div id="model-status" class="model-status">No file selected</div>
      <div id="model-error" class="error" hidden></div>
      <div id="model-prepared-name" class="identity">—</div>
      <div id="model-prepared-size" class="meta">—</div>
      <div class="model-footer">
        <button id="model-save" class="linkish" type="button">Save Xcode as...</button>
        <details>
          <summary>Validation details</summary>
          <pre id="model-details">—</pre>
        </details>
      </div>
    </section>

    <section class="panel camera-panel">
      <div class="panel-title">
        <h2>Printer camera</h2>
        <label class="camera-rate">Refresh
          <select id="camera-fps">
            <option value="1">1 FPS</option>
            <option value="2" selected>2 FPS</option>
            <option value="5">5 FPS</option>
          </select>
        </label>
      </div>
      <div class="camera-frame">
        <img id="camera-image" alt="Printer camera" hidden />
        <div class="placeholder-body" id="camera-placeholder">Camera is unavailable until a printer is connected.</div>
      </div>
      <div id="camera-state" class="meta">Disconnected</div>
      <div class="meta">Last successful frame: <span id="camera-last-frame">—</span></div>
      <div class="placeholder-body" id="camera-message">Camera is unavailable until a printer is connected.</div>
      <button id="camera-toggle" class="secondary" type="button" disabled>Enable camera</button>
    </section>

    <section class="split reserved">
      <article class="panel upload-panel">
        <div class="panel-title">
          <h2>Printer upload</h2>
        </div>
        <div class="upload-card">
          <div class="upload-row">
            <span class="meta">Prepared model</span>
            <span id="upload-validated" class="ok-text">—</span>
          </div>
          <div id="upload-file" class="identity">—</div>
          <div id="upload-bytes" class="meta">—</div>
          <div class="upload-row">
            <span class="meta">Printer readiness</span>
            <span id="upload-ready">—</span>
          </div>
          <div class="upload-row">
            <span class="meta">Printer storage</span>
            <span id="upload-count">—</span>
          </div>
          <div id="upload-warning" class="warn-box" hidden></div>
          <label id="upload-ack-row" class="ack-row" hidden>
            <input id="upload-ack" type="checkbox" />
            <span>I understand an upload may remove an older stored file</span>
          </label>
          <div id="upload-history" class="meta"></div>
        </div>
        <button id="upload-check" class="secondary upload-button" type="button">Check printer readiness and storage</button>
        <button id="upload-authorize" class="secondary upload-button" type="button">Authorize upload</button>
        <button id="upload-send" class="primary upload-button" type="button">Upload to printer</button>
        <div class="meta">Upload status</div>
        <ol id="upload-stages" class="stages">
          <li data-stage="Check printer readiness">Check printer readiness</li>
          <li data-stage="Transfer validated payload">Transfer validated payload</li>
          <li data-stage="Verify stored file size and SHA-256">Verify stored file size and SHA-256</li>
          <li data-stage="Check printer recovery status">Check printer recovery status</li>
        </ol>
        <div id="upload-message" class="notice">Uploading does not start printing.</div>
        <button id="upload-recover" class="secondary" type="button" hidden>Check recovery</button>
        <details>
          <summary>Upload details</summary>
          <pre id="upload-details">—</pre>
        </details>
      </article>
      <article class="panel">
        <div class="panel-title"><h2>Stored printer files</h2><button id="files-refresh" class="secondary" type="button">Refresh</button></div>
        <div id="files-message" class="meta">Stored files are unavailable until a printer is connected.</div>
        <div id="files-prepare-note" class="meta" hidden></div>
        <div id="files-list"></div>
        <div id="download-message" class="meta"></div>
      </article>
    </section>

    <section class="panel upload-panel">
      <div class="panel-title"><h2>Print control</h2></div>
      <div class="upload-card">
        <div class="upload-row"><span class="meta">Prepared model</span><span id="print-prepared" class="identity">—</span></div>
        <div class="upload-row"><span class="meta">Stored verification</span><span id="print-verified" class="ok-text">—</span></div>
        <div id="print-file" class="identity">—</div>
        <div class="upload-row"><span class="meta">Estimated print time</span><span id="print-time">—</span></div>
        <div class="upload-row"><span class="meta">Estimated filament</span><span id="print-filament">—</span></div>
        <div class="upload-row"><span class="meta">Printer readiness</span><span id="print-ready">—</span></div>
      </div>
      <label id="print-ack-row" class="ack-row" hidden>
        <input id="print-ack" type="checkbox" />
        <span>The build plate is clear and the printer is physically ready</span>
      </label>
      <button id="print-check" class="secondary upload-button" type="button">Check print readiness</button>
      <button id="print-authorize" class="secondary upload-button" type="button">Authorize print</button>
      <button id="print-begin" class="primary upload-button" type="button">Start print</button>
      <div id="print-message" class="notice">Print start requires separate authorization. Uploading does not start printing.</div>
      <div class="upload-row"><span class="meta">Nozzle</span><span id="print-nozzle">—</span></div>
      <div class="upload-row"><span class="meta">Print progress</span><span id="print-progress">—</span></div>
      <div class="upload-row"><span class="meta">Elapsed</span><span id="print-elapsed">—</span></div>
      <div class="control-row">
        <button id="print-pause" type="button" disabled>Pause</button>
        <button id="print-resume" type="button" disabled>Resume</button>
        <button id="print-stop" type="button" disabled>Stop</button>
      </div>
      <div id="print-history" class="meta"></div>
      <button id="print-resolve" class="secondary" type="button" hidden>I inspected the printer</button>
      <div id="print-controls" class="meta"></div>
      <details><summary>Print details</summary><pre id="print-details">—</pre></details>
    </section>

    <section class="panel log-panel">
      <h2>Activity log</h2>
      <pre id="log"></pre>
    </section>

    <footer>
      <span id="footer">Disconnected · Read-only monitoring</span>
      <span id="app-version">OpenXMaker</span>
    </footer>
  </div>
`;

const addressInput = document.querySelector<HTMLInputElement>("#address")!;
const connectButton = document.querySelector<HTMLButtonElement>("#connect")!;
const disconnectButton = document.querySelector<HTMLButtonElement>("#disconnect")!;
const modelSource = document.querySelector<HTMLInputElement>("#model-source")!;
const modelBrowse = document.querySelector<HTMLButtonElement>("#model-browse")!;
const modelAction = document.querySelector<HTMLButtonElement>("#model-action")!;
const modelClear = document.querySelector<HTMLButtonElement>("#model-clear")!;
const modelSave = document.querySelector<HTMLButtonElement>("#model-save")!;
const uploadCheck = document.querySelector<HTMLButtonElement>("#upload-check")!;
const uploadAuthorize = document.querySelector<HTMLButtonElement>("#upload-authorize")!;
const uploadSend = document.querySelector<HTMLButtonElement>("#upload-send")!;
const uploadRecover = document.querySelector<HTMLButtonElement>("#upload-recover")!;
const uploadAck = document.querySelector<HTMLInputElement>("#upload-ack")!;

let appliedGeneration = 0;
let refreshInFlight = false;
let addressEdited = false;
let uploadSubmit = false;
let seenPreflight = 0;
let seenPrintPreflight = 0;
let lastUploadView: DesktopView | null = null;
let filesRenderKey = "";
let uploadAckSeq = 0;
let printConfirmSeq = 0;
let cameraObjectURL = "";
let cameraFrameInFlight = false;
let cameraFramePending = false;
let shownCamera: ShownCamera = { activation: 0, generation: 0 };
let latestCameraView: DesktopView | null = null;

function api() {
  const bound = window.go?.main?.App;
  if (!bound) {
    throw new Error("desktop backend is unavailable");
  }
  return bound;
}

function renderStoredFiles(view: DesktopView) {
  const filesList = document.getElementById("files-list");
  if (!filesList) {
    return;
  }
  const key = JSON.stringify({
    session: view.session,
    address: view.address,
    files: view.files || [],
    connection: view.connection,
  });
  if (key !== filesRenderKey) {
    filesRenderKey = key;
    filesList.replaceChildren();
    for (const file of view.files || []) {
      const row = document.createElement("div");
      row.className = "file-row";
      const label = document.createElement("span");
      label.textContent = file.size ? `${file.name} · ${file.size}` : file.name;
      const actions = document.createElement("div");
      actions.className = "file-actions";
      const printButton = document.createElement("button");
      printButton.type = "button";
      printButton.textContent = "Print";
      printButton.dataset.file = file.name;
      const inventorySession = view.session;
      const inventoryAddress = view.address;
      printButton.addEventListener("click", () => {
        setText("download-message", `Preparing stored file ${file.name}. This does not start a print.`);
        void api().PrepareStoredFile(file.name, inventorySession, inventoryAddress).then(render).catch(async (err) => {
          const next = await api().GetSnapshot();
          render(next);
          setText("download-message", next.downloadMessage || next.modelError || String(err));
        });
      });
      const button = document.createElement("button");
      button.type = "button";
      button.textContent = "Download";
      button.dataset.file = file.name;
      button.addEventListener("click", () => {
        void api().DownloadStoredFile(file.name).then(render).catch(async (err) => {
          const next = await api().GetSnapshot();
          render(next);
          if (!next.downloadMessage) {
            setText("download-message", String(err));
          }
        });
      });
      actions.append(printButton, button);
      row.append(label, actions);
      filesList.append(row);
    }
  }
  filesList.querySelectorAll<HTMLButtonElement>("button").forEach((button) => {
    if (button.textContent === "Print") {
      button.disabled = !view.filesCanPrepare || view.uploadBusy || view.modelBusy;
    } else {
      button.disabled = view.connection !== "connected" || view.modelBusy;
    }
  });
}

function preparedSizeLabel(value: string) {
  const size = (value || "").split(" · ")[0];
  return size ? `${size} · SHA-256 verified` : "—";
}

function setText(id: string, value: string) {
  const node = document.getElementById(id);
  if (node) {
    node.textContent = value || "—";
  }
}

function renderUpload(view: DesktopView) {
  lastUploadView = view;
  const validated = view.modelState === "passed";
  setText("upload-validated", validated ? "Validated" : "—");
  setText("upload-file", validated ? view.modelPreparedName : "—");
  setText("upload-bytes", validated ? preparedSizeLabel(view.modelPreparedSize) : "—");
  setText("upload-ready", view.uploadReady);
  setText("upload-count", view.uploadStoredCount);
  setText("upload-message", view.uploadMessage || "Uploading does not start printing.");
  setText("upload-details", view.uploadDetails);
  setText("upload-history", view.uploadHistory);
  const warning = document.getElementById("upload-warning");
  const ackRow = document.getElementById("upload-ack-row");
  if (view.uploadPreflight !== seenPreflight) {
    seenPreflight = view.uploadPreflight;
    uploadAck.checked = false;
  }
  if (warning) {
    warning.hidden = !view.uploadStorageWarning;
    warning.textContent = view.uploadStorageText;
  }
  if (ackRow) {
    ackRow.hidden = !view.uploadStorageWarning;
  }
  const prepared = view.connection === "connected" && view.modelState === "passed" && !view.uploadBusy;
  const uploadLocked = view.uploadBusy && view.uploadState === "in_progress";
  uploadAck.disabled = uploadLocked || !view.uploadStorageWarning;
  uploadCheck.disabled = !prepared;
  uploadAuthorize.disabled = !prepared || !view.uploadCanAuthorize || view.uploadCanSend || view.uploadPreflight === 0 || (view.uploadStorageWarning && !uploadAck.checked);
  uploadSend.disabled = !prepared || !view.uploadCanSend || (view.uploadStorageWarning && !uploadAck.checked);
  uploadRecover.hidden = !view.uploadCanRecover;
  uploadRecover.disabled = view.uploadBusy || !view.uploadCanRecover;
  document.querySelectorAll("#upload-stages li").forEach((item) => {
    item.classList.toggle("active", item.getAttribute("data-stage") === view.uploadStage);
  });
}

function render(view: DesktopView) {
  if (view.generation < appliedGeneration) {
    return;
  }
  appliedGeneration = view.generation;
  if (!addressEdited && document.activeElement !== addressInput) {
    addressInput.value = view.address || view.savedAddress || "";
  }
  setText("connection-label", view.connectionLabel);
  setText("identity", view.identity);
  setText("last-update", view.lastUpdate);
  setText("nozzle-current", view.nozzleCurrent);
  setText("nozzle-target", view.nozzleTarget);
  setText("ready-label", view.readyLabel);
  setText("status-message", view.statusMessage);
  setText("recovery", view.recovery === "None" ? "No recovery required" : view.recovery);
  setText("progress-percent", view.progressPercent);
  setText("current-file", view.currentFile);
  setText("elapsed", view.elapsed);
  setText("footer", view.footer);
  setText("app-version", view.appVersion ? `OpenXMaker ${view.appVersion}` : "OpenXMaker");
  setText("print-verified", view.printVerified);
  const printVerified = document.getElementById("print-verified");
  if (printVerified) {
    printVerified.className = view.printVerified === "Stored and verified" ? "ok-text" : "meta";
  }
  setText("print-prepared", view.printPrepared);
  setText("print-file", view.printFile);
  renderCamera(view);
  setText("files-message", view.filesMessage);
  setText("download-message", view.downloadMessage);
  const filesRefresh = document.querySelector<HTMLButtonElement>("#files-refresh");
  if (filesRefresh) filesRefresh.disabled = view.connection !== "connected" || view.uploadBusy || view.modelBusy;
  const cameraToggle = document.querySelector<HTMLButtonElement>("#camera-toggle");
  if (cameraToggle) {
    cameraToggle.disabled = view.connection !== "connected";
    cameraToggle.textContent = view.cameraEnabled ? "Disable camera" : "Enable camera";
  }
  const cameraFPS = document.querySelector<HTMLSelectElement>("#camera-fps");
  if (cameraFPS) {
    cameraFPS.disabled = view.connection !== "connected";
    if (document.activeElement !== cameraFPS) {
      cameraFPS.value = String(view.cameraFps || 2);
    }
  }
  renderStoredFiles(view);
  const filesNote = document.getElementById("files-prepare-note");
  if (filesNote) {
    filesNote.hidden = !view.filesPrepareNote || view.connection !== "connected" || !(view.files || []).length;
    filesNote.textContent = view.filesPrepareNote || "";
  }
  const printHasModel = Boolean(view.printPrepared && view.printPrepared !== "—");
  setText("print-time", printHasModel ? view.modelTime : "—");
  setText("print-filament", printHasModel ? view.modelFilament : "—");
  setText("print-ready", view.printReady);
  setText("print-message", view.printMessage);
  setText("print-nozzle", view.connection === "connected" ? view.nozzleCurrent : "—");
  setText("print-progress", view.connection === "connected" ? view.progressPercent : "—");
  setText("print-elapsed", view.connection === "connected" ? view.elapsed : "—");
  setText("print-history", view.printHistory);
  setText("print-controls", view.printControlsNote);
  const printAck = document.querySelector<HTMLInputElement>("#print-ack");
  const printAckRow = document.getElementById("print-ack-row");
  if (view.printPreflight !== seenPrintPreflight) {
    seenPrintPreflight = view.printPreflight;
    if (printAck) printAck.checked = false;
  }
  if (printAck) {
    printAck.disabled = (view.uploadBusy && view.printState === "in_progress") || !view.printConfirmVisible;
  }
  if (printAckRow) printAckRow.hidden = !view.printConfirmVisible;
  const printResolve = document.querySelector<HTMLButtonElement>("#print-resolve");
  if (printResolve) {
    printResolve.hidden = !view.printUncertain;
    printResolve.disabled = view.uploadBusy || view.connection !== "connected";
  }
  setText("print-details", view.printDetails);
  const printCheck = document.querySelector<HTMLButtonElement>("#print-check");
  const printAuthorize = document.querySelector<HTMLButtonElement>("#print-authorize");
  const printBegin = document.querySelector<HTMLButtonElement>("#print-begin");
  if (printCheck) printCheck.disabled = view.uploadBusy || !view.printCanCheck;
  if (printAuthorize) printAuthorize.disabled = view.uploadBusy || !view.printCanAuthorize || view.printCanStart || !printAck?.checked;
  if (printBegin) printBegin.disabled = view.uploadBusy || !view.printCanStart || !printAck?.checked;

  const error = document.getElementById("error");
  if (error) {
    error.hidden = !view.error;
    error.textContent = view.error;
  }

  const bar = document.getElementById("progress-bar");
  if (bar) {
    const width = view.progressPercent === "—" ? 0 : Math.max(0, Math.min(100, view.progressValue || 0));
    bar.style.width = `${width}%`;
  }

  const ready = document.getElementById("ready-label");
  if (ready) {
    ready.className = "metric";
    if (view.stale || view.ready === "stale") {
      ready.classList.add("stale");
    } else if (view.ready === "ready") {
      ready.classList.add("ok");
    } else if (view.ready === "recovery") {
      ready.classList.add("warn");
    } else if (view.ready === "not_ready") {
      ready.classList.add("busy");
    }
  }

  const dot = document.getElementById("dot");
  if (dot) {
    dot.className = "dot";
    if (view.connection === "connected" && !view.stale) {
      dot.classList.add("ok");
    } else if (view.connection === "stale" || view.stale) {
      dot.classList.add("stale");
    } else if (view.connection === "error") {
      dot.classList.add("warn");
    }
  }

  const log = document.getElementById("log");
  if (log) {
    log.textContent = (view.log || []).join("\n");
    log.scrollTop = log.scrollHeight;
  }

  const connected = view.connection === "connected" || view.connection === "stale" || view.connection === "connecting";
  disconnectButton.disabled = !connected || (view.uploadBusy && view.uploadState !== "in_progress");

  modelSource.value = view.modelSource && view.modelSource !== "—" ? view.modelSource : "";
  setText("model-dimensions", view.modelDimensions);
  setText("model-layers", view.modelLayers);
  setText("model-time", view.modelTime);
  setText("model-filament", view.modelFilament);
  setText("model-status", view.modelStateLabel);
  setText("model-prepared-name", view.modelPreparedName);
  setText("model-prepared-size", view.modelPreparedSize);
  setText("model-details", view.modelDetails);
  modelAction.textContent = view.modelActionLabel || "Convert & Validate";
  modelBrowse.disabled = view.modelBusy || view.uploadBusy;
  modelAction.disabled = view.modelBusy || view.uploadBusy || !(view.modelCanConvert || view.modelCanValidate);
  modelClear.disabled = !view.modelCanClear || view.uploadBusy || view.modelBusy;
  connectButton.disabled = view.connection === "connecting" || view.uploadBusy;
  modelSave.disabled = !view.modelCanSave;
  renderUpload(view);

  const modelStatus = document.getElementById("model-status");
  if (modelStatus) {
    modelStatus.className = "model-status";
    if (view.modelState === "passed") {
      modelStatus.classList.add("ok");
    } else if (view.modelState === "failed" || view.modelState === "error") {
      modelStatus.classList.add("warn");
    }
  }
  const modelError = document.getElementById("model-error");
  if (modelError) {
    modelError.hidden = !view.modelError;
    modelError.textContent = view.modelError;
  }
}

async function refresh() {
  if (refreshInFlight) {
    return;
  }
  refreshInFlight = true;
  try {
    render(await api().GetSnapshot());
  } catch (err) {
    const error = document.getElementById("error");
    if (error) {
      error.hidden = false;
      error.textContent = String(err);
    }
  } finally {
    refreshInFlight = false;
  }
}

addressInput.addEventListener("input", () => {
  addressEdited = true;
});

connectButton.addEventListener("click", async () => {
  addressEdited = false;
  try {
    render(await api().Connect(addressInput.value));
  } catch (err) {
    await refresh();
    const error = document.getElementById("error");
    if (error && error.hidden) {
      error.hidden = false;
      error.textContent = String(err);
    }
  }
});

disconnectButton.addEventListener("click", async () => {
  render(await api().Disconnect());
});

modelBrowse.addEventListener("click", async () => {
  try {
    render(await api().BrowseModel());
  } catch (err) {
    await refresh();
    const error = document.getElementById("model-error");
    if (error) {
      error.hidden = false;
      error.textContent = String(err);
    }
  }
});

modelAction.addEventListener("click", async () => {
  try {
    const current = await api().GetSnapshot();
    if (current.modelCanValidate) {
      render(await api().ValidateSelected());
    } else {
      render(await api().ConvertAndValidate());
    }
  } catch (err) {
    await refresh();
    const error = document.getElementById("model-error");
    if (error) {
      error.hidden = false;
      error.textContent = String(err);
    }
  }
});

modelClear.addEventListener("click", async () => {
  render(await api().ClearModel());
});

document.querySelector("#files-refresh")?.addEventListener("click", () => {
  void api().RefreshStoredFiles().then(render).catch(() => api().GetSnapshot().then(render));
});
document.querySelector("#camera-toggle")?.addEventListener("click", async () => {
  const current = latestCameraView ?? await api().GetSnapshot();
  render(await api().SetCameraEnabled(!current.cameraEnabled));
});
document.querySelector("#camera-fps")?.addEventListener("change", (event) => {
  const select = event.target as HTMLSelectElement;
  void api().SetCameraFPS(Number(select.value)).then(render);
});
document.querySelector("#print-check")?.addEventListener("click", () => {
  void runUploadAction(() => api().CheckPrintReadiness());
});
document.querySelector("#print-authorize")?.addEventListener("click", async () => {
  const accepted = window.confirm("Authorize this physical print? Confirm the build plate is clear and the printer is ready. This does not upload the file again.");
  if (!accepted) return;
  const seq = printConfirmSeq;
  const current = await api().GetSnapshot();
  const confirmed = Boolean(document.querySelector<HTMLInputElement>("#print-ack")?.checked);
  if (!confirmed || seq !== printConfirmSeq) {
    return;
  }
  void runUploadAction(() => api().AuthorizePrint(current.printPreflight, confirmed));
});
document.querySelector("#print-resolve")?.addEventListener("click", () => {
  void runUploadAction(() => api().ResolvePrintUncertainty(true));
});
document.querySelector("#print-begin")?.addEventListener("click", () => {
  void runUploadAction(() => api().BeginAuthorizedPrint());
});

async function runUploadAction(action: () => Promise<DesktopView>) {
  if (uploadSubmit) {
    return;
  }
  uploadSubmit = true;
  try {
    render(await action());
  } catch (err) {
    await refresh();
    const message = document.getElementById("upload-message");
    if (message) {
      message.textContent = String(err);
    }
  } finally {
    uploadSubmit = false;
  }
}

uploadAck.addEventListener("change", () => {
  uploadAckSeq++;
  void api().SetUploadStorageAck(uploadAck.checked).then(render).catch(() => {
    if (lastUploadView) renderUpload(lastUploadView);
  });
});
document.querySelector("#print-ack")?.addEventListener("change", (event) => {
  const checked = (event.target as HTMLInputElement).checked;
  printConfirmSeq++;
  void api().SetPrintConfirmation(checked).then(render);
});

uploadCheck.addEventListener("click", () => {
  void runUploadAction(() => api().RefreshUpload());
});

uploadAuthorize.addEventListener("click", () => {
  const seq = uploadAckSeq;
  const ack = uploadAck.checked;
  void runUploadAction(() => {
    const warning = Boolean(lastUploadView?.uploadStorageWarning);
    if (seq !== uploadAckSeq || (warning && !ack)) {
      return Promise.reject(new Error("Storage acknowledgment changed. Authorize the upload again."));
    }
    return api().AuthorizeUpload(ack);
  });
});

uploadSend.addEventListener("click", () => {
  void runUploadAction(() => api().UploadPrepared());
});

uploadRecover.addEventListener("click", async () => {
  try {
    render(await api().CheckUploadRecovery());
  } catch (err) {
    await refresh();
    const message = document.getElementById("upload-message");
    if (message) {
      message.textContent = String(err);
    }
  }
});

modelSave.addEventListener("click", async () => {
  try {
    render(await api().SavePrepared());
  } catch (err) {
    await refresh();
    const error = document.getElementById("model-error");
    if (error) {
      error.hidden = false;
      error.textContent = String(err);
    }
  }
});

function cameraStatus(view: DesktopView): CameraStatus {
  return {
    cameraEnabled: view.cameraEnabled,
    cameraState: view.cameraState,
    cameraActivation: view.cameraActivation,
    cameraFrameGeneration: view.cameraFrameGeneration,
  };
}

function clearCameraImage() {
  const image = document.querySelector<HTMLImageElement>("#camera-image");
  const placeholder = document.getElementById("camera-placeholder");
  if (image) {
    image.hidden = true;
    image.removeAttribute("src");
  }
  if (placeholder) {
    placeholder.hidden = false;
  }
  if (cameraObjectURL) {
    URL.revokeObjectURL(cameraObjectURL);
    cameraObjectURL = "";
  }
  shownCamera = { activation: 0, generation: 0 };
}

function renderCamera(view: DesktopView) {
  latestCameraView = view;
  setText("camera-message", view.cameraMessage);
  setText("camera-state", cameraStateLabel(view.cameraState));
  setText("camera-last-frame", view.cameraLastFrame || "—");
  const placeholder = document.getElementById("camera-placeholder");
  if (!view.cameraEnabled || view.cameraFrameGeneration === 0) {
    clearCameraImage();
    if (placeholder) {
      placeholder.textContent = view.cameraMessage || "Camera is disabled.";
    }
    return;
  }
  if (placeholder && view.cameraState === "stale") {
    placeholder.hidden = true;
  }
  if (shouldRequestFrame(cameraStatus(view), shownCamera, cameraFrameInFlight)) {
    void refreshCameraFrame();
  } else if (cameraFrameInFlight && shouldRequestFrame(cameraStatus(view), shownCamera, false)) {
    cameraFramePending = true;
  }
}

function cameraFrameBytes(data: string | number[] | undefined) {
  if (!data || data.length === 0) {
    return null;
  }
  if (typeof data === "string") {
    return Uint8Array.from(atob(data), (ch) => ch.charCodeAt(0));
  }
  return Uint8Array.from(data);
}

async function refreshCameraFrame() {
  const current = latestCameraView;
  if (!current || !shouldRequestFrame(cameraStatus(current), shownCamera, cameraFrameInFlight)) {
    return;
  }
  cameraFrameInFlight = true;
  cameraFramePending = false;
  try {
    const frame = await api().GetCameraFrame();
    const latest = latestCameraView;
    if (!latest) {
      return;
    }
    const decision = decideFrame(cameraStatus(latest), {
      activation: frame.activation,
      generation: frame.generation,
      hasData: Boolean(frame.data && frame.data.length > 0),
    }, shownCamera);
    setText("camera-state", decision.label);
    if (decision.clear) {
      clearCameraImage();
      return;
    }
    if (!decision.accept || !decision.createURL) {
      return;
    }
    const image = document.querySelector<HTMLImageElement>("#camera-image");
    const placeholder = document.getElementById("camera-placeholder");
    const binary = cameraFrameBytes(frame.data);
    if (!image || !binary) {
      return;
    }
    const blob = new Blob([binary], { type: frame.mime || "image/jpeg" });
    const nextURL = URL.createObjectURL(blob);
    if (cameraObjectURL) {
      URL.revokeObjectURL(cameraObjectURL);
    }
    cameraObjectURL = nextURL;
    image.src = nextURL;
    image.hidden = false;
    if (placeholder) {
      placeholder.hidden = true;
    }
    shownCamera = { activation: frame.activation, generation: frame.generation };
    setText("camera-last-frame", frame.capturedAt || latest.cameraLastFrame);
    setText("camera-state", decision.label);
  } catch {
    // The next desktop update reports the camera state.
  } finally {
    cameraFrameInFlight = false;
    if (cameraFramePending) {
      cameraFramePending = false;
      void refreshCameraFrame();
    }
  }
}

window.runtime?.EventsOn("desktop:update", render);
void refresh();
window.setInterval(() => {
  void refresh();
}, 500);
