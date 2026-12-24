package desktop

import "testing"

func TestParseDisplayRejectsNullAndMalformedValues(t *testing.T) {
	fields := parseDisplay(
		[]byte(`{"func":"getState","result":1}`),
		[]byte(`{"func":"getPrintInfo","result":{"Model":"X-MAKER JOY AI+","Message":"Printer is ready.","LastName":"cube.xcode","RecoveryPrint":null}}`),
		[]byte(`{"func":"getPrintTemp","result":{"ExtCurrent":null,"ExtTarget":"hot"}}`),
		[]byte(`{"func":"getPrintProgress","result":{"Progress":null,"TimeUsed":null}}`),
	)
	if fields.nozzleCurrent != unavailable || fields.nozzleTarget != unavailable {
		t.Fatalf("null/malformed temps %+v", fields)
	}
	if fields.progress != unavailable || fields.elapsed != unavailable {
		t.Fatalf("null progress %+v", fields)
	}
	if fields.recovery != unavailable {
		t.Fatalf("unknown recovery %q", fields.recovery)
	}
	if fields.currentFile != "cube.xcode" {
		t.Fatalf("last name %q", fields.currentFile)
	}
}

func TestParseDisplayKeepsValidZeroValues(t *testing.T) {
	fields := parseDisplay(
		[]byte(`{"func":"getState","result":1}`),
		[]byte(`{"func":"getPrintInfo","result":{"RecoveryPrint":false}}`),
		[]byte(`{"func":"getPrintTemp","result":{"ExtCurrent":0,"ExtTarget":0}}`),
		[]byte(`{"func":"getPrintProgress","result":{"Progress":0,"TimeUsed":0}}`),
	)
	if fields.nozzleCurrent != "0.0 °C" || fields.nozzleTarget != "0.0 °C" {
		t.Fatalf("zero temps %+v", fields)
	}
	if fields.progress != "0%" || fields.progressValue != 0 || fields.elapsed != "00:00:00" {
		t.Fatalf("zero progress %+v", fields)
	}
	if fields.recovery != "None" {
		t.Fatalf("recovery %q", fields.recovery)
	}
}

func TestParseDisplayRejectsInvalidProgress(t *testing.T) {
	fields := parseDisplay(nil, nil, nil, []byte(`{"func":"getPrintProgress","result":{"Progress":150,"TimeUsed":-3}}`))
	if fields.progress != unavailable || fields.elapsed != unavailable {
		t.Fatalf("invalid progress %+v", fields)
	}
	missing := parseDisplay(nil, nil, nil, []byte(`{"func":"getPrintProgress","result":{}}`))
	if missing.progress != unavailable || missing.elapsed != unavailable {
		t.Fatalf("missing progress %+v", missing)
	}
}
