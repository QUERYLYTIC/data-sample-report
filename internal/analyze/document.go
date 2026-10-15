package analyze

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/xml"
	"fmt"
	"io"
	"path"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/ledongthuc/pdf"
	pdfapi "github.com/pdfcpu/pdfcpu/pkg/api"
	pdfmodel "github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"

	"github.com/QUERYLYTIC/data-sample-report/internal/model"
	"github.com/QUERYLYTIC/data-sample-report/internal/privacy"
	"github.com/QUERYLYTIC/data-sample-report/internal/tokens"
)

func init() {
	// pdfcpu would otherwise create a settings folder in the owner's home.
	pdfmodel.ConfigPath = "disable"
}

func analyzeDocument(f *model.File) error {
	var text string
	var err error
	switch f.Subtype {
	case "PDF":
		return analyzePDF(f)
	case "DOCX":
		text, err = docxText(f)
	case "PPTX":
		text, err = pptxText(f)
	case "ODT", "ODP":
		text, err = odfText(f)
	case "EPUB":
		text, err = epubText(f)
	case "RTF":
		text, err = rtfText(f)
	default:
		asFiles(f)
		return nil
	}
	if err != nil {
		return err
	}
	setDocText(f, text)
	f.Cuttable = false // only PDFs can be cut, by page range
	return nil
}

// setDocText records tokens, words, language and secrets for extracted text.
func setDocText(f *model.File, text string) {
	f.Unit = model.Tokens
	f.Units = float64(tokens.Count(text))
	f.SetDetail("tokens", int(f.Units))
	words := countWords([]byte(text))
	f.SetDetail("words", words)
	var ls langSample
	ls.add([]byte(text))
	if s, l := ls.guess(); s != "" {
		f.SetDetail("script", s)
		if l != "" {
			f.SetDetail("language", l)
		}
	}
	for _, line := range strings.Split(text, "\n") {
		if hits := privacy.ScanLine(line); len(hits) > 0 {
			f.SecretRules = privacy.Merge(f.SecretRules, hits...)
		}
	}
	if len(f.SecretRules) > 0 {
		f.Excluded = model.ExSecret
	}
	if f.Units == 0 {
		asFiles(f)
		f.SetDetail("no_text", true)
	}
}

// PageTexts extracts the plain text of every page of a PDF.
func PageTexts(path string) ([]string, error) {
	fh, r, err := pdf.Open(path)
	if err != nil {
		return nil, err
	}
	defer fh.Close()
	n := r.NumPage()
	pages := make([]string, 0, n)
	for i := 1; i <= n; i++ {
		pages = append(pages, pageText(r, i))
	}
	return pages, nil
}

func pageText(r *pdf.Reader, i int) (s string) {
	defer func() {
		if recover() != nil {
			s = ""
		}
	}()
	p := r.Page(i)
	if p.V.IsNull() {
		return ""
	}
	s, _ = p.GetPlainText(nil)
	return s
}

func analyzePDF(f *model.File) error {
	pages, err := PageTexts(f.Abs)
	if err != nil || len(pages) == 0 {
		// Encrypted or unusual PDFs: count pages with pdfcpu if it can.
		n, cerr := pdfapi.PageCountFile(context.Background(), f.Abs)
		if cerr == nil {
			f.SetDetail("pages", n)
		}
		if err != nil {
			f.SetDetail("text_error", err.Error())
		}
		asFiles(f)
		return nil
	}
	text := strings.Join(pages, "\n")
	f.SetDetail("pages", len(pages))
	setDocText(f, text)
	if f.Unit == model.Tokens && f.Units < float64(len(pages))*5 {
		// Almost no text layer: a scanned document. Measured in files.
		asFiles(f)
		f.SetDetail("scanned", true)
		f.Subtype = "PDF (scanned)"
		return nil
	}
	f.Cuttable = f.Unit == model.Tokens && len(pages) > 1
	return nil
}

func openZip(f *model.File) (*zip.ReadCloser, error) { return zip.OpenReader(f.Abs) }

func readZipFile(zf *zip.File, limit int64) ([]byte, error) {
	rc, err := zf.Open()
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	return io.ReadAll(io.LimitReader(rc, limit))
}

// xmlText collects character data inside elements with the given local
// names, adding a line break after each element named in breaks.
func xmlText(data []byte, keep map[string]bool, breaks map[string]bool) string {
	dec := xml.NewDecoder(bytes.NewReader(data))
	dec.Strict = false
	var b strings.Builder
	depth := 0
	for {
		tok, err := dec.Token()
		if err != nil {
			break
		}
		switch t := tok.(type) {
		case xml.StartElement:
			if keep == nil || keep[t.Name.Local] {
				depth++
			}
			if t.Name.Local == "tab" {
				b.WriteByte('\t')
			}
		case xml.EndElement:
			if keep == nil || keep[t.Name.Local] {
				depth--
			}
			if breaks[t.Name.Local] {
				b.WriteByte('\n')
			}
		case xml.CharData:
			if keep == nil || depth > 0 {
				b.Write(t)
			}
		}
	}
	return b.String()
}

func docxText(f *model.File) (string, error) {
	z, err := openZip(f)
	if err != nil {
		return "", err
	}
	defer z.Close()
	var text strings.Builder
	for _, zf := range z.File {
		name := zf.Name
		if name == "word/document.xml" || strings.HasPrefix(name, "word/footnotes") || strings.HasPrefix(name, "word/endnotes") ||
			(strings.HasPrefix(name, "word/header") && strings.HasSuffix(name, ".xml")) || (strings.HasPrefix(name, "word/footer") && strings.HasSuffix(name, ".xml")) {
			data, err := readZipFile(zf, 512<<20)
			if err != nil {
				return "", err
			}
			text.WriteString(xmlText(data, map[string]bool{"t": true}, map[string]bool{"p": true}))
		}
		if name == "docProps/app.xml" {
			data, _ := readZipFile(zf, 1<<20)
			if n := xmlInt(data, "Pages"); n > 0 {
				f.SetDetail("pages", n)
			}
		}
	}
	return text.String(), nil
}

func xmlInt(data []byte, tag string) int {
	re := regexp.MustCompile(`<` + tag + `>(\d+)</` + tag + `>`)
	if m := re.FindSubmatch(data); m != nil {
		n, _ := strconv.Atoi(string(m[1]))
		return n
	}
	return 0
}

var slideName = regexp.MustCompile(`^ppt/slides/slide(\d+)\.xml$`)

func pptxText(f *model.File) (string, error) {
	z, err := openZip(f)
	if err != nil {
		return "", err
	}
	defer z.Close()
	type slide struct {
		n    int
		text string
	}
	var slides []slide
	for _, zf := range z.File {
		m := slideName.FindStringSubmatch(zf.Name)
		if m == nil {
			continue
		}
		data, err := readZipFile(zf, 64<<20)
		if err != nil {
			return "", err
		}
		n, _ := strconv.Atoi(m[1])
		slides = append(slides, slide{n, xmlText(data, map[string]bool{"t": true}, map[string]bool{"p": true})})
	}
	sort.Slice(slides, func(i, j int) bool { return slides[i].n < slides[j].n })
	var b strings.Builder
	for _, s := range slides {
		b.WriteString(s.text)
		b.WriteByte('\n')
	}
	f.SetDetail("slides", len(slides))
	return b.String(), nil
}

func odfText(f *model.File) (string, error) {
	z, err := openZip(f)
	if err != nil {
		return "", err
	}
	defer z.Close()
	for _, zf := range z.File {
		if zf.Name == "content.xml" {
			data, err := readZipFile(zf, 512<<20)
			if err != nil {
				return "", err
			}
			return xmlText(data, map[string]bool{"p": true, "h": true, "span": true, "a": true, "s": true}, map[string]bool{"p": true, "h": true}), nil
		}
	}
	return "", fmt.Errorf("no content.xml")
}

var tagRe = regexp.MustCompile(`(?s)<script.*?</script>|<style.*?</style>|<[^>]+>`)

func stripTags(s string) string {
	s = tagRe.ReplaceAllString(s, " ")
	r := strings.NewReplacer("&nbsp;", " ", "&amp;", "&", "&lt;", "<", "&gt;", ">", "&quot;", `"`, "&#39;", "'")
	return r.Replace(s)
}

func epubText(f *model.File) (string, error) {
	z, err := openZip(f)
	if err != nil {
		return "", err
	}
	defer z.Close()
	var names []string
	files := map[string]*zip.File{}
	for _, zf := range z.File {
		e := strings.ToLower(path.Ext(zf.Name))
		if e == ".xhtml" || e == ".html" || e == ".htm" {
			names = append(names, zf.Name)
			files[zf.Name] = zf
		}
	}
	sort.Strings(names)
	var b strings.Builder
	for _, n := range names {
		data, err := readZipFile(files[n], 64<<20)
		if err != nil {
			return "", err
		}
		b.WriteString(stripTags(string(data)))
		b.WriteByte('\n')
	}
	f.SetDetail("chapters", len(names))
	return b.String(), nil
}

var (
	rtfGroup   = regexp.MustCompile(`\{\\\*[^{}]*\}`)
	rtfHex     = regexp.MustCompile(`\\'([0-9a-fA-F]{2})`)
	rtfControl = regexp.MustCompile(`\\[a-zA-Z]+-?\d* ?`)
)

func rtfText(f *model.File) (string, error) {
	data, err := readLimited(f.Abs, 256<<20)
	if err != nil {
		return "", err
	}
	s := string(data)
	for i := 0; i < 5; i++ {
		s = rtfGroup.ReplaceAllString(s, "")
	}
	s = strings.ReplaceAll(s, `\par`, "\n")
	s = rtfHex.ReplaceAllStringFunc(s, func(m string) string {
		v, _ := strconv.ParseUint(m[2:], 16, 8)
		return string(rune(v))
	})
	s = rtfControl.ReplaceAllString(s, "")
	s = strings.NewReplacer("{", "", "}", "", `\\`, `\`).Replace(s)
	return s, nil
}

// ExtractText returns the plain text of a document, for checks on sampled
// files.
func ExtractText(path, subtype string) (string, error) {
	f := &model.File{Abs: path, Subtype: subtype}
	switch subtype {
	case "PDF", "PDF (scanned)":
		pages, err := PageTexts(path)
		return strings.Join(pages, "\n"), err
	case "DOCX":
		return docxText(f)
	case "PPTX":
		return pptxText(f)
	case "ODT", "ODP":
		return odfText(f)
	case "EPUB":
		return epubText(f)
	case "RTF":
		return rtfText(f)
	}
	return "", nil
}
