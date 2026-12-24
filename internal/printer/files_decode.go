package printer

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"golang.org/x/net/html"
)

var knownFileKeys = map[string]struct{}{
	"Name": {}, "Size": {}, "Width": {}, "Depth": {}, "Height": {},
	"Weight": {}, "Time": {}, "Status": {}, "Image": {}, "Video": {}, "VideoSize": {},
}

func decodeInventory(raw []byte) (*Inventory, error) {
	fields, err := decodeObject(raw)
	if err != nil {
		return nil, err
	}
	inv := &Inventory{
		ResultExtra: map[string]json.RawMessage{},
		TopExtra:    map[string]json.RawMessage{},
		Raw:         append([]byte(nil), raw...),
	}
	var result json.RawMessage
	for key, value := range fields {
		switch key {
		case "func":
			if s, ok := jsonString(value); ok {
				inv.Func = &s
				continue
			}
		case "result":
			result = append(json.RawMessage(nil), value...)
			continue
		}
		inv.TopExtra[key] = append(json.RawMessage(nil), value...)
	}
	if len(result) == 0 {
		return nil, &Error{Kind: KindShape, Err: errors.New("result is missing")}
	}
	nested, err := decodeObject(result)
	if err != nil {
		var pe *Error
		if errors.As(err, &pe) && pe.Kind == KindJSON {
			return nil, err
		}
		return nil, &Error{Kind: KindShape, Err: errors.New("result is not an object")}
	}
	var filesRaw json.RawMessage
	for key, value := range nested {
		switch key {
		case "MessageCode":
			if jsonNumber(value) {
				inv.MessageCode = append(json.RawMessage(nil), value...)
				continue
			}
		case "Message":
			if s, ok := jsonString(value); ok {
				inv.Message = &s
				continue
			}
		case "Files":
			filesRaw = append(json.RawMessage(nil), value...)
			continue
		}
		inv.ResultExtra[key] = append(json.RawMessage(nil), value...)
	}
	if len(filesRaw) == 0 {
		return nil, &Error{Kind: KindShape, Err: errors.New("result.Files is missing")}
	}
	files, err := decodeFileArray(filesRaw)
	if err != nil {
		return nil, err
	}
	inv.Files = files
	return inv, nil
}

func decodeFileArray(raw json.RawMessage) ([]InventoryFile, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	token, err := dec.Token()
	if err != nil {
		return nil, &Error{Kind: KindJSON, Err: err}
	}
	if delim, ok := token.(json.Delim); !ok || delim != '[' {
		return nil, &Error{Kind: KindShape, Err: errors.New("result.Files is not an array")}
	}
	var files []InventoryFile
	for dec.More() {
		var obj json.RawMessage
		if err := dec.Decode(&obj); err != nil {
			return nil, &Error{Kind: KindJSON, Err: err}
		}
		file, err := decodeFileRecord(obj)
		if err != nil {
			return nil, err
		}
		files = append(files, file)
	}
	end, err := dec.Token()
	if err != nil {
		return nil, &Error{Kind: KindJSON, Err: err}
	}
	if delim, ok := end.(json.Delim); !ok || delim != ']' {
		return nil, &Error{Kind: KindJSON, Err: errors.New("file array was not closed")}
	}
	return files, nil
}

func decodeFileRecord(raw json.RawMessage) (InventoryFile, error) {
	fields, err := decodeObject(raw)
	if err != nil {
		return InventoryFile{}, err
	}
	var file InventoryFile
	file.Extra = map[string]json.RawMessage{}
	for key, value := range fields {
		if _, known := knownFileKeys[key]; !known {
			file.Extra[key] = append(json.RawMessage(nil), value...)
			continue
		}
		switch key {
		case "Name":
			if s, ok := jsonString(value); ok {
				file.Name = s
			} else {
				file.Extra[key] = append(json.RawMessage(nil), value...)
			}
		case "Video":
			if s, ok := jsonString(value); ok {
				file.Video = s
				file.HasVideo = true
			} else {
				file.Extra[key] = append(json.RawMessage(nil), value...)
			}
		case "Image":
			if _, ok := jsonString(value); ok {
				file.HasImage = true
			} else {
				file.Extra[key] = append(json.RawMessage(nil), value...)
			}
		case "Size":
			file.Size = assignInt(value, key, &file)
		case "Width":
			file.Width = assignInt(value, key, &file)
		case "Depth":
			file.Depth = assignInt(value, key, &file)
		case "Height":
			file.Height = assignInt(value, key, &file)
		case "Weight":
			file.Weight = assignInt(value, key, &file)
		case "Time":
			file.Time = assignInt(value, key, &file)
		case "Status":
			file.Status = assignInt(value, key, &file)
		case "VideoSize":
			file.VideoSize = assignInt(value, key, &file)
		}
	}
	return file, nil
}

func assignInt(value json.RawMessage, key string, file *InventoryFile) *int64 {
	n, ok := jsonInt64(value)
	if !ok {
		file.Extra[key] = append(json.RawMessage(nil), value...)
		return nil
	}
	return &n
}

func jsonInt64(raw json.RawMessage) (int64, bool) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	token, err := dec.Token()
	if err != nil {
		return 0, false
	}
	number, ok := token.(json.Number)
	if !ok {
		return 0, false
	}
	var extra any
	if err := dec.Decode(&extra); !errors.Is(err, io.EOF) {
		return 0, false
	}
	n, err := number.Int64()
	if err != nil {
		return 0, false
	}
	return n, true
}

type listingCell struct {
	href     string
	nameAttr string
	text     string
}

func parseMongooseListing(body []byte) ([]PhysicalFile, error) {
	z := html.NewTokenizer(bytes.NewReader(body))
	var files []PhysicalFile
	var row []listingCell
	var cur *listingCell
	inRow := false
	sawTable := false
	for {
		switch z.Next() {
		case html.ErrorToken:
			if errors.Is(z.Err(), io.EOF) {
				if !sawTable {
					return nil, &Error{Kind: KindShape, Err: errors.New("directory response has no table")}
				}
				return files, nil
			}
			return nil, &Error{Kind: KindShape, Err: z.Err()}
		case html.StartTagToken, html.SelfClosingTagToken:
			tag, _ := z.TagName()
			switch string(tag) {
			case "table":
				sawTable = true
			case "tr":
				inRow = true
				row = nil
			case "td":
				if !inRow {
					break
				}
				cell := listingCell{}
				for {
					key, val, more := z.TagAttr()
					if string(key) == "name" {
						cell.nameAttr = string(val)
					}
					if !more {
						break
					}
				}
				cur = &cell
			case "a":
				if cur == nil {
					break
				}
				for {
					key, val, more := z.TagAttr()
					if string(key) == "href" {
						cur.href = string(val)
					}
					if !more {
						break
					}
				}
			}
		case html.EndTagToken:
			tag, _ := z.TagName()
			switch string(tag) {
			case "td":
				if cur != nil {
					row = append(row, *cur)
					cur = nil
				}
			case "tr":
				if inRow {
					if file, ok := xcodeFromRow(row); ok {
						files = append(files, file)
					}
				}
				inRow = false
				row = nil
				cur = nil
			}
		case html.TextToken:
			if cur != nil {
				cur.text += string(z.Text())
			}
		}
	}
}

func xcodeFromRow(row []listingCell) (PhysicalFile, bool) {
	if len(row) == 0 || row[0].href == "" {
		return PhysicalFile{}, false
	}
	href := row[0].href
	if href == ".." || strings.HasSuffix(href, "/") || strings.Contains(href, "://") || strings.HasPrefix(href, "/") || strings.Contains(href, "?") {
		return PhysicalFile{}, false
	}
	name, err := url.PathUnescape(href)
	if err != nil || strings.Contains(name, "/") || strings.Contains(name, `\`) || !strings.HasSuffix(name, ".xcode") {
		return PhysicalFile{}, false
	}
	if err := validateXcodeName(name); err != nil {
		return PhysicalFile{}, false
	}
	file := PhysicalFile{Name: name}
	if len(row) >= 3 && row[2].nameAttr != "" && row[2].nameAttr != "-1" {
		n, err := strconv.ParseInt(row[2].nameAttr, 10, 64)
		if err == nil && n >= 0 {
			file.Size = n
			file.HasSize = true
		}
	}
	return file, true
}

func validateXcodeName(name string) error {
	if err := validateBase(name); err != nil {
		return err
	}
	if !strings.HasSuffix(name, ".xcode") {
		return &Error{Kind: KindConfig, Err: fmt.Errorf("name must be a .xcode file: %s", name)}
	}
	return nil
}

func validateBase(name string) error {
	if name == "" || name == "." || name == ".." {
		return &Error{Kind: KindConfig, Err: errors.New("file name is empty")}
	}
	if strings.Contains(name, "/") || strings.Contains(name, `\`) || strings.ContainsRune(name, 0) {
		return &Error{Kind: KindConfig, Err: fmt.Errorf("file name is not a single basename: %s", name)}
	}
	for _, r := range name {
		if r < 0x20 || r == 0x7f {
			return &Error{Kind: KindConfig, Err: fmt.Errorf("file name contains a control character: %s", name)}
		}
	}
	if isReservedWindowsName(name) {
		return &Error{Kind: KindConfig, Err: fmt.Errorf("file name is reserved on Windows: %s", name)}
	}
	return nil
}

func validateLocalPath(path string) error {
	if path == "" || strings.ContainsRune(path, 0) {
		return &Error{Kind: KindLocal, Err: errors.New("output path is empty")}
	}
	parts := strings.FieldsFunc(path, func(r rune) bool { return r == '/' || r == '\\' })
	for _, part := range parts {
		if part == "." || part == ".." {
			return &Error{Kind: KindLocal, Err: fmt.Errorf("output path contains %s", part)}
		}
		if isReservedWindowsName(part) {
			return &Error{Kind: KindLocal, Err: fmt.Errorf("output path contains a reserved name: %s", part)}
		}
	}
	return nil
}

func isReservedWindowsName(name string) bool {
	base := name
	if i := strings.IndexByte(base, '.'); i >= 0 {
		base = base[:i]
	}
	switch strings.ToUpper(base) {
	case "CON", "PRN", "AUX", "NUL":
		return true
	}
	if len(base) == 4 {
		prefix := strings.ToUpper(base[:3])
		if (prefix == "COM" || prefix == "LPT") && base[3] >= '1' && base[3] <= '9' {
			return true
		}
	}
	return false
}

func destinationPath(dest, name string) (string, error) {
	info, err := os.Stat(dest)
	if err == nil && info.IsDir() {
		joined := filepath.Join(dest, name)
		rel, err := filepath.Rel(dest, joined)
		if err != nil || strings.HasPrefix(rel, "..") || filepath.IsAbs(rel) {
			return "", &Error{Kind: KindLocal, Err: errors.New("output path escapes the destination directory")}
		}
		return joined, nil
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return "", &Error{Kind: KindLocal, Err: err}
	}
	parent := filepath.Dir(dest)
	info, err = os.Stat(parent)
	if err != nil || !info.IsDir() {
		return "", &Error{Kind: KindLocal, Err: fmt.Errorf("output directory does not exist: %s", parent)}
	}
	return dest, nil
}

func choosePhysical(dirs []DirectoryList, root, name string) (PhysicalFile, error) {
	var matches []PhysicalFile
	var dirErr error
	for _, dir := range dirs {
		if root != "" && dir.Root != root {
			continue
		}
		if dir.Err != nil {
			if root != "" {
				dirErr = dir.Err
			}
			continue
		}
		for _, file := range dir.Files {
			if file.Name == name {
				matches = append(matches, file)
			}
		}
	}
	if root != "" && dirErr != nil && len(matches) == 0 {
		return PhysicalFile{}, dirErr
	}
	switch len(matches) {
	case 0:
		if root != "" {
			return PhysicalFile{}, &Error{Kind: KindLocal, Err: fmt.Errorf("%s is not in the %s directory", name, root)}
		}
		return PhysicalFile{}, &Error{Kind: KindLocal, Err: fmt.Errorf("%s is not in a print-file directory", name)}
	case 1:
		return matches[0], nil
	default:
		return PhysicalFile{}, &Error{Kind: KindLocal, Err: fmt.Errorf("%s is listed in more than one directory; set --root", name)}
	}
}

func compareReports(report FileReport) (discrepancies, history []string) {
	var notes []string
	physical := map[string]PhysicalFile{}
	for _, dir := range report.Directories {
		if dir.Err != nil {
			continue
		}
		seen := map[string]struct{}{}
		for _, file := range dir.Files {
			if _, ok := seen[file.Name]; ok {
				notes = append(notes, fmt.Sprintf("%s: duplicate name in %s", file.Name, dir.Root))
			}
			seen[file.Name] = struct{}{}
			if prev, ok := physical[file.Name]; ok && prev.Root != file.Root {
				notes = append(notes, fmt.Sprintf("%s: present in both %s and %s", file.Name, prev.Root, file.Root))
			} else if !ok {
				physical[file.Name] = file
			}
		}
	}
	if report.InventoryErr == nil && report.Inventory != nil {
		notes = append(notes, compareSets("inventory", report.Inventory.Files, physical)...)
	}
	if report.PrintedErr == nil && report.Printed != nil && report.InventoryErr == nil && report.Inventory != nil {
		printed := map[string]InventoryFile{}
		for _, file := range report.Printed.Files {
			printed[file.Name] = file
		}
		for _, file := range report.Inventory.Files {
			other, ok := printed[file.Name]
			if !ok {
				history = append(history, fmt.Sprintf("%s: in inventory, not in printed history", file.Name))
				continue
			}
			if file.Size != nil && other.Size != nil && *file.Size != *other.Size {
				history = append(history, fmt.Sprintf("%s: inventory size %d, printed history size %d", file.Name, *file.Size, *other.Size))
			}
		}
		for _, file := range report.Printed.Files {
			if file.Name != "" && !seenInventory(report.Inventory.Files, file.Name) {
				history = append(history, fmt.Sprintf("%s: in printed history, not in inventory", file.Name))
			}
		}
	}
	sort.Strings(notes)
	sort.Strings(history)
	return notes, history
}

func seenInventory(files []InventoryFile, name string) bool {
	for _, file := range files {
		if file.Name == name {
			return true
		}
	}
	return false
}

func compareSets(label string, files []InventoryFile, physical map[string]PhysicalFile) []string {
	var notes []string
	seen := map[string]struct{}{}
	for _, file := range files {
		if file.Name == "" {
			continue
		}
		seen[file.Name] = struct{}{}
		phys, ok := physical[file.Name]
		if !ok {
			notes = append(notes, fmt.Sprintf("%s: in %s, not in a physical directory", file.Name, label))
			continue
		}
		if file.Size != nil && phys.HasSize && *file.Size != phys.Size {
			notes = append(notes, fmt.Sprintf("%s: %s size %d, %s directory size %d", file.Name, label, *file.Size, phys.Root, phys.Size))
		}
	}
	for name := range physical {
		if _, ok := seen[name]; !ok {
			notes = append(notes, fmt.Sprintf("%s: in physical directory, not in %s", name, label))
		}
	}
	return notes
}

func notesFor(name string, notes []string) []string {
	var matched []string
	prefix := name + ":"
	for _, note := range notes {
		if strings.HasPrefix(note, prefix) {
			matched = append(matched, note)
		}
	}
	return matched
}
