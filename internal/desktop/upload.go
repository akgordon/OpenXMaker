package desktop

import (
	"context"
	"fmt"
	"strings"

	"openxmaker/internal/app"
	"openxmaker/internal/printer"
)

const (
	UploadNone         = "not_attempted"
	UploadAuthorized   = "authorized"
	UploadTransfer     = "in_progress"
	UploadAcknowledged = "acknowledged"
	UploadVerified     = "verified"
	UploadVerifyFailed = "verify_failed"
	UploadUncertain    = "uncertain"
	UploadRecovery     = "recovery"

	observedStoredFileThreshold = 10
)

type uploadGrant struct {
	prepareGen  uint64
	preflightID uint64
	session     uint64
	host        string
	name        string
	size        int64
	sha256      string
	class       string
	names       []string
	storageAck  bool
	used        bool
}

type uploadPreflight struct {
	id    uint64
	snap  uploadSnapshot
	names []string
}

type recoveryRecord struct {
	host       string
	name       string
	size       int64
	sha256     string
	prepareGen uint64
}

type uploadSnapshot struct {
	ok         bool
	prepareGen uint64
	session    uint64
	host       string
	name       string
	size       int64
	sha256     string
	class      string
	body       []byte
}

func (c *Controller) uploadDeps(host string) app.TranslatedUploadDeps {
	if c.uploadFactory != nil {
		return c.uploadFactory(host)
	}
	return app.LiveTranslatedUploadDeps(app.TranslatedEndpoint{
		Host:     host,
		APIPort:  printer.DefaultPort,
		FilePort: 8001,
		Timeout:  c.timeout,
	})
}

// RefreshUpload reads fresh readiness and inventory. It does not upload.
func (c *Controller) RefreshUpload() (View, error) {
	op, err := c.startUploadOp()
	if err != nil {
		return c.Snapshot(), err
	}
	defer c.uploadWG.Done()
	c.mu.Lock()
	snap, snapErr := c.currentUploadSnapshotLocked()
	c.mu.Unlock()
	if snapErr != nil {
		c.mu.Lock()
		c.rejectUploadPreflightLocked(snapErr)
		c.finishUploadOpLocked(op)
		view := cloneView(c.view)
		c.mu.Unlock()
		return view, snapErr
	}
	ready, names, err := c.readUploadPreflight(snap.host)
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.uploadSnapshotCurrentLocked(snap) {
		c.finishUploadOpLocked(op)
		return cloneView(c.view), fmt.Errorf("upload preflight was replaced")
	}
	if err != nil {
		c.rejectUploadPreflightLocked(err)
		c.finishUploadOpLocked(op)
		return cloneView(c.view), err
	}
	if err := c.applyPreflightLocked(snap, ready, names); err != nil {
		c.rejectUploadPreflightLocked(err)
		c.finishUploadOpLocked(op)
		return cloneView(c.view), err
	}
	c.preflight.id++
	c.preflight.snap = snap
	c.preflight.names = append([]string(nil), names...)
	c.uploadAuth = nil
	c.uploadAckCurrent = false
	c.uploadAckWithdrawn = false
	c.uploadAckEpoch++
	c.view.UploadPreflight = c.preflight.id
	c.view.UploadCanSend = false
	c.view.UploadLabel = "Ready to authorize"
	c.view.UploadMessage = "Printer readiness and storage were checked. Review the destination and storage count, then authorize the upload. Uploading does not start printing."
	c.appendLogLocked("Upload preflight completed for " + snap.name + ".")
	c.finishUploadOpLocked(op)
	return cloneView(c.view), nil
}

// AuthorizeUpload binds one single-use upload to the current prepared model,
// printer session, destination, and storage acknowledgment.
func (c *Controller) AuthorizeUpload(storageAck bool) (View, error) {
	op, busyErr := c.startUploadOp()
	if busyErr != nil {
		return c.Snapshot(), busyErr
	}
	defer c.uploadWG.Done()
	c.mu.Lock()
	if c.preflight.id == 0 || c.view.UploadPreflight != c.preflight.id {
		c.finishUploadOpLocked(op)
		view := cloneView(c.view)
		c.mu.Unlock()
		return view, fmt.Errorf("check printer readiness and storage before authorizing an upload")
	}
	if c.uploadAckWithdrawn {
		c.finishUploadOpLocked(op)
		view := cloneView(c.view)
		c.mu.Unlock()
		return view, fmt.Errorf("storage acknowledgment was withdrawn; authorize the upload again")
	}
	if storageAck && !c.uploadAckCurrent {
		c.uploadAckCurrent = true
	}
	ackEpoch := c.uploadAckEpoch
	snap := c.preflight.snap
	preflightID := c.preflight.id
	shown := append([]string(nil), c.preflight.names...)
	c.mu.Unlock()

	ready, names, err := c.readUploadPreflight(snap.host)
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.uploadSnapshotCurrentLocked(snap) || c.preflight.id != preflightID {
		c.finishUploadOpLocked(op)
		return cloneView(c.view), fmt.Errorf("upload authorization was replaced")
	}
	if err != nil {
		c.rejectUploadPreflightLocked(err)
		c.finishUploadOpLocked(op)
		return cloneView(c.view), err
	}
	if !sameInventory(shown, names) {
		if applyErr := c.applyPreflightLocked(snap, ready, names); applyErr != nil {
			c.rejectUploadPreflightLocked(applyErr)
			c.finishUploadOpLocked(op)
			return cloneView(c.view), applyErr
		}
		c.preflight.id++
		c.preflight.names = append([]string(nil), names...)
		c.view.UploadPreflight = c.preflight.id
		c.uploadAuth = nil
		c.view.UploadCanSend = false
		c.finishUploadOpLocked(op)
		return cloneView(c.view), fmt.Errorf("printer inventory changed after the readiness check; review the new storage result before authorizing")
	}
	if err := c.applyPreflightLocked(snap, ready, names); err != nil {
		c.rejectUploadPreflightLocked(err)
		c.finishUploadOpLocked(op)
		return cloneView(c.view), err
	}
	if c.uploadAckEpoch != ackEpoch || c.uploadAckWithdrawn {
		c.view.UploadCanSend = false
		c.uploadAuth = nil
		c.view.UploadCanAuthorize = true
		c.finishUploadOpLocked(op)
		return cloneView(c.view), fmt.Errorf("storage acknowledgment was withdrawn; authorize the upload again")
	}
	if len(names) >= observedStoredFileThreshold && (!storageAck || !c.uploadAckCurrent) {
		c.view.UploadCanSend = false
		c.uploadAuth = nil
		c.view.UploadCanAuthorize = true
		c.finishUploadOpLocked(op)
		return cloneView(c.view), fmt.Errorf("printer storage has %d files; explicit acknowledgment is required because an upload may remove an older stored file", len(names))
	}
	c.uploadAuth = &uploadGrant{
		prepareGen:  snap.prepareGen,
		preflightID: c.preflight.id,
		session:     snap.session,
		host:        snap.host,
		name:        snap.name,
		size:        snap.size,
		sha256:      snap.sha256,
		class:       snap.class,
		names:       append([]string(nil), names...),
		storageAck:  storageAck && len(names) >= observedStoredFileThreshold,
	}
	c.view.UploadState = UploadAuthorized
	c.view.UploadLabel = "Upload authorized"
	c.uploadAckCurrent = storageAck || len(names) < observedStoredFileThreshold
	c.view.UploadCanSend = true
	c.view.UploadCanAuthorize = false
	c.view.UploadAckRequired = len(names) >= observedStoredFileThreshold
	c.appendLogLocked("Upload authorized for " + snap.name + ".")
	c.finishUploadOpLocked(op)
	return cloneView(c.view), nil
}

// RunAuthorizedUpload transmits the authorized payload once. It does not retry.
func (c *Controller) RunAuthorizedUpload() (View, error) {
	op, err := c.startUploadOp()
	if err != nil {
		return c.Snapshot(), err
	}
	defer c.uploadWG.Done()
	c.mu.Lock()
	grant := c.uploadAuth
	if grant == nil || grant.used {
		c.finishUploadOpLocked(op)
		view := cloneView(c.view)
		c.mu.Unlock()
		return view, fmt.Errorf("upload authorization is missing or already used")
	}
	if !c.grantCurrentLocked(grant) {
		c.uploadAuth = nil
		c.view.UploadCanSend = false
		c.finishUploadOpLocked(op)
		view := cloneView(c.view)
		c.mu.Unlock()
		return view, fmt.Errorf("upload authorization no longer matches the prepared model or printer")
	}
	if grant.storageAck && !c.uploadAckCurrent {
		c.uploadAuth = nil
		c.view.UploadCanSend = false
		c.view.UploadCanAuthorize = c.view.UploadPreflight != 0
		c.view.UploadMessage = "Storage acknowledgment was withdrawn. Authorize the upload again."
		c.finishUploadOpLocked(op)
		view := cloneView(c.view)
		c.mu.Unlock()
		return view, fmt.Errorf("%s", view.UploadMessage)
	}
	grant.used = true
	c.uploadAuth = nil
	body := append([]byte(nil), c.preparedBytes...)
	host := grant.host
	name := grant.name
	session := grant.session
	c.view.UploadState = UploadTransfer
	c.view.UploadLabel = "Upload in progress"
	c.view.UploadStage = "Transfer validated payload"
	c.view.UploadBusy = true
	c.view.UploadCanAuthorize = false
	c.view.UploadCanSend = false
	c.view.UploadCanRecover = false
	c.appendLogLocked("Uploading " + name + ". Uploading does not start printing.")
	c.bumpLocked()
	parent := c.sessionCtx
	hook := c.uploadHook
	c.mu.Unlock()
	if hook != nil {
		hook()
	}
	if parent == nil {
		parent = c.lifeCtx
	}
	if parent == nil {
		parent = context.Background()
	}
	ctx, cancel := context.WithTimeout(parent, c.timeout)
	defer cancel()
	deps := c.uploadDeps(host)
	authorizedNames := append([]string(nil), grant.names...)
	deps.AuthorizeInventory = func(got []string) error {
		if !sameInventory(got, authorizedNames) {
			return fmt.Errorf("printer inventory changed after authorization")
		}
		if len(got) >= observedStoredFileThreshold && !grant.storageAck {
			return fmt.Errorf("printer storage acknowledgment does not match the final inventory")
		}
		for _, have := range got {
			if have == name {
				return fmt.Errorf("name %q is already present", name)
			}
		}
		return nil
	}
	var names []string
	var preErr error
	if deps.Status == nil || deps.List == nil {
		preErr = fmt.Errorf("upload transport is incomplete")
	}
	var state, info []byte
	if preErr == nil {
		state, info, preErr = deps.Status(ctx)
	}
	if preErr == nil {
		preErr = app.TranslatedUploadReadiness(state, info)
	}
	if preErr == nil {
		names, preErr = deps.List(ctx)
	}
	if preErr == nil && !sameInventory(names, grant.names) {
		preErr = fmt.Errorf("printer inventory changed after authorization")
	}
	if preErr == nil && len(names) >= observedStoredFileThreshold && !grant.storageAck {
		preErr = fmt.Errorf("printer storage acknowledgment does not match the final inventory")
	}
	if preErr == nil {
		for _, have := range names {
			if have == name {
				preErr = fmt.Errorf("name %q is already present", name)
				break
			}
		}
	}
	if preErr != nil {
		c.mu.Lock()
		defer c.mu.Unlock()
		if c.session == session && c.prepareGen == grant.prepareGen && !c.closed {
			c.view.UploadState = UploadNone
			c.view.UploadLabel = "Upload not attempted"
			c.view.UploadStage = "Check printer readiness"
			c.view.UploadMessage = preErr.Error()
			c.view.UploadCanSend = false
			c.appendLogLocked("Upload not attempted: " + preErr.Error())
		}
		c.finishUploadOpLocked(op)
		return cloneView(c.view), preErr
	}

	c.mu.Lock()
	if c.session != session || c.prepareGen != grant.prepareGen || c.closed || !c.grantBytesLocked(grant, body) {
		c.finishUploadOpLocked(op)
		c.bumpLocked()
		view := cloneView(c.view)
		c.mu.Unlock()
		return view, fmt.Errorf("upload authorization no longer matches the prepared model or printer")
	}
	c.mu.Unlock()

	result := app.ExecuteBoundTranslatedUpload(ctx, deps, body, name, true, app.TranslatedUploadDefaultMaxLen)

	c.mu.Lock()
	defer c.mu.Unlock()
	if c.session != session || c.prepareGen != grant.prepareGen || c.closed {
		if c.view.UploadState == UploadTransfer && c.view.Connection != ConnectionConnected {
			c.view.UploadState = UploadUncertain
			c.view.UploadLabel = "Upload outcome uncertain"
			c.view.UploadMessage = "The printer connection changed during upload. That does not prove the printer received nothing. OpenXMaker will not retry automatically."
			c.appendLogLocked(c.view.UploadLabel + ".")
		}
		c.finishUploadOpLocked(op)
		return cloneView(c.view), fmt.Errorf("upload completed for a replaced model or printer session")
	}
	c.applyUploadResultLocked(grant, result)
	c.finishUploadOpLocked(op)
	if result.Verified && !result.Status5 {
		return cloneView(c.view), nil
	}
	if result.Outcome == app.TranslatedUploadNotAttempted {
		return cloneView(c.view), fmt.Errorf("%s", result.Message)
	}
	if !result.Verified {
		return cloneView(c.view), fmt.Errorf("%s", result.Message)
	}
	return cloneView(c.view), nil
}

// CheckUploadRecovery repeats readiness and stored-file verification.
// Reconnecting to the same endpoint does not complete recovery by itself.
func (c *Controller) CheckUploadRecovery() (View, error) {
	op, busyErr := c.startUploadOp()
	if busyErr != nil {
		return c.Snapshot(), busyErr
	}
	defer c.uploadWG.Done()
	c.mu.Lock()
	rec := c.recovery
	if rec == nil {
		c.finishUploadOpLocked(op)
		view := cloneView(c.view)
		c.mu.Unlock()
		return view, fmt.Errorf("printer recovery is not pending")
	}
	if c.view.Connection != ConnectionConnected || c.view.Address != rec.host {
		c.finishUploadOpLocked(op)
		c.view.UploadCanRecover = c.view.Connection == ConnectionConnected && c.view.Address == rec.host
		c.view.UploadMessage = "Recovery check requires a connection to " + rec.host + ". Reconnecting does not complete recovery."
		c.bumpLocked()
		view := cloneView(c.view)
		c.mu.Unlock()
		return view, fmt.Errorf("printer recovery check requires the same connected printer")
	}
	if c.prepareGen != rec.prepareGen || c.preparedSHA256 != rec.sha256 || c.preparedName != rec.name {
		c.finishUploadOpLocked(op)
		c.view.UploadCanRecover = false
		c.bumpLocked()
		view := cloneView(c.view)
		c.mu.Unlock()
		return view, fmt.Errorf("recovery does not apply to the current prepared model")
	}
	host, name, size, sum := rec.host, rec.name, rec.size, rec.sha256
	prepareGen := rec.prepareGen
	c.view.UploadStage = "Check printer recovery status"
	c.view.UploadCanRecover = false
	c.bumpLocked()
	parent := c.lifeCtx
	c.mu.Unlock()

	if parent == nil {
		parent = context.Background()
	}
	ctx, cancel := context.WithTimeout(parent, c.timeout)
	defer cancel()
	deps := c.uploadDeps(host)
	state, info, err := deps.Status(ctx)
	var names []string
	var listErr error
	var downloaded []byte
	var downErr error
	if err == nil {
		names, listErr = deps.List(ctx)
	}
	if err == nil && listErr == nil {
		downloaded, downErr = deps.Download(ctx, name, size+1)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed || c.prepareGen != prepareGen || c.recovery == nil || c.recovery.host != host || c.recovery.sha256 != sum {
		c.finishUploadOpLocked(op)
		return cloneView(c.view), fmt.Errorf("recovery check was replaced")
	}
	if err != nil || listErr != nil {
		c.view.UploadCanRecover = true
		c.view.UploadReady = "Unknown"
		cause := err
		if cause == nil {
			cause = listErr
		}
		c.view.UploadMessage = "Printer connection was unavailable during recovery. This does not mean recovery succeeded. " + cause.Error()
		c.appendLogLocked("Recovery check could not read the printer. The pending recovery record was kept.")
		c.finishUploadOpLocked(op)
		return cloneView(c.view), cause
	}
	if readyErr := app.TranslatedUploadReadiness(state, info); readyErr != nil {
		c.view.UploadCanRecover = true
		c.view.UploadReady = "Not ready"
		c.view.UploadMessage = "Stored file verification is unchanged. Printer is not ready. " + readyErr.Error()
		c.appendLogLocked("Recovery check: printer is not ready.")
		c.finishUploadOpLocked(op)
		return cloneView(c.view), readyErr
	}
	positive := storedFilePositivelyDiffers(names, name, downloaded, downErr, size, sum)
	if downErr != nil && !positive {
		c.view.UploadCanRecover = true
		c.view.UploadReady = "Ready"
		c.view.UploadMessage = "The printer was ready, but the stored file could not be downloaded. This does not discard the pending verification. " + downErr.Error()
		c.appendLogLocked("Recovery download was unavailable. The pending recovery record was kept.")
		c.finishUploadOpLocked(op)
		return cloneView(c.view), downErr
	}
	if positive {
		c.recovery = nil
		c.view.UploadState = UploadVerifyFailed
		c.view.UploadLabel = "Stored verification failed"
		c.view.UploadCanRecover = false
		c.view.UploadReady = "Ready"
		c.view.UploadMessage = "The stored file was missing or changed after recovery. Do not upload again automatically."
		c.appendLogLocked("Stored file no longer matches the verified payload.")
		c.finishUploadOpLocked(op)
		if downErr != nil {
			return cloneView(c.view), downErr
		}
		return cloneView(c.view), fmt.Errorf("stored file identity changed after recovery")
	}
	c.recovery = nil
	c.view.UploadState = UploadVerified
	c.view.UploadLabel = "Stored file verified"
	c.view.UploadStage = "Recovery complete"
	c.view.UploadCanRecover = false
	c.view.UploadReady = "Ready"
	c.view.UploadHistorical = false
	c.view.UploadMessage = "Printer readiness and stored-file verification both passed. Uploading did not start printing."
	c.appendLogLocked("Printer recovery complete. Stored file verified again.")
	c.finishUploadOpLocked(op)
	return cloneView(c.view), nil
}

func (c *Controller) currentUploadSnapshot() (uploadSnapshot, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.currentUploadSnapshotLocked()
}

func (c *Controller) currentUploadSnapshotLocked() (uploadSnapshot, error) {
	if c.view.Connection != ConnectionConnected || c.view.Address == "" {
		return uploadSnapshot{}, fmt.Errorf("printer is not connected")
	}
	if c.view.ModelState != ModelPassed || c.preparedClass != app.PrintClassTranslated || len(c.preparedBytes) == 0 {
		return uploadSnapshot{}, fmt.Errorf("no independently validated translated Xcode is prepared")
	}
	if int64(len(c.preparedBytes)) != c.preparedSize || app.PayloadSHA256(c.preparedBytes) != c.preparedSHA256 {
		return uploadSnapshot{}, fmt.Errorf("prepared payload identity does not match the retained bytes")
	}
	return uploadSnapshot{
		ok:         true,
		prepareGen: c.prepareGen,
		session:    c.session,
		host:       c.view.Address,
		name:       c.preparedName,
		size:       c.preparedSize,
		sha256:     c.preparedSHA256,
		class:      c.preparedClass,
		body:       append([]byte(nil), c.preparedBytes...),
	}, nil
}

type statusPair struct {
	state []byte
	info  []byte
}

func (c *Controller) readUploadPreflight(host string) (statusPair, []string, error) {
	parent := c.lifeCtx
	if parent == nil {
		parent = context.Background()
	}
	ctx, cancel := context.WithTimeout(parent, c.timeout)
	defer cancel()
	deps := c.uploadDeps(host)
	if deps.Status == nil || deps.List == nil {
		return statusPair{}, nil, fmt.Errorf("upload transport is incomplete")
	}
	state, info, err := deps.Status(ctx)
	if err != nil {
		return statusPair{}, nil, err
	}
	names, err := deps.List(ctx)
	if err != nil {
		return statusPair{}, nil, fmt.Errorf("printer inventory could not be read: %w", err)
	}
	return statusPair{state: state, info: info}, names, nil
}

func (c *Controller) uploadSnapshotCurrentLocked(snap uploadSnapshot) bool {
	return c.prepareGen == snap.prepareGen && c.session == snap.session && c.view.Address == snap.host && c.view.Connection == ConnectionConnected && c.preparedSHA256 == snap.sha256 && c.preparedName == snap.name
}

func (c *Controller) grantCurrentLocked(grant *uploadGrant) bool {
	return c.view.Connection == ConnectionConnected &&
		c.view.Address == grant.host &&
		c.session == grant.session &&
		c.prepareGen == grant.prepareGen &&
		c.view.ModelState == ModelPassed &&
		c.preparedName == grant.name &&
		c.preparedSize == grant.size &&
		c.preparedSHA256 == grant.sha256 &&
		c.preparedClass == grant.class &&
		c.preparedClass == app.PrintClassTranslated
}

func (c *Controller) grantBytesLocked(grant *uploadGrant, body []byte) bool {
	return int64(len(body)) == grant.size && app.PayloadSHA256(body) == grant.sha256 && c.grantCurrentLocked(grant)
}

func (c *Controller) applyPreflightLocked(snap uploadSnapshot, ready statusPair, names []string) error {
	if err := app.StoreName(snap.name); err != nil {
		return err
	}
	if err := app.TranslatedUploadReadiness(ready.state, ready.info); err != nil {
		c.view.UploadReady = "Not ready"
		return err
	}
	for _, have := range names {
		if have == snap.name {
			return fmt.Errorf("name %q is already stored on the printer", snap.name)
		}
	}
	c.view.UploadHistorical = false
	c.view.UploadPrepareGen = snap.prepareGen
	c.view.UploadEndpoint = snap.host
	c.view.UploadName = snap.name
	c.view.UploadBytes = fmt.Sprintf("%d bytes · SHA-256 verified", snap.size)
	c.view.UploadHash = snap.sha256
	c.view.UploadReady = "Ready"
	c.view.UploadStoredCount = fmt.Sprintf("%d stored files", len(names))
	c.view.UploadStorageWarning = len(names) >= observedStoredFileThreshold
	if c.view.UploadStorageWarning {
		c.view.UploadStorageText = fmt.Sprintf("This printer reports %d stored files. Uploading may automatically remove an existing older file. The removed file is not identified here.", len(names))
	} else {
		c.view.UploadStorageText = ""
	}
	c.view.UploadCanRefresh = true
	c.view.UploadCanAuthorize = true
	c.view.UploadMessage = "Uploading does not start printing. Independent validation is not upload authorization."
	c.view.UploadDetails = c.uploadDetailsLocked(snap, names)
	c.view.UploadStage = "Check printer readiness"
	return nil
}

func (c *Controller) rejectUploadPreflightLocked(err error) {
	c.uploadAuth = nil
	c.view.UploadCanAuthorize = false
	c.view.UploadCanSend = false
	c.view.UploadReady = "Not ready"
	if c.view.ModelState == ModelPassed {
		c.view.UploadName = c.preparedName
		c.view.UploadBytes = fmt.Sprintf("%d bytes · SHA-256 verified", c.preparedSize)
		c.view.UploadHash = c.preparedSHA256
	}
	c.view.UploadMessage = err.Error()
	c.view.UploadLabel = "Upload not attempted"
	c.view.UploadState = UploadNone
	c.appendLogLocked("Upload preflight failed: " + err.Error())
	c.bumpLocked()
}

func (c *Controller) applyUploadResultLocked(grant *uploadGrant, result app.TranslatedUploadResult) {
	c.view.UploadEndpoint = grant.host
	c.view.UploadPrepareGen = grant.prepareGen
	c.view.UploadName = grant.name
	c.view.UploadHash = grant.sha256
	c.view.UploadHistorical = false
	c.view.UploadHistory = ""
	c.view.UploadCanSend = false
	c.view.UploadDetails = result.Message
	if result.PostStatus != "" {
		c.view.UploadDetails += "\nPost-upload status: " + result.PostStatus
	}
	switch {
	case result.Verified && result.Status5:
		c.rememberRecoveryLocked(grant)
		c.view.UploadState = UploadRecovery
		c.view.UploadLabel = "Stored file verified"
		c.view.UploadReady = "Status 5"
		c.view.UploadStage = "Check printer recovery status"
		c.view.UploadCanRecover = true
		c.view.UploadMessage = "Stored file verified. Printer recovery is required. Status 5 is a known observed result after a store-only upload and does not by itself prove the upload failed. Turn the printer off, wait about ten seconds, turn it back on, reconnect to the same printer, then choose Check recovery. OpenXMaker will not power-cycle the printer or upload again automatically."
	case result.Verified && result.PostStatus == "recognized idle or completed state":
		c.recovery = nil
		c.view.UploadState = UploadVerified
		c.view.UploadLabel = "Stored file verified"
		c.view.UploadReady = "Ready"
		c.view.UploadStage = "Verify stored file size and SHA-256"
		c.view.UploadCanRecover = false
		c.view.UploadMessage = "Stored file verified. Printer readiness was established separately. Uploading does not start printing."
	case result.Verified:
		c.rememberRecoveryLocked(grant)
		c.view.UploadState = UploadVerified
		c.view.UploadLabel = "Stored file verified"
		c.view.UploadReady = postReadinessLabel(result.PostStatus)
		c.view.UploadStage = "Check printer recovery status"
		c.view.UploadCanRecover = true
		c.view.UploadMessage = "Stored file verified. Printer readiness was not established (" + result.PostStatus + "). Verification was kept. Choose Check recovery after the printer is reachable. OpenXMaker will not upload again automatically."
	case result.Outcome == app.TranslatedUploadStoredUnverified:
		c.view.UploadState = UploadVerifyFailed
		c.view.UploadLabel = "Stored verification failed"
		c.view.UploadStage = "Verify stored file size and SHA-256"
		c.view.UploadMessage = result.Message
		c.view.UploadReady = "Unknown"
	case result.UploadAttempted:
		c.view.UploadState = UploadUncertain
		c.view.UploadLabel = "Upload outcome uncertain"
		c.view.UploadStage = "Transfer validated payload"
		c.view.UploadMessage = result.Message + " OpenXMaker will not retry automatically. Cancellation does not prove the printer received nothing."
	default:
		c.view.UploadState = UploadNone
		c.view.UploadLabel = "Upload not attempted"
		c.view.UploadMessage = result.Message
		c.view.UploadReady = "Unknown"
	}
	c.appendLogLocked(c.view.UploadLabel + ".")
}

func (c *Controller) uploadDetailsLocked(snap uploadSnapshot, names []string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Prepared file: %s\n", snap.name)
	fmt.Fprintf(&b, "Size: %d\nSHA-256: %s\nClassification: %s\n", snap.size, snap.sha256, snap.class)
	fmt.Fprintf(&b, "Printer: %s\nStored files: %d\n", snap.host, len(names))
	b.WriteString("Independent validation passed. Explicit upload authorization is still required.\n")
	b.WriteString("Store-only upload uses fileUpload,-1,0 and does not start printing.\n")
	if len(names) >= observedStoredFileThreshold {
		b.WriteString("Storage warning: inventory is at the observed ten-file threshold. An upload may automatically remove an older stored file.\n")
	}
	return strings.TrimSpace(b.String())
}

func (c *Controller) invalidateUploadForModelLocked() {
	c.uploadAuth = nil
	c.uploadAckCurrent = false
	c.uploadAckWithdrawn = false
	c.uploadAckEpoch++
	c.preflight = uploadPreflight{}
	c.invalidatePrintLocked("The prepared model changed. Print authorization was cleared.")
	c.view.UploadPreflight = 0
	c.view.UploadCanAuthorize = false
	c.view.UploadCanSend = false
	c.view.UploadCanRecover = false
	if c.view.UploadState == UploadVerified || c.view.UploadState == UploadRecovery || c.view.UploadState == UploadUncertain || c.view.UploadState == UploadVerifyFailed || c.view.UploadState == UploadAuthorized {
		c.view.UploadHistorical = true
		c.view.UploadHistory = "Previous upload of " + c.view.UploadName + " does not apply to the current model."
	}
	if !c.uploadBusy {
		c.view.UploadState = UploadNone
		c.view.UploadLabel = "Upload not attempted"
		c.view.UploadName = unavailable
		c.view.UploadBytes = unavailable
		c.view.UploadHash = unavailable
		c.view.UploadReady = unavailable
		c.view.UploadStoredCount = unavailable
		c.view.UploadStorageWarning = false
		c.view.UploadStorageText = ""
		c.view.UploadMessage = "Uploading does not start printing."
		if c.view.UploadHistory != "" {
			c.view.UploadMessage = c.view.UploadHistory + " The current model has not been uploaded."
		}
	}
}

// SetUploadStorageAck records the current storage-warning acknowledgment.
// Withdrawing acknowledgment revokes an unused upload authorization.
// Rechecking does not restore that authorization. Withdrawal after transmission
// has begun does not cancel the upload.
func (c *Controller) SetUploadStorageAck(ack bool) View {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.view.UploadState == UploadTransfer {
		c.view.UploadMessage = "Storage acknowledgment cannot cancel an upload that has already begun."
		c.bumpLocked()
		return cloneView(c.view)
	}
	c.uploadAckCurrent = ack
	if !ack {
		c.uploadAckWithdrawn = true
		c.uploadAckEpoch++
	} else {
		c.uploadAckWithdrawn = false
	}
	if !ack && c.uploadAuth != nil {
		c.uploadAuth = nil
		c.view.UploadCanSend = false
		c.view.UploadCanAuthorize = c.view.UploadPreflight != 0 && c.view.Connection == ConnectionConnected
		c.view.UploadState = UploadNone
		c.view.UploadLabel = "Ready to authorize"
		c.view.UploadMessage = "Storage acknowledgment was withdrawn. Authorize the upload again."
		c.appendLogLocked(c.view.UploadMessage)
	}
	c.bumpLocked()
	return cloneView(c.view)
}

func (c *Controller) preserveUploadHistoryLocked(src View) {
	c.uploadAuth = nil
	c.uploadAckCurrent = false
	c.uploadAckWithdrawn = false
	c.uploadAckEpoch++
	c.preflight = uploadPreflight{}
	c.view.UploadPreflight = 0
	c.view.UploadCanAuthorize = false
	c.view.UploadCanSend = false
	c.view.UploadCanRefresh = false
	c.view.UploadReady = unavailable
	c.view.UploadStoredCount = unavailable
	keep := src.UploadState == UploadVerified || src.UploadState == UploadRecovery || src.UploadState == UploadUncertain || src.UploadState == UploadVerifyFailed
	if c.recovery != nil || keep {
		c.view.UploadState = src.UploadState
		c.view.UploadName = src.UploadName
		c.view.UploadBytes = src.UploadBytes
		c.view.UploadHash = src.UploadHash
		c.view.UploadEndpoint = src.UploadEndpoint
		c.view.UploadPrepareGen = src.UploadPrepareGen
		c.view.UploadLabel = src.UploadLabel
		c.view.UploadDetails = src.UploadDetails
		c.view.UploadHistorical = true
		if c.recovery != nil {
			c.view.UploadState = UploadRecovery
			c.view.UploadLabel = "Stored file verified"
			c.view.UploadCanRecover = false
			c.view.UploadMessage = "Stored file verified on " + c.recovery.host + ". Reconnect to that printer and choose Check recovery. Reconnection alone does not complete recovery. Previous verification is not current printer readiness."
		} else if src.UploadState == UploadUncertain {
			c.view.UploadMessage = "Upload outcome uncertain for " + src.UploadEndpoint + ". That does not prove the printer received nothing."
		} else {
			c.view.UploadMessage = "Previous verification is not current printer readiness."
		}
	}
}

func (c *Controller) rememberRecoveryLocked(grant *uploadGrant) {
	c.recovery = &recoveryRecord{
		host:       grant.host,
		name:       grant.name,
		size:       grant.size,
		sha256:     grant.sha256,
		prepareGen: grant.prepareGen,
	}
}

func (c *Controller) noteRecoveryReconnectLocked() {
	if c.recovery == nil {
		return
	}
	if c.view.Address == c.recovery.host && c.prepareGen == c.recovery.prepareGen && c.preparedSHA256 == c.recovery.sha256 && c.preparedName == c.recovery.name {
		c.view.UploadState = UploadRecovery
		c.view.UploadLabel = "Stored file verified"
		c.view.UploadName = c.recovery.name
		c.view.UploadHash = c.recovery.sha256
		c.view.UploadEndpoint = c.recovery.host
		c.view.UploadCanRecover = true
		c.view.UploadCanSend = false
		c.view.UploadReady = "Unknown"
		c.view.UploadMessage = "Reconnected to " + c.recovery.host + ". Stored verification is unchanged. Choose Check recovery. Reconnection alone is not recovery completion."
		c.view.UploadHistorical = false
	}
}

// startUploadOp registers one upload-related operation before the caller
// releases the controller locks. Shutdown holds lifeMu across uploadWG.Wait,
// so it cannot pass a registration that has not been added yet.
func (c *Controller) startUploadOp() (uint64, error) {
	c.lifeMu.Lock()
	defer c.lifeMu.Unlock()
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return 0, fmt.Errorf("application is closing")
	}
	if c.uploadBusy {
		return 0, fmt.Errorf("an upload operation is already running")
	}
	c.uploadWG.Add(1)
	c.uploadBusy = true
	c.uploadOp++
	c.view.UploadBusy = true
	c.bumpLocked()
	return c.uploadOp, nil
}

func (c *Controller) finishUploadOpLocked(op uint64) {
	if c.uploadOp == op {
		c.uploadBusy = false
		c.view.UploadBusy = false
		c.bumpLocked()
	}
}

func sameInventory(left, right []string) bool {
	if len(left) != len(right) {
		return false
	}
	counts := make(map[string]int, len(left))
	for _, name := range left {
		counts[name]++
	}
	for _, name := range right {
		counts[name]--
		if counts[name] < 0 {
			return false
		}
	}
	return true
}

func postReadinessLabel(post string) string {
	switch post {
	case "recognized idle or completed state":
		return "Ready"
	case "status 5 detected":
		return "Status 5"
	case "other recognized non-ready state":
		return "Not ready"
	case "status request failure", "":
		return "Unknown"
	default:
		return "Unknown"
	}
}

func storedFilePositivelyDiffers(names []string, name string, body []byte, downErr error, size int64, sum string) bool {
	present := false
	for _, have := range names {
		if have == name {
			present = true
			break
		}
	}
	if !present {
		return true
	}
	if downErr != nil {
		return false
	}
	return int64(len(body)) != size || app.PayloadSHA256(body) != sum
}
