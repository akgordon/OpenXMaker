package printer

import (
	"context"
	"encoding/json"
)

const opSettings = "getPrinterSettings"

// GetPrinterSettings fetches GET /api/getPrinterSettings and returns the raw JSON object.
// The 18 December 2026 ready-state sample is recorded in docs/API.md. Field meanings are not defined.
func (c *Client) GetPrinterSettings(ctx context.Context) ([]byte, error) {
	ex, err := c.get(ctx, opSettings, "/api/getPrinterSettings")
	if err != nil {
		return nil, err
	}
	if !json.Valid(ex.Raw) || len(ex.Raw) == 0 || ex.Raw[0] != '{' {
		return nil, &Error{Kind: KindShape, Op: opSettings, URL: ex.URL, Status: ex.StatusCode, Raw: ex.Raw}
	}
	return RedactIP(ex.Raw), nil
}
