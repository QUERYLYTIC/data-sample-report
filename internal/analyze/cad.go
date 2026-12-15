package analyze

import (
	"archive/zip"
	"bufio"
	"bytes"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"io"
	"os"
	"regexp"
	"sort"
	"strings"
	"unicode/utf16"

	"github.com/richardlehane/mscfb"

	"github.com/QUERYLYTIC/data-sample-report/internal/model"
)

// AutoCAD file version codes (DWG header and DXF $ACADVER).
var acadVersions = map[string]string{
	"AC1009": "R11/R12", "AC1012": "R13", "AC1014": "R14", "AC1015": "2000", "AC1018": "2004",
	"AC1021": "2007", "AC1024": "2010", "AC1027": "2013", "AC1032": "2018", "AC1035": "2025",
}

func analyzeCAD(f *model.File) error {
	asFiles(f) // CAD files are always sampled whole
	switch f.Subtype {
	case "DWG":
		head, err := readHead(f.Abs, 6)
		if err != nil {
			return err
		}
		f.SetDetail("version_code", string(head))
		if v, ok := acadVersions[string(head)]; ok {
			f.SetDetail("autocad_version", v)
		}
	case "DXF":
		return dxfInfo(f)
	case "IFC", "STEP":
		return stepInfo(f)
	case "STL":
		return stlInfo(f)
	case "OBJ":
		return objInfo(f)
	case "PLY":
		head, _ := readHead(f.Abs, 4096)
		for _, m := range regexp.MustCompile(`element (vertex|face) (\d+)`).FindAllSubmatch(head, -1) {
			f.SetDetail(string(m[1])+"_count", atoi(string(m[2])))
		}
	case "glTF":
		return gltfInfo(f)
	case "Revit":
		return revitInfo(f)
	case "SketchUp":
		head, _ := readHead(f.Abs, 256)
		if m := regexp.MustCompile(`\{([\d.]+)\}`).FindSubmatch([]byte(utf16ToString(head))); m != nil {
			f.SetDetail("sketchup_version", string(m[1]))
		}
	case "Rhino":
		head, _ := readHead(f.Abs, 40)
		if bytes.HasPrefix(head, []byte("3D Geometry File Format ")) && len(head) >= 32 {
			f.SetDetail("rhino_file_version", strings.TrimSpace(string(head[24:32])))
		}
	case "FBX":
		head, _ := readHead(f.Abs, 64)
		if bytes.HasPrefix(head, []byte("Kaydara FBX Binary")) && len(head) >= 27 {
			f.SetDetail("fbx_version", int(binary.LittleEndian.Uint32(head[23:27])))
		} else if m := regexp.MustCompile(`FBX (\d+\.\d+)`).FindSubmatch(head); m != nil {
			f.SetDetail("fbx_version", string(m[1]))
		}
	case "DGN":
		head, _ := readHead(f.Abs, 8)
		if bytes.HasPrefix(head, []byte{0xd0, 0xcf, 0x11, 0xe0}) {
			f.SetDetail("dgn_version", "V8")
		} else {
			f.SetDetail("dgn_version", "V7")
		}
	case "GIS":
		if strings.HasSuffix(strings.ToLower(f.Path), ".geojson") {
			return geojsonInfo(f)
		}
	}
	return nil
}

func atoi(s string) int {
	n := 0
	for _, c := range s {
		if c < '0' || c > '9' {
			break
		}
		n = n*10 + int(c-'0')
	}
	return n
}

func topCounts(m map[string]int, n int) map[string]int {
	type kv struct {
		k string
		v int
	}
	list := make([]kv, 0, len(m))
	for k, v := range m {
		list = append(list, kv{k, v})
	}
	sort.Slice(list, func(i, j int) bool {
		if list[i].v != list[j].v {
			return list[i].v > list[j].v
		}
		return list[i].k < list[j].k
	})
	out := map[string]int{}
	for i := 0; i < len(list) && i < n; i++ {
		out[list[i].k] = list[i].v
	}
	return out
}

// dxfInfo reads the group code/value pairs of an ASCII DXF file.
func dxfInfo(f *model.File) error {
	head, _ := readHead(f.Abs, 32)
	if bytes.HasPrefix(head, []byte("AutoCAD Binary DXF")) {
		f.SetDetail("binary_dxf", true)
		return nil
	}
	r, _, err := openText(f.Abs)
	if err != nil {
		return err
	}
	defer r.Close()
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 1<<20), 64<<20)
	var code, section, table string
	nextIsVersion := false
	layers := map[string]bool{}
	entities := map[string]int{}
	total := 0
	even := true
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if even {
			code = line
			even = false
			continue
		}
		even = true
		val := line
		switch {
		case code == "9" && val == "$ACADVER":
			nextIsVersion = true
		case code == "1" && nextIsVersion:
			f.SetDetail("version_code", val)
			if v, ok := acadVersions[val]; ok {
				f.SetDetail("autocad_version", v)
			}
			nextIsVersion = false
		case code == "0" && val == "SECTION":
			section = ""
		case code == "2" && section == "":
			section = val
		case code == "0" && val == "ENDSEC":
			section = "-"
		case code == "0" && val == "TABLE":
			table = ""
		case code == "2" && section == "TABLES" && table == "":
			table = val
		case code == "2" && section == "TABLES" && table == "LAYER":
			layers[val] = true
		case code == "0" && section == "ENTITIES":
			if val != "ENDSEC" && val != "SEQEND" && val != "VERTEX" && val != "ATTRIB" {
				entities[val]++
				total++
			}
		}
	}
	delete(layers, "LAYER")
	f.SetDetail("layers", len(layers))
	f.SetDetail("entities", total)
	if len(entities) > 0 {
		f.SetDetail("entity_types", topCounts(entities, 12))
	}
	return sc.Err()
}

var (
	stepSchema = regexp.MustCompile(`FILE_SCHEMA\s*\(\s*\(\s*'([^']+)'`)
	stepEntity = regexp.MustCompile(`^#\d+\s*=\s*([A-Z0-9_]+)\s*\(`)
	stepApp    = regexp.MustCompile(`FILE_NAME\s*\((?:[^,]*,){5}\s*'([^']*)'`)
)

// stepInfo reads the header and entity counts of IFC and STEP files.
func stepInfo(f *model.File) error {
	var r io.Reader
	low := strings.ToLower(f.Path)
	if strings.HasSuffix(low, ".ifczip") {
		z, err := zip.OpenReader(f.Abs)
		if err != nil {
			return err
		}
		defer z.Close()
		for _, zf := range z.File {
			if strings.HasSuffix(strings.ToLower(zf.Name), ".ifc") {
				rc, err := zf.Open()
				if err != nil {
					return err
				}
				defer rc.Close()
				r = rc
				break
			}
		}
		if r == nil {
			return nil
		}
	} else if strings.HasSuffix(low, ".ifcxml") {
		head, _ := readHead(f.Abs, 4096)
		if m := regexp.MustCompile(`IFC[0-9X_A-Z]+`).Find(head); m != nil {
			f.SetDetail("schema", string(m))
		}
		return nil
	} else {
		fh, err := os.Open(f.Abs)
		if err != nil {
			return err
		}
		defer fh.Close()
		r = fh
	}
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 1<<20), 64<<20)
	counts := map[string]int{}
	total := 0
	inHeader := true
	var header strings.Builder
	for sc.Scan() {
		line := sc.Bytes()
		if inHeader {
			header.Write(line)
			if bytes.HasPrefix(bytes.TrimSpace(line), []byte("DATA;")) {
				inHeader = false
			}
			continue
		}
		if m := stepEntity.FindSubmatch(line); m != nil {
			counts[string(m[1])]++
			total++
		}
	}
	h := header.String()
	if m := stepSchema.FindStringSubmatch(h); m != nil {
		f.SetDetail("schema", m[1])
	}
	if m := stepApp.FindStringSubmatch(h); m != nil && m[1] != "" {
		f.SetDetail("authoring_application", m[1])
	}
	f.SetDetail("entities", total)
	if len(counts) > 0 {
		f.SetDetail("entity_types", topCounts(counts, 15))
	}
	if f.Subtype == "IFC" {
		for _, k := range []string{"IFCBUILDINGSTOREY", "IFCSPACE", "IFCWALL", "IFCWALLSTANDARDCASE", "IFCDOOR", "IFCWINDOW", "IFCSLAB"} {
			if counts[k] > 0 {
				f.SetDetail(strings.ToLower(strings.TrimPrefix(k, "IFC")), counts[k])
			}
		}
	}
	return sc.Err()
}

func stlInfo(f *model.File) error {
	head, err := readHead(f.Abs, 84)
	if err != nil {
		return err
	}
	if len(head) == 84 {
		n := binary.LittleEndian.Uint32(head[80:])
		if int64(84)+int64(n)*50 == f.Size {
			f.SetDetail("format", "binary")
			f.SetDetail("triangles", int(n))
			return nil
		}
	}
	r, _, err := openText(f.Abs)
	if err != nil {
		return err
	}
	defer r.Close()
	facets := 0
	eachLine(r, func(line []byte) {
		if bytes.HasPrefix(bytes.TrimSpace(line), []byte("facet")) {
			facets++
		}
	})
	f.SetDetail("format", "ascii")
	f.SetDetail("triangles", facets)
	return nil
}

func objInfo(f *model.File) error {
	r, _, err := openText(f.Abs)
	if err != nil {
		return err
	}
	defer r.Close()
	c := map[string]int{}
	eachLine(r, func(line []byte) {
		t := bytes.TrimSpace(line)
		if i := bytes.IndexByte(t, ' '); i > 0 {
			switch k := string(t[:i]); k {
			case "v", "vt", "vn", "f", "o", "g", "usemtl":
				c[k]++
			}
		}
	})
	f.SetDetail("vertices", c["v"])
	f.SetDetail("faces", c["f"])
	f.SetDetail("texture_coords", c["vt"])
	f.SetDetail("normals", c["vn"])
	f.SetDetail("objects", c["o"]+c["g"])
	f.SetDetail("materials_used", c["usemtl"])
	return nil
}

func gltfInfo(f *model.File) error {
	data, err := readLimited(f.Abs, 64<<20)
	if err != nil {
		return err
	}
	if bytes.HasPrefix(data, []byte("glTF")) && len(data) >= 20 {
		n := binary.LittleEndian.Uint32(data[12:])
		if int(20+n) <= len(data) {
			data = data[20 : 20+n]
		}
	}
	var g map[string]json.RawMessage
	if err := json.Unmarshal(data, &g); err != nil {
		return err
	}
	for _, k := range []string{"meshes", "nodes", "materials", "textures", "animations", "scenes"} {
		var list []any
		if json.Unmarshal(g[k], &list) == nil && len(list) > 0 {
			f.SetDetail(k, len(list))
		}
	}
	return nil
}

func geojsonInfo(f *model.File) error {
	data, err := readLimited(f.Abs, 64<<20)
	if err != nil {
		return err
	}
	var g struct {
		Type     string `json:"type"`
		Features []struct {
			Geometry struct {
				Type string `json:"type"`
			} `json:"geometry"`
		} `json:"features"`
	}
	if json.Unmarshal(data, &g) != nil {
		return nil
	}
	types := map[string]int{}
	for _, ft := range g.Features {
		types[ft.Geometry.Type]++
	}
	f.SetDetail("features", len(g.Features))
	if len(types) > 0 {
		f.SetDetail("geometry_types", types)
	}
	return nil
}

var revitVersion = regexp.MustCompile(`(?:Autodesk Revit|Format:)\s*(\d{4})`)

// revitInfo reads the Revit version from the BasicFileInfo stream of the
// OLE container.
func revitInfo(f *model.File) error {
	fh, err := os.Open(f.Abs)
	if err != nil {
		return err
	}
	defer fh.Close()
	doc, err := mscfb.New(fh)
	if err != nil {
		return err
	}
	for entry, err := doc.Next(); err == nil; entry, err = doc.Next() {
		if entry.Name != "BasicFileInfo" {
			continue
		}
		buf := make([]byte, min(entry.Size, 1<<20))
		n, _ := io.ReadFull(entry, buf)
		text := utf16ToString(buf[:n]) + " " + string(buf[:n])
		if m := revitVersion.FindStringSubmatch(text); m != nil {
			f.SetDetail("revit_version", m[1])
		}
		if strings.Contains(text, "Workshared") || strings.Contains(text, "Central Model Path") {
			f.SetDetail("workshared", true)
		}
		break
	}
	return nil
}

func utf16ToString(b []byte) string {
	if len(b) < 2 {
		return ""
	}
	u := make([]uint16, len(b)/2)
	for i := range u {
		u[i] = binary.LittleEndian.Uint16(b[2*i:])
	}
	return string(utf16.Decode(u))
}

func analyzeOther(f *model.File) error {
	asFiles(f)
	head, err := readHead(f.Abs, 8)
	if err != nil {
		return err
	}
	if len(head) > 0 {
		f.SetDetail("magic", hex.EncodeToString(head))
	}
	return nil
}

func readLimited(path string, limit int64) ([]byte, error) {
	fh, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer fh.Close()
	return io.ReadAll(io.LimitReader(fh, limit))
}
