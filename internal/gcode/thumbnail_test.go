package gcode

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/color"
	"image/png"
	"strconv"
	"strings"
	"testing"
)

func TestParseThumbnailsAndResize(t *testing.T) {
	src := syntheticThumbnailBlock(t)
	parsed, err := parseInput([]byte(src))
	if err != nil {
		t.Fatal(err)
	}
	thumbs, err := parseThumbnails(parsed.Lines)
	if err != nil {
		t.Fatal(err)
	}
	if thumbs.Source48.Bounds().Dx() != 48 || thumbs.Source300.Bounds().Dx() != 300 {
		t.Fatalf("source sizes")
	}
	img48 := decodeXcodeLine(t, thumbs.Line48)
	img140 := decodeXcodeLine(t, thumbs.Line140)
	if img48.Bounds().Dx() != 48 || img140.Bounds().Dx() != 140 {
		t.Fatalf("output sizes %v %v", img48.Bounds(), img140.Bounds())
	}
	if !samePixels(thumbs.Source48, img48) {
		t.Fatal("48x48 pixels changed")
	}
}

func TestThumbnailRejectsBadBase64AndSize(t *testing.T) {
	good := syntheticThumbnailBlock(t)
	bad := strings.Replace(good, "; thumbnail begin 48x48 ", "; thumbnail begin 48x48 ", 1)
	bad = strings.Replace(bad, firstPayloadLine(good), "; !!!!", 1)
	parsed, err := parseInput([]byte(bad))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := parseThumbnails(parsed.Lines); err == nil {
		t.Fatal("expected bad base64 rejection")
	}

	mismatch := strings.Replace(good, "thumbnail begin 48x48", "thumbnail begin 300x300", 1)
	parsed, err = parseInput([]byte(mismatch))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := parseThumbnails(parsed.Lines); err == nil {
		t.Fatal("expected size rejection")
	}
}

func TestThumbnailMissingBlock(t *testing.T) {
	parsed, err := parseInput([]byte("; HEADER_BLOCK_START\n; HEADER_BLOCK_END\n"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := parseThumbnails(parsed.Lines); err == nil || !strings.Contains(err.Error(), "missing required") {
		t.Fatalf("%v", err)
	}
}

func decodeXcodeLine(t *testing.T, line string) image.Image {
	t.Helper()
	raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(line, ";"))
	if err != nil {
		t.Fatal(err)
	}
	img, err := png.Decode(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	return img
}

func samePixels(a, b image.Image) bool {
	if a.Bounds() != b.Bounds() {
		return false
	}
	for y := a.Bounds().Min.Y; y < a.Bounds().Max.Y; y++ {
		for x := a.Bounds().Min.X; x < a.Bounds().Max.X; x++ {
			if a.At(x, y) != b.At(x, y) {
				return false
			}
		}
	}
	return true
}

func firstPayloadLine(block string) string {
	for _, line := range strings.Split(block, "\n") {
		if strings.HasPrefix(line, "; ") && !strings.Contains(line, "thumbnail") && !strings.Contains(line, "THUMBNAIL") && len(strings.TrimSpace(strings.TrimPrefix(line, ";"))) > 8 {
			return line
		}
	}
	return ""
}

func syntheticThumbnailBlock(t *testing.T) string {
	t.Helper()
	return thumbnailBlockFor(t, 48, solidPNG(t, 48, color.NRGBA{R: 200, A: 255})) +
		thumbnailBlockFor(t, 300, solidPNG(t, 300, color.NRGBA{B: 180, A: 255}))
}

func thumbnailBlockFor(t *testing.T, size int, raw []byte) string {
	t.Helper()
	payload := base64.StdEncoding.EncodeToString(raw)
	var b strings.Builder
	b.WriteString("; THUMBNAIL_BLOCK_START\n;\n")
	b.WriteString("; thumbnail begin ")
	b.WriteString(strconv.Itoa(size) + "x" + strconv.Itoa(size) + " " + strconv.Itoa(len(payload)))
	b.WriteString("\n")
	for len(payload) > 0 {
		n := 76
		if n > len(payload) {
			n = len(payload)
		}
		b.WriteString("; ")
		b.WriteString(payload[:n])
		b.WriteString("\n")
		payload = payload[n:]
	}
	b.WriteString("; thumbnail end\n; THUMBNAIL_BLOCK_END\n\n")
	return b.String()
}

func solidPNG(t *testing.T, size int, c color.NRGBA) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			img.SetNRGBA(x, y, c)
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}
