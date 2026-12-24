package app

import "openxmaker/internal/printer"

// StoreName refuses a destination that is not a single .xcode basename.
func StoreName(name string) error {
	_, err := printer.DeclareText(name, 0)
	return err
}

// StoredLine is one inventory name used by native/experimental start listing.
type StoredLine struct {
	Name string
	Size string
}
