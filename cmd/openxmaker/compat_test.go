package main

import (
	"context"

	"openxmaker/internal/app"
	"openxmaker/internal/printer"
)

type translatedEndpoint = app.TranslatedEndpoint
type translatedUploadResult = app.TranslatedUploadResult
type translatedStartResult = app.TranslatedStartResult
type translatedStartCall = app.TranslatedStartCall
type translatedUploadDeps = app.TranslatedUploadDeps
type translatedStartDeps = app.TranslatedStartDeps

const (
	translatedUploadStoredVerified   = app.TranslatedUploadStoredVerified
	translatedUploadStoredUnverified = app.TranslatedUploadStoredUnverified
	translatedUploadUncertain        = app.TranslatedUploadUncertain
	translatedUploadDefaultMaxLen    = app.TranslatedUploadDefaultMaxLen
	translatedStartAcknowledged      = app.TranslatedStartAcknowledged
	translatedStartUncertain         = app.TranslatedStartUncertain
	translatedStartNotAttempted      = app.TranslatedStartNotAttempted
	printClassNative                 = app.PrintClassNative
	printClassExperimental           = app.PrintClassExperimental
	authorizationTranslated          = app.AuthorizationTranslated
)

func executeTranslatedUpload(ctx context.Context, deps translatedUploadDeps, path, name string, approved bool, maxLen int64) translatedUploadResult {
	return app.ExecuteTranslatedUpload(ctx, deps, path, name, approved, maxLen)
}

func executeTranslatedPrintStart(ctx context.Context, deps translatedStartDeps, path, name string, approved bool) translatedStartResult {
	return app.ExecuteTranslatedPrintStart(ctx, deps, path, name, approved)
}

func liveTranslatedUploadDeps(ep translatedEndpoint) translatedUploadDeps {
	return app.LiveTranslatedUploadDeps(ep)
}

func liveTranslatedStartDeps(ep translatedEndpoint) translatedStartDeps {
	return app.LiveTranslatedStartDeps(ep)
}

func planTranslatedUpload(path, name string, existing []string, maxLen int64) (app.TranslatedUploadPlan, error) {
	return app.PlanTranslatedUpload(path, name, existing, maxLen)
}

func classifyPrintContent(body []byte) (string, error) {
	return app.ClassifyPrintContent(body)
}

func productionStartAllowed(class string) error {
	return app.ProductionStartAllowed(class)
}

func payloadSHA256(body []byte) string {
	return app.PayloadSHA256(body)
}

func readTranslatedHTTPStatus(ctx context.Context, client *printer.Client) ([]byte, []byte, error) {
	return app.ReadTranslatedHTTPStatus(ctx, client)
}

func listGcodeOnPorts(ctx context.Context, host string, apiPort, filePort int) ([]app.StoredLine, error) {
	return app.ListGcodeOnPorts(ctx, host, apiPort, filePort)
}

func startTranslatedPrint(ctx context.Context, ep translatedEndpoint, name string) translatedStartCall {
	return app.StartTranslatedPrint(ctx, ep, name)
}
