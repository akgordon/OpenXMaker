package gcode

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"strconv"
	"strings"
)

const (
	maxThumbnailDecoded = 64 << 10
	thumb48             = 48
	thumb300            = 300
	thumb140            = 140
	pngSignature        = "\x89PNG\r\n\x1a\n"
)

// Thumbnails holds the decoded source images and encoded Xcode lines.
type Thumbnails struct {
	Source48  image.Image
	Source300 image.Image
	Line48    string
	Line140   string
}

func parseThumbnails(lines []SourceLine) (Thumbnails, error) {
	found := map[int][]byte{}
	var (
		inBlock   bool
		width     int
		height    int
		declared  int
		payload   strings.Builder
		blockLine int
	)
	flush := func(endLine int) error {
		if width == 0 {
			return nil
		}
		raw, err := decodeThumbnail(payload.String(), declared, width, height, blockLine)
		if err != nil {
			return err
		}
		if _, exists := found[width]; exists {
			return lineErrorf(endLine, "duplicate %dx%d thumbnail", width, height)
		}
		found[width] = raw
		width, height, declared = 0, 0, 0
		payload.Reset()
		return nil
	}

	for _, line := range lines {
		text := strings.TrimSpace(string(line.Text))
		switch {
		case text == "; THUMBNAIL_BLOCK_START":
			inBlock = true
		case text == "; THUMBNAIL_BLOCK_END":
			if err := flush(line.Number); err != nil {
				return Thumbnails{}, err
			}
			inBlock = false
		case strings.HasPrefix(text, "; thumbnail begin "):
			if !inBlock {
				return Thumbnails{}, lineErrorf(line.Number, "thumbnail begin outside block")
			}
			if err := flush(line.Number); err != nil {
				return Thumbnails{}, err
			}
			w, h, n, err := parseThumbnailBegin(text)
			if err != nil {
				return Thumbnails{}, lineErrorf(line.Number, "%v", err)
			}
			width, height, declared = w, h, n
			blockLine = line.Number
		case text == "; thumbnail end":
			if err := flush(line.Number); err != nil {
				return Thumbnails{}, err
			}
		case inBlock && width > 0 && strings.HasPrefix(text, ";"):
			chunk := strings.TrimSpace(strings.TrimPrefix(text, ";"))
			if chunk == "" {
				continue
			}
			if payload.Len()+len(chunk) > declared+4 {
				return Thumbnails{}, lineErrorf(line.Number, "thumbnail payload exceeds declared length")
			}
			payload.WriteString(chunk)
		}
	}
	if err := flush(0); err != nil {
		return Thumbnails{}, err
	}

	raw48, ok48 := found[thumb48]
	raw300, ok300 := found[thumb300]
	if !ok48 || !ok300 {
		return Thumbnails{}, lineErrorf(0, "missing required 48x48 and 300x300 thumbnails")
	}
	img48, err := decodePNG(raw48, thumb48, thumb48)
	if err != nil {
		return Thumbnails{}, lineErrorf(0, "48x48 thumbnail: %v", err)
	}
	img300, err := decodePNG(raw300, thumb300, thumb300)
	if err != nil {
		return Thumbnails{}, lineErrorf(0, "300x300 thumbnail: %v", err)
	}
	line48, err := encodeXcodeImage(img48)
	if err != nil {
		return Thumbnails{}, err
	}
	resized := resizeBilinear(img300, thumb140, thumb140)
	line140, err := encodeXcodeImage(resized)
	if err != nil {
		return Thumbnails{}, err
	}
	return Thumbnails{Source48: img48, Source300: img300, Line48: line48, Line140: line140}, nil
}

func parseThumbnailBegin(text string) (int, int, int, error) {
	fields := strings.Fields(strings.TrimPrefix(text, "; thumbnail begin "))
	if len(fields) != 2 {
		return 0, 0, 0, fmt.Errorf("malformed thumbnail begin")
	}
	size := strings.Split(fields[0], "x")
	if len(size) != 2 {
		return 0, 0, 0, fmt.Errorf("malformed thumbnail size")
	}
	width, err := strconv.Atoi(size[0])
	if err != nil {
		return 0, 0, 0, fmt.Errorf("malformed thumbnail width")
	}
	height, err := strconv.Atoi(size[1])
	if err != nil {
		return 0, 0, 0, fmt.Errorf("malformed thumbnail height")
	}
	declared, err := strconv.Atoi(fields[1])
	if err != nil || declared <= 0 {
		return 0, 0, 0, fmt.Errorf("malformed thumbnail length")
	}
	if !((width == thumb48 && height == thumb48) || (width == thumb300 && height == thumb300)) {
		return 0, 0, 0, fmt.Errorf("unsupported thumbnail size %dx%d", width, height)
	}
	return width, height, declared, nil
}

func decodeThumbnail(payload string, declared, width, height, line int) ([]byte, error) {
	if payload == "" {
		return nil, lineErrorf(line, "empty thumbnail payload")
	}
	if len(payload) != declared {
		return nil, lineErrorf(line, "thumbnail length %d does not match declared %d", len(payload), declared)
	}
	raw, err := base64.StdEncoding.DecodeString(payload)
	if err != nil {
		return nil, lineErrorf(line, "invalid thumbnail base64")
	}
	if len(raw) == 0 || len(raw) > maxThumbnailDecoded {
		return nil, lineErrorf(line, "thumbnail decoded size %d is out of bounds", len(raw))
	}
	if err := checkPNGHeader(raw, width, height); err != nil {
		return nil, lineErrorf(line, "%v", err)
	}
	return raw, nil
}

func checkPNGHeader(raw []byte, width, height int) error {
	if len(raw) < 24 || string(raw[:8]) != pngSignature {
		return fmt.Errorf("thumbnail is not a PNG")
	}
	if string(raw[12:16]) != "IHDR" {
		return fmt.Errorf("PNG missing IHDR")
	}
	gotW := int(binary.BigEndian.Uint32(raw[16:20]))
	gotH := int(binary.BigEndian.Uint32(raw[20:24]))
	if gotW != width || gotH != height {
		return fmt.Errorf("PNG size %dx%d does not match declared %dx%d", gotW, gotH, width, height)
	}
	return nil
}

func decodePNG(raw []byte, width, height int) (image.Image, error) {
	img, err := png.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	b := img.Bounds()
	if b.Dx() != width || b.Dy() != height {
		return nil, fmt.Errorf("decoded size %dx%d", b.Dx(), b.Dy())
	}
	return img, nil
}

func encodeXcodeImage(img image.Image) (string, error) {
	var buf bytes.Buffer
	enc := png.Encoder{CompressionLevel: png.DefaultCompression}
	if err := enc.Encode(&buf, img); err != nil {
		return "", err
	}
	return ";" + base64.StdEncoding.EncodeToString(buf.Bytes()), nil
}

func resizeBilinear(src image.Image, width, height int) *image.NRGBA {
	dst := image.NewNRGBA(image.Rect(0, 0, width, height))
	sb := src.Bounds()
	sw := float64(sb.Dx())
	sh := float64(sb.Dy())
	for y := 0; y < height; y++ {
		fy := (float64(y)+0.5)*sh/float64(height) - 0.5
		y0 := int(fy)
		wy := fy - float64(y0)
		if y0 < 0 {
			y0 = 0
			wy = 0
		}
		y1 := y0 + 1
		if y1 >= sb.Dy() {
			y1 = sb.Dy() - 1
		}
		for x := 0; x < width; x++ {
			fx := (float64(x)+0.5)*sw/float64(width) - 0.5
			x0 := int(fx)
			wx := fx - float64(x0)
			if x0 < 0 {
				x0 = 0
				wx = 0
			}
			x1 := x0 + 1
			if x1 >= sb.Dx() {
				x1 = sb.Dx() - 1
			}
			c00 := nrgbaAt(src, sb.Min.X+x0, sb.Min.Y+y0)
			c10 := nrgbaAt(src, sb.Min.X+x1, sb.Min.Y+y0)
			c01 := nrgbaAt(src, sb.Min.X+x0, sb.Min.Y+y1)
			c11 := nrgbaAt(src, sb.Min.X+x1, sb.Min.Y+y1)
			dst.SetNRGBA(x, y, color.NRGBA{
				R: lerp2(c00.R, c10.R, c01.R, c11.R, wx, wy),
				G: lerp2(c00.G, c10.G, c01.G, c11.G, wx, wy),
				B: lerp2(c00.B, c10.B, c01.B, c11.B, wx, wy),
				A: lerp2(c00.A, c10.A, c01.A, c11.A, wx, wy),
			})
		}
	}
	return dst
}

func nrgbaAt(img image.Image, x, y int) color.NRGBA {
	r, g, b, a := img.At(x, y).RGBA()
	return color.NRGBA{R: uint8(r >> 8), G: uint8(g >> 8), B: uint8(b >> 8), A: uint8(a >> 8)}
}

func lerp2(c00, c10, c01, c11 uint8, wx, wy float64) uint8 {
	top := float64(c00)*(1-wx) + float64(c10)*wx
	bot := float64(c01)*(1-wx) + float64(c11)*wx
	v := top*(1-wy) + bot*wy
	if v < 0 {
		return 0
	}
	if v > 255 {
		return 255
	}
	return uint8(v + 0.5)
}
