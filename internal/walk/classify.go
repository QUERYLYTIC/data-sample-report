package walk

import (
	"bytes"
	"path"
	"strings"

	"github.com/QUERYLYTIC/data-sample-report/internal/model"
)

var codeExt = map[string]string{
	".go": "Go", ".py": "Python", ".pyw": "Python", ".pyi": "Python", ".ipynb": "Jupyter Notebook",
	".js": "JavaScript", ".mjs": "JavaScript", ".cjs": "JavaScript", ".jsx": "JavaScript",
	".ts": "TypeScript", ".mts": "TypeScript", ".cts": "TypeScript", ".tsx": "TypeScript",
	".java": "Java", ".kt": "Kotlin", ".kts": "Kotlin", ".scala": "Scala", ".sc": "Scala",
	".groovy": "Groovy", ".gradle": "Gradle", ".c": "C", ".h": "C/C++ Header", ".cc": "C++",
	".cpp": "C++", ".cxx": "C++", ".c++": "C++", ".hpp": "C++", ".hh": "C++", ".hxx": "C++", ".inl": "C++",
	".cs": "C#", ".csx": "C#", ".fs": "F#", ".fsx": "F#", ".vb": "Visual Basic", ".bas": "Visual Basic",
	".swift": "Swift", ".m": "Objective-C", ".mm": "Objective-C++", ".rs": "Rust", ".rb": "Ruby",
	".erb": "ERB", ".rake": "Ruby", ".gemspec": "Ruby", ".php": "PHP", ".phtml": "PHP", ".pl": "Perl", ".pm": "Perl",
	".lua": "Lua", ".r": "R", ".rmd": "R Markdown", ".jl": "Julia", ".dart": "Dart", ".ex": "Elixir",
	".exs": "Elixir", ".heex": "Elixir", ".erl": "Erlang", ".hrl": "Erlang", ".hs": "Haskell", ".lhs": "Haskell",
	".clj": "Clojure", ".cljs": "Clojure", ".cljc": "Clojure", ".edn": "Clojure", ".ml": "OCaml", ".mli": "OCaml",
	".elm": "Elm", ".zig": "Zig", ".nim": "Nim", ".v": "Verilog", ".sv": "SystemVerilog", ".svh": "SystemVerilog",
	".vhd": "VHDL", ".vhdl": "VHDL", ".sol": "Solidity", ".move": "Move", ".cairo": "Cairo",
	".sh": "Shell", ".bash": "Shell", ".zsh": "Shell", ".fish": "Shell", ".ksh": "Shell",
	".ps1": "PowerShell", ".psm1": "PowerShell", ".psd1": "PowerShell", ".bat": "Batch", ".cmd": "Batch",
	".sql": "SQL", ".psql": "SQL", ".plsql": "PL/SQL", ".pls": "PL/SQL", ".pck": "PL/SQL",
	".html": "HTML", ".htm": "HTML", ".xhtml": "HTML", ".css": "CSS", ".scss": "SCSS", ".sass": "Sass", ".less": "Less",
	".styl": "Stylus", ".vue": "Vue", ".svelte": "Svelte", ".astro": "Astro",
	".json": "JSON", ".jsonc": "JSON", ".json5": "JSON", ".yaml": "YAML", ".yml": "YAML", ".toml": "TOML",
	".xml": "XML", ".xsd": "XML", ".wsdl": "XML", ".plist": "XML", ".xaml": "XAML", ".xsl": "XSLT", ".xslt": "XSLT",
	".ini": "INI", ".cfg": "INI", ".conf": "Config", ".properties": "Properties", ".env.example": "Config",
	".graphql": "GraphQL", ".gql": "GraphQL", ".proto": "Protocol Buffers", ".thrift": "Thrift",
	".tf": "Terraform", ".tfvars": "Terraform", ".hcl": "HCL", ".nix": "Nix", ".bicep": "Bicep",
	".cob": "COBOL", ".cbl": "COBOL", ".cobol": "COBOL", ".cpy": "COBOL Copybook", ".jcl": "JCL",
	".rpg": "RPG", ".rpgle": "RPG", ".sqlrpgle": "RPG", ".rpglec": "RPG", ".clle": "CL", ".clp": "CL",
	".dspf": "DDS", ".prtf": "DDS", ".pf": "DDS", ".lf": "DDS", ".abap": "ABAP", ".nat": "Natural",
	".f": "Fortran", ".for": "Fortran", ".f77": "Fortran", ".f90": "Fortran", ".f95": "Fortran", ".f03": "Fortran", ".f08": "Fortran",
	".pas": "Pascal", ".dpr": "Pascal", ".lpr": "Pascal", ".ada": "Ada", ".adb": "Ada", ".ads": "Ada",
	".asm": "Assembly", ".s": "Assembly", ".nasm": "Assembly", ".cu": "CUDA", ".cuh": "CUDA",
	".cl": "OpenCL", ".glsl": "GLSL", ".vert": "GLSL", ".frag": "GLSL", ".hlsl": "HLSL", ".wgsl": "WGSL",
	".metal": "Metal", ".shader": "ShaderLab", ".gd": "GDScript", ".cmake": "CMake", ".mk": "Makefile",
	".mak": "Makefile", ".dockerfile": "Dockerfile", ".twig": "Twig", ".hbs": "Handlebars", ".mustache": "Mustache",
	".ejs": "EJS", ".pug": "Pug", ".jade": "Pug", ".jinja": "Jinja", ".jinja2": "Jinja", ".j2": "Jinja",
	".liquid": "Liquid", ".njk": "Nunjucks", ".tpl": "Template", ".vim": "Vim Script", ".el": "Emacs Lisp",
	".lisp": "Lisp", ".lsp": "Lisp", ".scm": "Scheme", ".rkt": "Racket", ".tcl": "Tcl", ".awk": "Awk",
	".coffee": "CoffeeScript", ".purs": "PureScript", ".re": "Reason", ".res": "ReScript", ".mdx": "MDX",
	".apex": "Apex", ".cls": "Apex", ".trigger": "Apex", ".mq4": "MQL", ".mq5": "MQL", ".pine": "Pine Script",
	".prisma": "Prisma", ".bzl": "Starlark", ".star": "Starlark", ".cmakein": "CMake", ".ino": "Arduino",
	".vba": "VBA", ".vbs": "VBScript", ".au3": "AutoIt", ".ahk": "AutoHotkey", ".hx": "Haxe", ".cr": "Crystal",
	".d": "D", ".odin": "Odin", ".v.py": "Python", ".ets": "ArkTS", ".gleam": "Gleam", ".mojo": "Mojo",
}

var codeNames = map[string]string{
	"dockerfile": "Dockerfile", "containerfile": "Dockerfile", "makefile": "Makefile", "gnumakefile": "Makefile",
	"cmakelists.txt": "CMake", "jenkinsfile": "Groovy", "gemfile": "Ruby", "rakefile": "Ruby", "podfile": "Ruby",
	"vagrantfile": "Ruby", "guardfile": "Ruby", "fastfile": "Ruby", "appfile": "Ruby", "brewfile": "Ruby",
	"build": "Starlark", "build.bazel": "Starlark", "workspace": "Starlark", "procfile": "Procfile",
	"go.mod": "Go Module", "go.work": "Go Module", "pipfile": "TOML", "requirements.txt": "Requirements",
	".gitignore": "Ignore list", ".dockerignore": "Ignore list", ".npmignore": "Ignore list",
	".gitattributes": "Config", ".editorconfig": "Config", ".prettierrc": "Config", ".eslintrc": "Config",
	".babelrc": "Config", ".gitmodules": "Config", ".htaccess": "Config", "nginx.conf": "Config",
	".bashrc": "Shell", ".zshrc": "Shell", ".profile": "Shell", "justfile": "Just", "taskfile": "Task",
	"cargo.toml": "TOML", "pyproject.toml": "TOML", "setup.cfg": "INI", "tox.ini": "INI",
}

var textExt = map[string]string{
	".txt": "Plain text", ".text": "Plain text", ".md": "Markdown", ".markdown": "Markdown", ".rst": "reStructuredText",
	".adoc": "AsciiDoc", ".asciidoc": "AsciiDoc", ".tex": "TeX", ".latex": "TeX", ".bib": "BibTeX", ".log": "Log",
	".srt": "Subtitles", ".vtt": "Subtitles", ".sub": "Subtitles", ".ass": "Subtitles", ".org": "Org", ".textile": "Textile",
	".nfo": "Plain text", ".eml": "Email", ".mbox": "Email", ".ics": "Calendar", ".vcf": "vCard", ".po": "Translations",
	".pot": "Translations", ".strings": "Translations", ".xliff": "Translations", ".xlf": "Translations", ".diff": "Diff",
	".patch": "Diff", ".me": "Plain text", ".wiki": "Wiki", ".mediawiki": "Wiki", ".fountain": "Screenplay",
}

var textNames = map[string]string{
	"readme": "Plain text", "license": "License", "licence": "License", "copying": "License", "notice": "License",
	"authors": "Plain text", "contributors": "Plain text", "changelog": "Plain text", "changes": "Plain text",
	"todo": "Plain text", "install": "Plain text", "news": "Plain text", "history": "Plain text",
}

var documentExt = map[string]string{
	".pdf": "PDF", ".docx": "DOCX", ".docm": "DOCX", ".dotx": "DOCX", ".doc": "DOC", ".pptx": "PPTX", ".ppt": "PPT",
	".odt": "ODT", ".odp": "ODP", ".rtf": "RTF", ".epub": "EPUB", ".pages": "Pages", ".key": "Keynote",
	".xps": "XPS", ".djvu": "DjVu", ".mobi": "MOBI", ".azw3": "AZW3", ".wpd": "WordPerfect", ".hwp": "HWP",
}

var tableExt = map[string]string{
	".csv": "CSV", ".tsv": "TSV", ".tab": "TSV", ".psv": "CSV", ".jsonl": "JSONL", ".ndjson": "JSONL", ".jsonlines": "JSONL",
	".xlsx": "XLSX", ".xlsm": "XLSX", ".xltx": "XLSX", ".xls": "XLS", ".ods": "ODS", ".numbers": "Numbers",
	".parquet": "Parquet", ".pq": "Parquet", ".sqlite": "SQLite", ".sqlite3": "SQLite", ".db3": "SQLite",
	".avro": "Avro", ".orc": "ORC", ".feather": "Feather", ".arrow": "Arrow", ".dta": "Stata", ".sav": "SPSS",
	".sas7bdat": "SAS", ".rds": "RDS", ".rdata": "RData", ".h5": "HDF5", ".hdf5": "HDF5", ".mdb": "Access", ".accdb": "Access",
	".dbf": "dBase",
}

var imageExt = map[string]string{
	".png": "PNG", ".jpg": "JPEG", ".jpeg": "JPEG", ".jpe": "JPEG", ".gif": "GIF", ".webp": "WebP", ".bmp": "BMP",
	".tif": "TIFF", ".tiff": "TIFF", ".heic": "HEIC", ".heif": "HEIF", ".avif": "AVIF", ".svg": "SVG", ".ico": "ICO",
	".icns": "ICNS", ".psd": "PSD", ".xcf": "XCF", ".raw": "RAW", ".cr2": "RAW", ".cr3": "RAW", ".nef": "RAW", ".arw": "RAW",
	".dng": "RAW", ".orf": "RAW", ".rw2": "RAW", ".raf": "RAW", ".exr": "EXR", ".hdr": "HDR", ".tga": "TGA", ".dds": "DDS",
	".jxl": "JPEG XL", ".jp2": "JPEG 2000", ".ai": "Illustrator", ".eps": "EPS", ".sketch": "Sketch", ".fig": "Figma",
	".xd": "Adobe XD", ".kra": "Krita", ".pcx": "PCX", ".ppm": "PPM", ".pgm": "PGM", ".pbm": "PBM", ".dcm": "DICOM",
}

var audioExt = map[string]string{
	".wav": "WAV", ".wave": "WAV", ".mp3": "MP3", ".flac": "FLAC", ".ogg": "Ogg", ".oga": "Ogg", ".opus": "Opus",
	".m4a": "M4A", ".m4b": "M4A", ".aac": "AAC", ".wma": "WMA", ".aif": "AIFF", ".aiff": "AIFF", ".aifc": "AIFF",
	".mid": "MIDI", ".midi": "MIDI", ".amr": "AMR", ".ape": "APE", ".alac": "ALAC", ".caf": "CAF", ".au": "AU",
	".wv": "WavPack", ".dsf": "DSD", ".spx": "Speex", ".ra": "RealAudio",
}

var videoExt = map[string]string{
	".mp4": "MP4", ".m4v": "MP4", ".mov": "MOV", ".qt": "MOV", ".mkv": "MKV", ".webm": "WebM", ".avi": "AVI",
	".wmv": "WMV", ".asf": "WMV", ".flv": "FLV", ".f4v": "FLV", ".mpg": "MPEG", ".mpeg": "MPEG", ".m2v": "MPEG",
	".3gp": "3GP", ".3g2": "3GP", ".mts": "MPEG-TS", ".m2ts": "MPEG-TS", ".ogv": "Ogg video", ".vob": "VOB",
	".mxf": "MXF", ".rm": "RealMedia", ".rmvb": "RealMedia", ".dv": "DV", ".y4m": "Y4M", ".h264": "H.264", ".h265": "H.265",
}

var cadExt = map[string]string{
	".dwg": "DWG", ".dxf": "DXF", ".dwf": "DWF", ".dwfx": "DWF", ".dgn": "DGN", ".ifc": "IFC", ".ifczip": "IFC",
	".ifcxml": "IFC", ".step": "STEP", ".stp": "STEP", ".p21": "STEP", ".iges": "IGES", ".igs": "IGES", ".stl": "STL",
	".rvt": "Revit", ".rfa": "Revit", ".rte": "Revit", ".rft": "Revit", ".skp": "SketchUp", ".3dm": "Rhino",
	".fbx": "FBX", ".dae": "COLLADA", ".3ds": "3DS", ".blend": "Blender", ".max": "3ds Max", ".sat": "ACIS",
	".sab": "ACIS", ".x_t": "Parasolid", ".x_b": "Parasolid", ".sldprt": "SolidWorks", ".sldasm": "SolidWorks",
	".slddrw": "SolidWorks", ".ipt": "Inventor", ".iam": "Inventor", ".idw": "Inventor", ".catpart": "CATIA",
	".catproduct": "CATIA", ".catdrawing": "CATIA", ".prt": "NX/Creo", ".asm.1": "Creo", ".f3d": "Fusion 360",
	".gltf": "glTF", ".glb": "glTF", ".ply": "PLY", ".usd": "USD", ".usda": "USD", ".usdc": "USD", ".usdz": "USD",
	".pln": "ArchiCAD", ".pla": "ArchiCAD", ".tpl.pln": "ArchiCAD", ".nwd": "Navisworks", ".nwc": "Navisworks",
	".nwf": "Navisworks", ".vwx": "Vectorworks", ".3mf": "3MF", ".amf": "AMF", ".gcode": "G-code", ".nc": "G-code",
	".brd": "PCB", ".kicad_pcb": "KiCad", ".kicad_sch": "KiCad", ".sch": "Schematic", ".gbr": "Gerber",
	".e57": "Point cloud", ".las": "Point cloud", ".laz": "Point cloud", ".pts": "Point cloud", ".xyz": "Point cloud",
	".rcp": "Point cloud", ".shp": "GIS", ".kml": "GIS", ".kmz": "GIS", ".geojson": "GIS", ".gpkg": "GIS",
}

// Compiled and packaged build products. These are excluded from the sample.
var buildExt = map[string]bool{
	".exe": true, ".dll": true, ".so": true, ".dylib": true, ".a": true, ".lib": true, ".o": true, ".ko": true,
	".class": true, ".pyc": true, ".pyo": true, ".pdb": true, ".ilk": true, ".apk": true, ".aab": true, ".ipa": true,
	".dmg": true, ".msi": true, ".deb": true, ".rpm": true, ".nupkg": true, ".whl": true, ".egg": true, ".war": true,
	".ear": true, ".jar": true, ".aar": true, ".dex": true, ".elf": true, ".bin": true, ".pak": true, ".beam": true,
	".wasm": true, ".map": true, ".tsbuildinfo": true, ".suo": true,
}

var archiveExt = map[string]string{
	".zip": "Archive", ".tar": "Archive", ".gz": "Archive", ".tgz": "Archive", ".bz2": "Archive", ".xz": "Archive",
	".7z": "Archive", ".rar": "Archive", ".zst": "Archive", ".lz4": "Archive", ".cab": "Archive", ".iso": "Disk image",
	".img": "Disk image", ".vmdk": "Disk image", ".ttf": "Font", ".otf": "Font", ".woff": "Font", ".woff2": "Font",
	".eot": "Font", ".pkl": "Model weights", ".pt": "Model weights", ".pth": "Model weights", ".onnx": "Model weights",
	".safetensors": "Model weights", ".ckpt": "Model weights", ".gguf": "Model weights", ".npy": "Array", ".npz": "Array",
}

// ext returns the lower-case extension, keeping a few double extensions.
func ext(name string) string {
	lower := strings.ToLower(name)
	for _, double := range []string{".tpl.pln", ".asm.1", ".env.example", ".blade.php"} {
		if strings.HasSuffix(lower, double) {
			return double
		}
	}
	return path.Ext(lower)
}

// Classify decides a file's type and subtype from its name and first bytes.
func Classify(rel string, head []byte) (model.Type, string) {
	base := path.Base(rel)
	lower := strings.ToLower(base)
	e := ext(base)

	// Content-specific checks first, where the extension is ambiguous.
	switch e {
	case ".obj":
		if looksText(head) {
			return model.CAD, "OBJ"
		}
		return model.Other, "Object file"
	case ".json":
		if isJSONArrayOfObjects(head) {
			return model.Table, "JSON array"
		}
	case ".db":
		if bytes.HasPrefix(head, []byte("SQLite format 3\x00")) {
			return model.Table, "SQLite"
		}
	case ".ts":
		if len(head) > 188 && head[0] == 0x47 && head[188] == 0x47 {
			return model.Video, "MPEG-TS"
		}
	case ".m":
		if bytes.Contains(head, []byte("function ")) && !bytes.Contains(head, []byte("@interface")) && !bytes.Contains(head, []byte("#import")) {
			return model.Code, "MATLAB"
		}
	}

	if l, ok := codeNames[lower]; ok {
		return model.Code, l
	}
	if strings.HasPrefix(lower, "dockerfile.") || strings.HasSuffix(lower, ".dockerfile") {
		return model.Code, "Dockerfile"
	}
	if l, ok := textNames[strings.TrimSuffix(lower, path.Ext(lower))]; ok && (e == "" || e == ".txt" || e == ".md") {
		if e == ".md" {
			return model.Text, "Markdown"
		}
		return model.Text, l
	}
	if l, ok := codeExt[e]; ok {
		return model.Code, l
	}
	if l, ok := textExt[e]; ok {
		return model.Text, l
	}
	if l, ok := documentExt[e]; ok {
		return model.Document, l
	}
	if l, ok := tableExt[e]; ok {
		return model.Table, l
	}
	if l, ok := imageExt[e]; ok {
		return model.Image, l
	}
	if l, ok := audioExt[e]; ok {
		return model.Audio, l
	}
	if l, ok := videoExt[e]; ok {
		return model.Video, l
	}
	if l, ok := cadExt[e]; ok {
		return model.CAD, l
	}
	if l, ok := archiveExt[e]; ok {
		return model.Other, l
	}
	if buildExt[e] {
		return model.Other, "Build output"
	}

	// No known extension: look at the content.
	if t, s, ok := sniff(head); ok {
		return t, s
	}
	if lang := shebang(head); lang != "" {
		return model.Code, lang
	}
	if looksText(head) {
		return model.Text, "Plain text"
	}
	if e != "" {
		return model.Other, strings.TrimPrefix(e, ".")
	}
	return model.Other, "Binary"
}

func sniff(h []byte) (model.Type, string, bool) {
	has := func(p string) bool { return bytes.HasPrefix(h, []byte(p)) }
	switch {
	case has("\x89PNG\r\n\x1a\n"):
		return model.Image, "PNG", true
	case has("\xff\xd8\xff"):
		return model.Image, "JPEG", true
	case has("GIF87a"), has("GIF89a"):
		return model.Image, "GIF", true
	case has("%PDF-"):
		return model.Document, "PDF", true
	case has("SQLite format 3\x00"):
		return model.Table, "SQLite", true
	case has("PAR1"):
		return model.Table, "Parquet", true
	case has("fLaC"):
		return model.Audio, "FLAC", true
	case has("ID3"):
		return model.Audio, "MP3", true
	case has("OggS"):
		return model.Audio, "Ogg", true
	case has("\x1a\x45\xdf\xa3"):
		return model.Video, "MKV", true
	case has("AC10"):
		return model.CAD, "DWG", true
	case has("ISO-10303-21"):
		return model.CAD, "STEP", true
	case len(h) >= 12 && has("RIFF") && string(h[8:12]) == "WAVE":
		return model.Audio, "WAV", true
	case len(h) >= 12 && has("RIFF") && string(h[8:12]) == "AVI ":
		return model.Video, "AVI", true
	case len(h) >= 12 && has("RIFF") && string(h[8:12]) == "WEBP":
		return model.Image, "WebP", true
	case len(h) >= 12 && string(h[4:8]) == "ftyp":
		brand := string(h[8:12])
		switch {
		case strings.HasPrefix(brand, "M4A"):
			return model.Audio, "M4A", true
		case strings.HasPrefix(brand, "heic"), strings.HasPrefix(brand, "mif1"):
			return model.Image, "HEIC", true
		case strings.HasPrefix(brand, "qt"):
			return model.Video, "MOV", true
		}
		return model.Video, "MP4", true
	case has("\x7fELF"), has("MZ"), has("\xca\xfe\xba\xbe"), has("\xcf\xfa\xed\xfe"), has("\xce\xfa\xed\xfe"):
		return model.Other, "Build output", true
	case has("PK\x03\x04"):
		return model.Other, "Archive", true
	}
	return "", "", false
}

func shebang(h []byte) string {
	if !bytes.HasPrefix(h, []byte("#!")) {
		return ""
	}
	line := string(h)
	if i := strings.IndexByte(line, '\n'); i >= 0 {
		line = line[:i]
	}
	for _, p := range []struct{ k, l string }{
		{"python", "Python"}, {"node", "JavaScript"}, {"deno", "TypeScript"}, {"bun", "JavaScript"},
		{"ruby", "Ruby"}, {"perl", "Perl"}, {"php", "PHP"}, {"bash", "Shell"}, {"zsh", "Shell"},
		{"/sh", "Shell"}, {"env sh", "Shell"}, {"lua", "Lua"}, {"Rscript", "R"}, {"pwsh", "PowerShell"},
	} {
		if strings.Contains(line, p.k) {
			return p.l
		}
	}
	return "Shell"
}

// looksText reports whether the bytes look like text: no NUL bytes and few
// control characters.
func looksText(h []byte) bool {
	if len(h) == 0 {
		return true
	}
	if bytes.HasPrefix(h, []byte{0xff, 0xfe}) || bytes.HasPrefix(h, []byte{0xfe, 0xff}) {
		return true // UTF-16 with a byte order mark
	}
	ctrl := 0
	for _, b := range h {
		if b == 0 {
			return false
		}
		if b < 32 && b != '\n' && b != '\r' && b != '\t' && b != '\f' && b != 0x1b {
			ctrl++
		}
	}
	return ctrl*100 < len(h)
}

// LooksText is exported for the analysers.
func LooksText(h []byte) bool { return looksText(h) }

func isJSONArrayOfObjects(h []byte) bool {
	t := bytes.TrimLeft(h, " \t\r\n\xef\xbb\xbf")
	if len(t) == 0 || t[0] != '[' {
		return false
	}
	t = bytes.TrimLeft(t[1:], " \t\r\n")
	return len(t) > 0 && t[0] == '{'
}
