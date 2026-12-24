package export

import (
	"bufio"
	"bytes"
	"encoding/base64"
	"encoding/json"
	"io"
	"slices"
	"strconv"
	"time"

	"github.com/pkg/errors"

	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
)

// JSON exports query results as JSON format (legacy wrapper).
func JSON(result *v1pb.QueryResult) ([]byte, error) {
	return exportToBytes(result, JSONToWriter)
}

// JSONToWriter streams query results as pretty-printed JSON directly to the writer.
func JSONToWriter(w io.Writer, result *v1pb.QueryResult) error {
	return encodeQueryResult(NewJSONEncoder(w), result)
}

type jsonField struct {
	name   string
	prefix []byte
	idx    int
}

type jsonEncoder struct {
	bw            *bufio.Writer
	columns       []string
	fields        []jsonField
	hasDuplicates bool
	rowCount      int
	closed        bool
	closeErr      error
	scratch       []byte
	valBuf        bytes.Buffer
	valEnc        *json.Encoder
}

// NewJSONEncoder returns a streaming RowEncoder that writes pretty-printed JSON
// rows to w in O(1) working memory.
func NewJSONEncoder(w io.Writer) RowEncoder {
	e := &jsonEncoder{
		bw: bufio.NewWriterSize(w, encoderBufSize),
	}
	e.valEnc = json.NewEncoder(&e.valBuf)
	return e
}

func (e *jsonEncoder) WriteHeader(columns []string) error {
	e.columns = append(e.columns[:0], columns...)
	lastIdx := make(map[string]int, len(columns))
	for i, col := range columns {
		lastIdx[col] = i
	}
	e.hasDuplicates = len(lastIdx) < len(columns)

	keys := make([]string, 0, len(lastIdx))
	for k := range lastIdx {
		keys = append(keys, k)
	}
	slices.Sort(keys)

	e.fields = make([]jsonField, len(keys))
	for i, k := range keys {
		quotedKey, err := json.Marshal(k)
		if err != nil {
			return errors.Errorf("failed to encode JSON: %v", err)
		}
		prefix := make([]byte, 0, 4+len(quotedKey)+2)
		prefix = append(prefix, "    "...)
		prefix = append(prefix, quotedKey...)
		prefix = append(prefix, ':', ' ')
		e.fields[i] = jsonField{
			name:   k,
			prefix: prefix,
			idx:    lastIdx[k],
		}
	}
	return nil
}

func (e *jsonEncoder) WriteRow(values []*v1pb.RowValue) error {
	if e.rowCount == 0 {
		if _, err := e.bw.WriteString("[\n  {"); err != nil {
			return err
		}
	} else {
		if _, err := e.bw.WriteString(",\n  {"); err != nil {
			return err
		}
	}

	wroteField := false
	if len(values) >= len(e.columns) {
		for _, f := range e.fields {
			if err := e.writeField(f.prefix, values[f.idx], wroteField); err != nil {
				return err
			}
			wroteField = true
		}
	} else {
		for _, f := range e.fields {
			idx := f.idx
			if idx >= len(values) {
				if !e.hasDuplicates {
					continue
				}
				idx = -1
				for j := len(values) - 1; j >= 0; j-- {
					if e.columns[j] == f.name {
						idx = j
						break
					}
				}
				if idx < 0 {
					continue
				}
			}
			if err := e.writeField(f.prefix, values[idx], wroteField); err != nil {
				return err
			}
			wroteField = true
		}
	}

	if wroteField {
		if _, err := e.bw.WriteString("\n  }"); err != nil {
			return err
		}
	} else {
		if err := e.bw.WriteByte('}'); err != nil {
			return err
		}
	}
	e.rowCount++
	return nil
}

func (e *jsonEncoder) writeField(prefix []byte, value *v1pb.RowValue, needComma bool) error {
	if needComma {
		if _, err := e.bw.WriteString(",\n"); err != nil {
			return err
		}
	} else {
		if err := e.bw.WriteByte('\n'); err != nil {
			return err
		}
	}
	if _, err := e.bw.Write(prefix); err != nil {
		return err
	}
	return e.writeValue(value)
}

func (e *jsonEncoder) Close() error {
	if e.closed {
		return e.closeErr
	}
	e.closed = true
	if e.rowCount == 0 {
		if _, err := e.bw.WriteString("[]"); err != nil {
			e.closeErr = err
			return err
		}
	} else {
		if _, err := e.bw.WriteString("\n]"); err != nil {
			e.closeErr = err
			return err
		}
	}
	e.closeErr = e.bw.Flush()
	return e.closeErr
}

func (e *jsonEncoder) writeValue(value *v1pb.RowValue) error {
	switch kind := value.GetKind().(type) {
	case *v1pb.RowValue_Int32Value:
		e.scratch = strconv.AppendInt(e.scratch[:0], int64(kind.Int32Value), 10)
		_, err := e.bw.Write(e.scratch)
		return err
	case *v1pb.RowValue_Int64Value:
		e.scratch = strconv.AppendInt(e.scratch[:0], kind.Int64Value, 10)
		_, err := e.bw.Write(e.scratch)
		return err
	case *v1pb.RowValue_Uint32Value:
		e.scratch = strconv.AppendUint(e.scratch[:0], uint64(kind.Uint32Value), 10)
		_, err := e.bw.Write(e.scratch)
		return err
	case *v1pb.RowValue_Uint64Value:
		e.scratch = strconv.AppendUint(e.scratch[:0], kind.Uint64Value, 10)
		_, err := e.bw.Write(e.scratch)
		return err
	case *v1pb.RowValue_FloatValue:
		return e.writeEncoded(kind.FloatValue)
	case *v1pb.RowValue_DoubleValue:
		return e.writeEncoded(kind.DoubleValue)
	case *v1pb.RowValue_BoolValue:
		e.scratch = strconv.AppendBool(e.scratch[:0], kind.BoolValue)
		_, err := e.bw.Write(e.scratch)
		return err
	case *v1pb.RowValue_BytesValue:
		return e.writeBase64(kind.BytesValue)
	case *v1pb.RowValue_ValueValue:
		return e.writeString(structuredText(kind.ValueValue))
	case *v1pb.RowValue_StringValue:
		return e.writeString(kind.StringValue)
	case *v1pb.RowValue_TimestampValue:
		e.scratch = append(e.scratch[:0], '"')
		e.scratch = kind.TimestampValue.GoogleTimestamp.AsTime().AppendFormat(e.scratch, timestampFormat)
		e.scratch = append(e.scratch, '"')
		_, err := e.bw.Write(e.scratch)
		return err
	case *v1pb.RowValue_TimestampTzValue:
		ts := kind.TimestampTzValue
		zone := time.FixedZone(ts.GetZone(), int(ts.GetOffset()))
		e.scratch = append(e.scratch[:0], '"')
		e.scratch = ts.GoogleTimestamp.AsTime().In(zone).AppendFormat(e.scratch, timestampTzFormat)
		e.scratch = append(e.scratch, '"')
		_, err := e.bw.Write(e.scratch)
		return err
	default:
		_, err := e.bw.WriteString("null")
		return err
	}
}

func (e *jsonEncoder) writeBase64(src []byte) error {
	if err := e.bw.WriteByte('"'); err != nil {
		return err
	}
	// Chunk on multiples of 3 bytes so intermediate blocks emit no '=' padding.
	var encBuf [512]byte
	const maxRawChunk = (len(encBuf) / 4) * 3
	for len(src) > 0 {
		chunk := min(len(src), maxRawChunk)
		n := base64.StdEncoding.EncodedLen(chunk)
		base64.StdEncoding.Encode(encBuf[:n], src[:chunk])
		if _, err := e.bw.Write(encBuf[:n]); err != nil {
			return err
		}
		src = src[chunk:]
	}
	return e.bw.WriteByte('"')
}

func (e *jsonEncoder) writeString(s string) error {
	for i := range len(s) {
		b := s[i]
		if b < 0x20 || b >= 0x7f || b == '"' || b == '\\' || b == '<' || b == '>' || b == '&' {
			return e.writeEncoded(s)
		}
	}
	if err := e.bw.WriteByte('"'); err != nil {
		return err
	}
	if _, err := e.bw.WriteString(s); err != nil {
		return err
	}
	return e.bw.WriteByte('"')
}

func (e *jsonEncoder) writeEncoded(v any) error {
	e.valBuf.Reset()
	if err := e.valEnc.Encode(v); err != nil {
		return errors.Errorf("failed to encode JSON: %v", err)
	}
	b := e.valBuf.Bytes()
	if len(b) > 0 && b[len(b)-1] == '\n' {
		b = b[:len(b)-1]
	}
	_, err := e.bw.Write(b)
	return err
}
