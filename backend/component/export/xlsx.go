package export

import (
	"archive/zip"
	"bufio"
	"encoding/base64"
	"fmt"
	"io"
	"math"
	"strconv"
	"strings"
	"unicode/utf8"

	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
)

const (
	// MaxXLSXCellChars is Excel's per-cell text limit in UTF-16 code units.
	MaxXLSXCellChars = 32767
	// MaxXLSXSheetRows is Excel's maximum total rows per worksheet (header + data).
	MaxXLSXSheetRows = 1_048_576

	defaultMaxDataRowsPerSheet = MaxXLSXSheetRows - 1

	xlsxSheetHeader = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` +
		`<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><sheetData>`
	xlsxSheetFooter = `</sheetData></worksheet>`

	xlsxRootRels = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` +
		`<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">` +
		`<Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="xl/workbook.xml"/>` +
		`</Relationships>`

	xlsxStylesXML = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` +
		`<styleSheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main">` +
		`<fonts count="1"><font><sz val="11"/><name val="Calibri"/></font></fonts>` +
		`<fills count="2"><fill><patternFill patternType="none"/></fill><fill><patternFill patternType="gray125"/></fill></fills>` +
		`<borders count="1"><border><left/><right/><top/><bottom/><diagonal/></border></borders>` +
		`<cellStyleXfs count="1"><xf numFmtId="0" fontId="0" fillId="0" borderId="0"/></cellStyleXfs>` +
		`<cellXfs count="1"><xf numFmtId="0" fontId="0" fillId="0" borderId="0" xfId="0"/></cellXfs>` +
		`</styleSheet>`
)

// XLSX exports query results as XLSX format (legacy wrapper).
func XLSX(result *v1pb.QueryResult) ([]byte, error) {
	return exportToBytes(result, XLSXToWriter)
}

// XLSXToWriter streams query results as XLSX directly to the writer.
func XLSXToWriter(w io.Writer, result *v1pb.QueryResult) error {
	return encodeQueryResult(NewXLSXEncoder(w), result)
}

type offsetWriter struct {
	w io.Writer
	n int64
}

func (ow *offsetWriter) Write(p []byte) (int, error) {
	n, err := ow.w.Write(p)
	ow.n += int64(n)
	return n, err
}

type xlsxEncoder struct {
	dest                io.Writer
	bw                  *bufio.Writer
	cw                  *offsetWriter
	zw                  *zip.Writer
	sheetBW             *bufio.Writer
	sheetCountW         offsetWriter
	activeLFHOffset     int64
	zip64Patches        []int64
	zip64Threshold      int64
	maxDataRowsPerSheet int

	columns         []string
	colNames        [][]byte
	rowNumBuf       []byte
	sheetCount      int
	sheetOpen       bool
	dataRowsInSheet int
	closed          bool
}

// NewXLSXEncoder returns a streaming RowEncoder that writes an OOXML workbook
// directly to w in O(1) working memory. When a worksheet reaches Excel's row
// limit, subsequent rows roll over onto Sheet2, Sheet3, and so on with the
// header repeated on row 1.
func NewXLSXEncoder(w io.Writer) RowEncoder {
	return newXLSXEncoderWithLimits(w, defaultMaxDataRowsPerSheet, math.MaxUint32)
}

func newXLSXEncoderWithLimits(w io.Writer, maxDataRowsPerSheet int, zip64Threshold int64) *xlsxEncoder {
	bw := bufio.NewWriterSize(w, encoderBufSize)
	cw := &offsetWriter{w: bw}
	return &xlsxEncoder{
		dest:                w,
		bw:                  bw,
		cw:                  cw,
		zw:                  zip.NewWriter(cw),
		sheetBW:             bufio.NewWriterSize(io.Discard, encoderBufSize),
		zip64Threshold:      zip64Threshold,
		maxDataRowsPerSheet: maxDataRowsPerSheet,
	}
}

func (e *xlsxEncoder) WriteHeader(columns []string) error {
	e.columns = append(e.columns[:0], columns...)
	e.ensureColNames(len(columns))
	return e.openNextSheet()
}

func (e *xlsxEncoder) WriteRow(values []*v1pb.RowValue) error {
	if !e.sheetOpen || e.dataRowsInSheet >= e.maxDataRowsPerSheet {
		if err := e.openNextSheet(); err != nil {
			return err
		}
	}
	e.ensureColNames(len(values))

	rowNum := e.dataRowsInSheet + 2
	e.rowNumBuf = strconv.AppendInt(e.rowNumBuf[:0], int64(rowNum), 10)

	if _, err := e.sheetBW.WriteString(`<row r="`); err != nil {
		return err
	}
	if _, err := e.sheetBW.Write(e.rowNumBuf); err != nil {
		return err
	}
	if _, err := e.sheetBW.WriteString(`">`); err != nil {
		return err
	}
	for j, value := range values {
		text := xlsxText(value)
		if text == "" {
			continue
		}
		if err := e.writeInlineStringCell(e.colNames[j], e.rowNumBuf, text); err != nil {
			return err
		}
	}
	if _, err := e.sheetBW.WriteString(`</row>`); err != nil {
		return err
	}
	e.dataRowsInSheet++
	return nil
}

func (e *xlsxEncoder) Close() error {
	if e.closed {
		return nil
	}
	e.closed = true

	if e.sheetCount == 0 {
		if err := e.openNextSheet(); err != nil {
			return err
		}
	}
	if err := e.closeActiveSheet(); err != nil {
		return err
	}
	if err := e.writePackageMetadata(); err != nil {
		return err
	}
	if err := e.zw.Close(); err != nil {
		return err
	}
	if err := e.bw.Flush(); err != nil {
		return err
	}
	// archive/zip writes version-needed 20 in the LFH even when a streaming entry
	// later spills into a ZIP64 data descriptor; patch to version 45 when the
	// destination supports random writes.
	if len(e.zip64Patches) > 0 {
		if wa, ok := e.dest.(io.WriterAt); ok {
			patch := []byte{45, 0}
			for _, lfhOffset := range e.zip64Patches {
				if _, err := wa.WriteAt(patch, lfhOffset+4); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func (e *xlsxEncoder) openNextSheet() error {
	if e.sheetOpen {
		if err := e.closeActiveSheet(); err != nil {
			return err
		}
	}
	e.sheetCount++
	sheetPath := fmt.Sprintf("xl/worksheets/sheet%d.xml", e.sheetCount)
	fh := &zip.FileHeader{
		Name:   sheetPath,
		Method: zip.Deflate,
	}
	entryW, err := e.zw.CreateHeader(fh)
	if err != nil {
		return err
	}
	// Flush archive/zip's internal buffer so e.cw.n sits right after the new LFH.
	if err := e.zw.Flush(); err != nil {
		return err
	}
	e.activeLFHOffset = e.cw.n - int64(30+len(fh.Name)+len(fh.Extra))
	e.sheetCountW = offsetWriter{w: entryW}
	e.sheetBW.Reset(&e.sheetCountW)
	e.sheetOpen = true
	e.dataRowsInSheet = 0

	if _, err := e.sheetBW.WriteString(xlsxSheetHeader); err != nil {
		return err
	}
	if len(e.columns) > 0 {
		return e.writeHeaderRow()
	}
	return nil
}

func (e *xlsxEncoder) closeActiveSheet() error {
	if !e.sheetOpen {
		return nil
	}
	e.sheetOpen = false
	if _, err := e.sheetBW.WriteString(xlsxSheetFooter); err != nil {
		return err
	}
	if err := e.sheetBW.Flush(); err != nil {
		return err
	}
	if e.sheetCountW.n > e.zip64Threshold {
		e.zip64Patches = append(e.zip64Patches, e.activeLFHOffset)
	}
	e.sheetBW.Reset(io.Discard)
	return nil
}

func (e *xlsxEncoder) writeHeaderRow() error {
	if _, err := e.sheetBW.WriteString(`<row r="1">`); err != nil {
		return err
	}
	row1 := []byte{'1'}
	for j, col := range e.columns {
		if col == "" {
			continue
		}
		if err := e.writeInlineStringCell(e.colNames[j], row1, col); err != nil {
			return err
		}
	}
	_, err := e.sheetBW.WriteString(`</row>`)
	return err
}

func (e *xlsxEncoder) writeInlineStringCell(colName, rowNum []byte, text string) error {
	if _, err := e.sheetBW.WriteString(`<c r="`); err != nil {
		return err
	}
	if _, err := e.sheetBW.Write(colName); err != nil {
		return err
	}
	if _, err := e.sheetBW.Write(rowNum); err != nil {
		return err
	}
	if _, err := e.sheetBW.WriteString(`" t="inlineStr"><is>`); err != nil {
		return err
	}
	if err := writeXLSXTextElement(e.sheetBW, text); err != nil {
		return err
	}
	_, err := e.sheetBW.WriteString(`</is></c>`)
	return err
}

func (e *xlsxEncoder) writePackageMetadata() error {
	if err := e.writeZipString("[Content_Types].xml", e.buildContentTypesXML()); err != nil {
		return err
	}
	if err := e.writeZipString("_rels/.rels", xlsxRootRels); err != nil {
		return err
	}
	if err := e.writeZipString("xl/workbook.xml", e.buildWorkbookXML()); err != nil {
		return err
	}
	if err := e.writeZipString("xl/_rels/workbook.xml.rels", e.buildWorkbookRelsXML()); err != nil {
		return err
	}
	return e.writeZipString("xl/styles.xml", xlsxStylesXML)
}

func (e *xlsxEncoder) writeZipString(name, content string) error {
	w, err := e.zw.CreateHeader(&zip.FileHeader{
		Name:   name,
		Method: zip.Deflate,
	})
	if err != nil {
		return err
	}
	_, err = io.WriteString(w, content)
	return err
}

func (e *xlsxEncoder) buildContentTypesXML() string {
	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>`)
	b.WriteString(`<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types">`)
	b.WriteString(`<Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/>`)
	b.WriteString(`<Default Extension="xml" ContentType="application/xml"/>`)
	b.WriteString(`<Override PartName="/xl/workbook.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.sheet.main+xml"/>`)
	b.WriteString(`<Override PartName="/xl/styles.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.styles+xml"/>`)
	for i := 1; i <= e.sheetCount; i++ {
		fmt.Fprintf(&b, `<Override PartName="/xl/worksheets/sheet%d.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.worksheet+xml"/>`, i)
	}
	b.WriteString(`</Types>`)
	return b.String()
}

func (e *xlsxEncoder) buildWorkbookXML() string {
	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>`)
	b.WriteString(`<workbook xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"><sheets>`)
	for i := 1; i <= e.sheetCount; i++ {
		fmt.Fprintf(&b, `<sheet name="Sheet%d" sheetId="%d" r:id="rId%d"/>`, i, i, i)
	}
	b.WriteString(`</sheets></workbook>`)
	return b.String()
}

func (e *xlsxEncoder) buildWorkbookRelsXML() string {
	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>`)
	b.WriteString(`<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">`)
	for i := 1; i <= e.sheetCount; i++ {
		fmt.Fprintf(&b, `<Relationship Id="rId%d" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/worksheet" Target="worksheets/sheet%d.xml"/>`, i, i)
	}
	fmt.Fprintf(&b, `<Relationship Id="rId%d" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/styles" Target="styles.xml"/>`, e.sheetCount+1)
	b.WriteString(`</Relationships>`)
	return b.String()
}

func (e *xlsxEncoder) ensureColNames(n int) {
	for len(e.colNames) < n {
		e.colNames = append(e.colNames, appendXLSXColName(nil, len(e.colNames)+1))
	}
}

// appendXLSXColName appends the 1-based Excel column name (1 -> "A", 26 -> "Z",
// 27 -> "AA", 703 -> "AAA") to dst.
func appendXLSXColName(dst []byte, col int) []byte {
	var buf [8]byte
	i := len(buf)
	for col > 0 {
		col--
		i--
		buf[i] = byte('A' + col%26)
		col /= 26
	}
	return append(dst, buf[i:]...)
}

// truncateUTF16 truncates s to at most maxUnits UTF-16 code units without
// splitting a UTF-8 code point or a UTF-16 surrogate pair.
func truncateUTF16(s string, maxUnits int) string {
	if len(s) <= maxUnits {
		return s
	}
	units := 0
	for i, r := range s {
		need := 1
		if r > 0xFFFF {
			need = 2
		}
		if units+need > maxUnits {
			return s[:i]
		}
		units += need
	}
	return s
}

func writeXLSXTextElement(bw *bufio.Writer, text string) error {
	text = truncateUTF16(text, MaxXLSXCellChars)
	if len(text) > 0 && (isASCIIWhitespace(text[0]) || isASCIIWhitespace(text[len(text)-1])) {
		if _, err := bw.WriteString(`<t xml:space="preserve">`); err != nil {
			return err
		}
	} else {
		if _, err := bw.WriteString(`<t>`); err != nil {
			return err
		}
	}
	if err := writeXLSXEscapedText(bw, text); err != nil {
		return err
	}
	_, err := bw.WriteString(`</t>`)
	return err
}

func writeXLSXEscapedText(bw *bufio.Writer, s string) error {
	const hexDigits = "0123456789ABCDEF"
	var escBuf [7]byte
	escBuf[0] = '_'
	escBuf[1] = 'x'
	escBuf[6] = '_'

	start := 0
	for i := 0; i < len(s); {
		b := s[i]
		if b < utf8.RuneSelf {
			var repl string
			switch {
			case b == '&':
				repl = "&amp;"
			case b == '<':
				repl = "&lt;"
			case b == '>':
				repl = "&gt;"
			case b == '\r':
				// XML 1.0 normalizes raw CR to LF; emit a character reference to preserve it.
				repl = "&#xD;"
			case b == '_' && isXstringEscapePrefix(s[i:]):
				// Escape only the leading underscore so overlapping patterns like _x005F_x000D_ round-trip.
				repl = "_x005F_"
			case b < 0x20 && b != '\t' && b != '\n':
				if i > start {
					if _, err := bw.WriteString(s[start:i]); err != nil {
						return err
					}
				}
				escBuf[2] = '0'
				escBuf[3] = '0'
				escBuf[4] = hexDigits[b>>4]
				escBuf[5] = hexDigits[b&0x0F]
				if _, err := bw.Write(escBuf[:]); err != nil {
					return err
				}
				i++
				start = i
				continue
			default:
				i++
				continue
			}
			if i > start {
				if _, err := bw.WriteString(s[start:i]); err != nil {
					return err
				}
			}
			if _, err := bw.WriteString(repl); err != nil {
				return err
			}
			i++
			start = i
			continue
		}

		r, size := utf8.DecodeRuneInString(s[i:])
		if r == utf8.RuneError && size == 1 {
			if i > start {
				if _, err := bw.WriteString(s[start:i]); err != nil {
					return err
				}
			}
			if _, err := bw.WriteString("\uFFFD"); err != nil {
				return err
			}
			i++
			start = i
			continue
		}
		if r == 0xFFFE || r == 0xFFFF {
			if i > start {
				if _, err := bw.WriteString(s[start:i]); err != nil {
					return err
				}
			}
			escBuf[2] = hexDigits[(r>>12)&0x0F]
			escBuf[3] = hexDigits[(r>>8)&0x0F]
			escBuf[4] = hexDigits[(r>>4)&0x0F]
			escBuf[5] = hexDigits[r&0x0F]
			if _, err := bw.Write(escBuf[:]); err != nil {
				return err
			}
			i += size
			start = i
			continue
		}
		i += size
	}
	if start < len(s) {
		_, err := bw.WriteString(s[start:])
		return err
	}
	return nil
}

func isASCIIWhitespace(b byte) bool {
	return b == ' ' || b == '\t' || b == '\n' || b == '\r'
}

func isXstringEscapePrefix(s string) bool {
	return len(s) >= 7 &&
		s[0] == '_' && s[1] == 'x' && s[6] == '_' &&
		isHexDigit(s[2]) && isHexDigit(s[3]) && isHexDigit(s[4]) && isHexDigit(s[5])
}

func isHexDigit(b byte) bool {
	return (b >= '0' && b <= '9') || (b >= 'a' && b <= 'f') || (b >= 'A' && b <= 'F')
}

func xlsxText(value *v1pb.RowValue) string {
	if text, _, ok := scalarText(value); ok {
		return text
	}
	switch kind := value.GetKind().(type) {
	case *v1pb.RowValue_BytesValue:
		return base64.StdEncoding.EncodeToString(kind.BytesValue)
	case *v1pb.RowValue_ValueValue:
		return kind.ValueValue.String()
	default:
		return ""
	}
}
