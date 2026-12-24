package desktop

import (
	"time"

	"openxmaker/internal/version"
)

const (
	ConnectionDisconnected = "disconnected"
	ConnectionConnecting   = "connecting"
	ConnectionConnected    = "connected"
	ConnectionStale        = "stale"
	ConnectionError        = "error"

	ReadyReady    = "ready"
	ReadyNotReady = "not_ready"
	ReadyRecovery = "recovery"
	ReadyUnknown  = "unknown"
	ReadyStale    = "stale"

	unavailable = "—"
	maxLogLines = 80
	pollEvery   = 2 * time.Second
)

// View is the read-only desktop snapshot shown by the frontend.
type View struct {
	Address         string   `json:"address"`
	SavedAddress    string   `json:"savedAddress"`
	Connection      string   `json:"connection"`
	ConnectionLabel string   `json:"connectionLabel"`
	Identity        string   `json:"identity"`
	Ready           string   `json:"ready"`
	ReadyLabel      string   `json:"readyLabel"`
	StatusMessage   string   `json:"statusMessage"`
	NozzleCurrent   string   `json:"nozzleCurrent"`
	NozzleTarget    string   `json:"nozzleTarget"`
	ProgressPercent string   `json:"progressPercent"`
	ProgressValue   int      `json:"progressValue"`
	CurrentFile     string   `json:"currentFile"`
	Elapsed         string   `json:"elapsed"`
	Recovery        string   `json:"recovery"`
	LastUpdate      string   `json:"lastUpdate"`
	Stale           bool     `json:"stale"`
	Error           string   `json:"error"`
	Footer          string   `json:"footer"`
	AppVersion      string   `json:"appVersion"`
	Log             []string `json:"log"`
	Generation      uint64   `json:"generation"`
	Session         uint64   `json:"session"`

	ModelState        string `json:"modelState"`
	ModelStateLabel   string `json:"modelStateLabel"`
	ModelSource       string `json:"modelSource"`
	ModelKind         string `json:"modelKind"`
	ModelDimensions   string `json:"modelDimensions"`
	ModelLayers       string `json:"modelLayers"`
	ModelTime         string `json:"modelTime"`
	ModelFilament     string `json:"modelFilament"`
	ModelConversion   string `json:"modelConversion"`
	ModelValidation   string `json:"modelValidation"`
	ModelPreparedName string `json:"modelPreparedName"`
	ModelPreparedSize string `json:"modelPreparedSize"`
	ModelDetails      string `json:"modelDetails"`
	ModelError        string `json:"modelError"`
	ModelActionLabel  string `json:"modelActionLabel"`
	ModelCanConvert   bool   `json:"modelCanConvert"`
	ModelCanValidate  bool   `json:"modelCanValidate"`
	ModelCanSave      bool   `json:"modelCanSave"`
	ModelCanClear     bool   `json:"modelCanClear"`
	ModelBusy         bool   `json:"modelBusy"`

	UploadState          string `json:"uploadState"`
	UploadLabel          string `json:"uploadLabel"`
	UploadName           string `json:"uploadFile"`
	UploadBytes          string `json:"uploadBytes"`
	UploadHash           string `json:"uploadHash"`
	UploadReady          string `json:"uploadReady"`
	UploadStoredCount    string `json:"uploadStoredCount"`
	UploadStorageWarning bool   `json:"uploadStorageWarning"`
	UploadStorageText    string `json:"uploadStorageText"`
	UploadCanRefresh     bool   `json:"uploadCanRefresh"`
	UploadCanAuthorize   bool   `json:"uploadCanAuthorize"`
	UploadCanSend        bool   `json:"uploadCanSend"`
	UploadCanRecover     bool   `json:"uploadCanRecover"`
	UploadBusy           bool   `json:"uploadBusy"`
	UploadStage          string `json:"uploadStage"`
	UploadDetails        string `json:"uploadDetails"`
	UploadMessage        string `json:"uploadMessage"`
	UploadEndpoint       string `json:"uploadEndpoint"`
	UploadHistorical     bool   `json:"uploadHistorical"`
	UploadHistory        string `json:"uploadHistory"`
	UploadPreflight      uint64 `json:"uploadPreflight"`
	UploadPrepareGen     uint64 `json:"uploadPrepareGen"`

	PrintState            string           `json:"printState"`
	PrintLabel            string           `json:"printLabel"`
	PrintMessage          string           `json:"printMessage"`
	PrintReady            string           `json:"printReady"`
	PrintVerified         string           `json:"printVerified"`
	PrintFile             string           `json:"printFile"`
	PrintDetails          string           `json:"printDetails"`
	PrintPreflight        uint64           `json:"printPreflight"`
	PrintCanCheck         bool             `json:"printCanCheck"`
	PrintCanAuthorize     bool             `json:"printCanAuthorize"`
	PrintCanStart         bool             `json:"printCanStart"`
	PrintEndpoint         string           `json:"printEndpoint"`
	PrintControlsNote     string           `json:"printControlsNote"`
	PrintPrepared         string           `json:"printPrepared"`
	PrintHistorical       bool             `json:"printHistorical"`
	PrintHistory          string           `json:"printHistory"`
	PrintUncertain        bool             `json:"printUncertain"`
	CameraState           string           `json:"cameraState"`
	CameraMessage         string           `json:"cameraMessage"`
	CameraEnabled         bool             `json:"cameraEnabled"`
	CameraFPS             int              `json:"cameraFps"`
	CameraLastFrame       string           `json:"cameraLastFrame"`
	CameraActivation      uint64           `json:"cameraActivation"`
	CameraFrameGeneration uint64           `json:"cameraFrameGeneration"`
	CameraWidth           int              `json:"cameraWidth"`
	CameraHeight          int              `json:"cameraHeight"`
	FilesState            string           `json:"filesState"`
	FilesMessage          string           `json:"filesMessage"`
	Files                 []StoredFileView `json:"files"`
	FilesCanPrepare       bool             `json:"filesCanPrepare"`
	FilesPrepareNote      string           `json:"filesPrepareNote"`
	PrinterPrinting       bool             `json:"printerPrinting"`
	DownloadMessage       string           `json:"downloadMessage"`
	UploadAckRequired     bool             `json:"uploadAckRequired"`
	PrintConfirmVisible   bool             `json:"printConfirmVisible"`
}

// StoredFileView is one inventory row. Missing fields stay empty.
type StoredFileView struct {
	Name string `json:"name"`
	Size string `json:"size"`
}

func emptyView(saved string) View {
	return View{
		Address:           saved,
		SavedAddress:      saved,
		Connection:        ConnectionDisconnected,
		ConnectionLabel:   "Disconnected",
		Identity:          unavailable,
		Ready:             ReadyUnknown,
		ReadyLabel:        unavailable,
		StatusMessage:     unavailable,
		NozzleCurrent:     unavailable,
		NozzleTarget:      unavailable,
		ProgressPercent:   unavailable,
		CurrentFile:       unavailable,
		Elapsed:           unavailable,
		Recovery:          unavailable,
		LastUpdate:        unavailable,
		Footer:            "Disconnected · Read-only monitoring",
		AppVersion:        version.Version,
		Log:               []string{},
		ModelState:        ModelNone,
		ModelStateLabel:   "No file selected",
		ModelSource:       unavailable,
		ModelDimensions:   unavailable,
		ModelLayers:       unavailable,
		ModelTime:         unavailable,
		ModelFilament:     unavailable,
		ModelConversion:   unavailable,
		ModelValidation:   unavailable,
		ModelPreparedName: unavailable,
		ModelPreparedSize: unavailable,
		ModelDetails:      unavailable,
		ModelActionLabel:  "Convert & Validate",
		UploadState:       UploadNone,
		UploadLabel:       "Upload not attempted",
		UploadName:        unavailable,
		UploadBytes:       unavailable,
		UploadHash:        unavailable,
		UploadReady:       unavailable,
		UploadStoredCount: unavailable,
		UploadStage:       "Idle",
		UploadDetails:     "Uploading does not start printing. Independent validation is not upload authorization.",
		UploadMessage:     "Uploading does not start printing.",
		PrintState:        "not_requested",
		PrintLabel:        "Print not requested",
		PrintMessage:      "Print start requires separate authorization. Uploading does not start printing.",
		PrintReady:        unavailable,
		PrintVerified:     unavailable,
		PrintFile:         unavailable,
		PrintDetails:      "Pause, resume, and stop stay disabled. The recorded commands do not establish which printer state allows each one.",
		PrintControlsNote: "Pause, resume, and stop are not enabled. Applicable printer states were not captured.",
		PrintPrepared:     unavailable,
		CameraState:       "disconnected",
		CameraMessage:     "Camera is unavailable until a printer is connected.",
		CameraFPS:         cameraDefaultFPS,
		CameraLastFrame:   unavailable,
		FilesState:        "unavailable",
		FilesMessage:      "Stored files are unavailable until a printer is connected.",
		Files:             []StoredFileView{},
	}
}
