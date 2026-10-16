package analyze

import (
	"bytes"
	"encoding/binary"
	"encoding/xml"
	"fmt"
	"image"
	_ "image/gif"  // register GIF
	_ "image/jpeg" // register JPEG
	_ "image/png"  // register PNG
	"io"
	"os"
	"strings"

	_ "golang.org/x/image/bmp"  // register BMP
	_ "golang.org/x/image/tiff" // register TIFF
	_ "golang.org/x/image/webp" // register WebP

	"github.com/QUERYLYTIC/data-sample-report/internal/model"
)

func analyzeImage(f *model.File) error {
	asFiles(f) // images are always sampled as whole files
	head, err := readHead(f.Abs, 1<<16)
	if err != nil {
		return err
	}
	switch f.Subtype {
	case "SVG":
		svgSize(f, head)
		return nil
	case "PSD":
		if len(head) >= 26 && bytes.HasPrefix(head, []byte("8BPS")) {
			f.SetDetail("height", int(binary.BigEndian.Uint32(head[14:18])))
			f.SetDetail("width", int(binary.BigEndian.Uint32(head[18:22])))
			f.SetDetail("channels", int(binary.BigEndian.Uint16(head[12:14])))
		}
		return nil
	case "HEIC", "HEIF", "AVIF":
		if w, h, ok := ispeSize(head); ok {
			f.SetDetail("width", w)
			f.SetDetail("height", h)
		}
		return nil
	}
	fh, err := os.Open(f.Abs)
	if err != nil {
		return err
	}
	defer fh.Close()
	if cfg, format, err := image.DecodeConfig(fh); err == nil {
		f.SetDetail("width", cfg.Width)
		f.SetDetail("height", cfg.Height)
		f.SetDetail("format", format)
		f.SetDetail("color_model", colorModelName(cfg))
	}
	var tiffData []byte
	switch {
	case bytes.HasPrefix(head, []byte{0xff, 0xd8}):
		tiffData = jpegExif(f.Abs)
	case bytes.HasPrefix(head, []byte("II*\x00")) || bytes.HasPrefix(head, []byte("MM\x00*")):
		tiffData, _ = readHead(f.Abs, 4<<20) // TIFF-based, including most camera RAW files
	}
	if tiffData != nil {
		ex := parseExif(tiffData)
		if ex.make != "" {
			f.SetDetail("camera_make", ex.make)
		}
		if ex.model != "" {
			f.SetDetail("camera_model", ex.model)
		}
		if ex.taken != "" {
			f.SetDetail("taken", ex.taken)
		}
		if ex.gps {
			f.SetDetail("gps", true)
		}
	}
	return nil
}

func colorModelName(cfg image.Config) string {
	s := fmt.Sprintf("%T", cfg.ColorModel)
	s = strings.TrimPrefix(s, "*")
	s = strings.TrimPrefix(s, "color.")
	switch {
	case strings.Contains(s, "Palette"):
		return "palette"
	case strings.Contains(s, "modelFunc"):
		return "rgb"
	}
	return strings.ToLower(s)
}

func readHead(path string, n int) ([]byte, error) {
	fh, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer fh.Close()
	buf := make([]byte, n)
	k, err := io.ReadFull(fh, buf)
	if err != nil && err != io.ErrUnexpectedEOF && err != io.EOF {
		return nil, err
	}
	return buf[:k], nil
}

func svgSize(f *model.File, head []byte) {
	dec := xml.NewDecoder(bytes.NewReader(head))
	dec.Strict = false
	for {
		tok, err := dec.Token()
		if err != nil {
			return
		}
		if se, ok := tok.(xml.StartElement); ok && se.Name.Local == "svg" {
			for _, a := range se.Attr {
				switch a.Name.Local {
				case "width", "height", "viewBox":
					f.SetDetail(strings.ToLower(a.Name.Local), a.Value)
				}
			}
			return
		}
	}
}

// ispeSize finds the image spatial extents box of HEIF and AVIF files.
func ispeSize(b []byte) (int, int, bool) {
	i := bytes.Index(b, []byte("ispe"))
	if i < 0 || i+16 > len(b) {
		return 0, 0, false
	}
	w := binary.BigEndian.Uint32(b[i+8 : i+12])
	h := binary.BigEndian.Uint32(b[i+12 : i+16])
	return int(w), int(h), w > 0 && h > 0
}

// jpegExif returns the TIFF block of a JPEG's EXIF segment, if any.
func jpegExif(path string) []byte {
	fh, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer fh.Close()
	var hdr [4]byte
	if _, err := io.ReadFull(fh, hdr[:2]); err != nil {
		return nil
	}
	for i := 0; i < 64; i++ {
		if _, err := io.ReadFull(fh, hdr[:4]); err != nil || hdr[0] != 0xff {
			return nil
		}
		marker := hdr[1]
		size := int(binary.BigEndian.Uint16(hdr[2:4])) - 2
		if size < 0 || marker == 0xda || marker == 0xd9 {
			return nil
		}
		seg := make([]byte, size)
		if _, err := io.ReadFull(fh, seg); err != nil {
			return nil
		}
		if marker == 0xe1 && bytes.HasPrefix(seg, []byte("Exif\x00\x00")) {
			return seg[6:]
		}
	}
	return nil
}

type exifInfo struct {
	make, model, taken string
	gps                bool
}

func ifdHasTag(b []byte, bo binary.ByteOrder, off uint32, want uint16) bool {
	if int(off)+2 > len(b) {
		return false
	}
	n := int(bo.Uint16(b[off:]))
	for i := 0; i < n; i++ {
		e := int(off) + 2 + i*12
		if e+12 > len(b) {
			return false
		}
		if bo.Uint16(b[e:]) == want {
			return true
		}
	}
	return false
}

// parseExif reads the camera make and model, the time taken and whether GPS
// data is present from a TIFF/EXIF block.
func parseExif(b []byte) exifInfo {
	var ex exifInfo
	if len(b) < 8 {
		return ex
	}
	var bo binary.ByteOrder
	switch string(b[:2]) {
	case "II":
		bo = binary.LittleEndian
	case "MM":
		bo = binary.BigEndian
	default:
		return ex
	}
	str := func(off, n uint32) string {
		if n <= 4 || int(off)+int(n) > len(b) {
			return ""
		}
		return strings.TrimRight(strings.TrimSpace(string(b[off:off+n])), "\x00")
	}
	var walk func(off uint32, depth int)
	walk = func(off uint32, depth int) {
		if depth > 3 || int(off)+2 > len(b) {
			return
		}
		n := int(bo.Uint16(b[off:]))
		for i := 0; i < n; i++ {
			e := int(off) + 2 + i*12
			if e+12 > len(b) {
				return
			}
			tag := bo.Uint16(b[e:])
			count := bo.Uint32(b[e+4:])
			val := bo.Uint32(b[e+8:])
			switch tag {
			case 0x010f:
				ex.make = str(val, count)
			case 0x0110:
				ex.model = str(val, count)
			case 0x9003:
				ex.taken = str(val, count)
			case 0x8825:
				ex.gps = ifdHasTag(b, bo, val, 0x0002) // GPS latitude present
			case 0x8769:
				walk(val, depth+1)
			}
		}
	}
	walk(bo.Uint32(b[4:]), 0)
	return ex
}
