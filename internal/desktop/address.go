package desktop

import (
	"fmt"
	"net"
	"strings"

	"openxmaker/internal/printer"
)

// ValidateAddress accepts a hostname or IP address using the existing printer
// client rules. It does not accept a scheme, path, or port.
func ValidateAddress(address string) (string, error) {
	address = strings.TrimSpace(address)
	if address == "" {
		return "", fmt.Errorf("enter a printer IP address")
	}
	if _, err := printer.New(address, printer.DefaultPort, printer.DefaultTimeout); err != nil {
		return "", fmt.Errorf("printer address is invalid")
	}
	bare := address
	if strings.HasPrefix(bare, "[") && strings.HasSuffix(bare, "]") && len(bare) > 2 {
		bare = bare[1 : len(bare)-1]
	}
	if ip := net.ParseIP(bare); ip != nil {
		return bare, nil
	}
	return address, nil
}
