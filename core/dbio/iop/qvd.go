package iop

import (
	"bytes"
	"encoding/binary"
	"encoding/xml"
	"fmt"
	"io"
	"math"
	"time"

	"github.com/flarco/g"
)

const (
	// QVD constants
	qvdHeaderDelimiter = "\r\n\x00"
	qvdBaseDate        = "1899-12-30" // Excel/Qlik base date
)

// QVD symbol type constants
const (
	symbolTypeInteger      = 0x01
	symbolTypeDouble       = 0x02
	symbolTypeString       = 0x04
	symbolTypeDualInteger  = 0x05
	symbolTypeDualDouble   = 0x06
)

// QvdHeader represents the XML header of a QVD file
type QvdHeader struct {
	XMLName             xml.Name `xml:"QvdTableHeader"`
	QvBuildNo           int      `xml:"QvBuildNo"`
	CreatorDoc          string   `xml:"CreatorDoc"`
	CreateUtcTime       string   `xml:"CreateUtcTime"`
	SourceCreateUtcTime string   `xml:"SourceCreateUtcTime"`
	SourceFileUtcTime   string   `xml:"SourceFileUtcTime"`
	StaleUtcTime        string   `xml:"StaleUtcTime"`
	TableName           string   `xml:"TableName"`
	SourceFileSize      int64    `xml:"SourceFileSize"`
	Fields              []struct {
		FieldName     string `xml:"FieldName"`
		BitOffset     int    `xml:"BitOffset"`
		BitWidth      int    `xml:"BitWidth"`
		Bias          int    `xml:"Bias"`
		NumberFormat  struct {
			Type    string `xml:"Type"`
			NDec    int    `xml:"nDec"`
			UseThou int    `xml:"UseThou"`
			Fmt     string `xml:"Fmt"`
			Dec     string `xml:"Dec"`
			Thou    string `xml:"Thou"`
		} `xml:"NumberFormat"`
		NoOfSymbols int    `xml:"NoOfSymbols"`
		Offset      int    `xml:"Offset"`
		Length      int    `xml:"Length"`
		Comment     string `xml:"Comment"`
		Tags        struct {
			Tag []string `xml:",any"`
		} `xml:"Tags"`
	} `xml:"Fields>QvdFieldHeader"`
	Compression      string `xml:"Compression"`
	RecordByteSize   int    `xml:"RecordByteSize"`
	NoOfRecords      int    `xml:"NoOfRecords"`
	NoOfFields       int    `xml:"NoOfFields"`
	Offset           int    `xml:"Offset"`
	Length           int    `xml:"Length"`
	Comment          string `xml:"Comment"`
	Lineage          struct {
		LineageInfo []struct {
			Discriminator string `xml:"Discriminator"`
			Statement     string `xml:"Statement"`
		} `xml:",any"`
	} `xml:"Lineage"`
}

// QvdValue represents a value in the QVD symbol table
type QvdValue interface {
	CalculationValue() interface{}
}

// IntegerValue represents an integer value
type IntegerValue struct {
	Value     int32
	FieldType string // For date/time interpretation
}

func (v IntegerValue) CalculationValue() interface{} {
	// Convert to time.Time for DATE/TIMESTAMP fields
	switch v.FieldType {
	case "DATE":
		return intToDate(v.Value)
	case "TIMESTAMP":
		// Timestamps at midnight may be stored as integers
		return intToDate(v.Value)
	default:
		return int64(v.Value)
	}
}

// DoubleValue represents a double value
type DoubleValue struct {
	Value     float64
	FieldType string // For timestamp/time/interval interpretation
}

func (v DoubleValue) CalculationValue() interface{} {
	// Convert based on field type
	switch v.FieldType {
	case "DATE":
		return floatToDate(v.Value)
	case "TIMESTAMP":
		return floatToTimestamp(v.Value)
	case "TIME":
		return floatToTime(v.Value)
	case "INTERVAL":
		return floatToInterval(v.Value)
	default:
		return v.Value
	}
}

// StringValue represents a string value
type StringValue struct {
	Value string
}

func (v StringValue) CalculationValue() interface{} {
	return v.Value
}

// DualIntegerValue represents a dual integer with both numeric and string representations
type DualIntegerValue struct {
	IntValue  int32
	StrValue  string
	FieldType string // For date/time interpretation
}

func (v DualIntegerValue) CalculationValue() interface{} {
	// For dual values, the StrValue often contains the authoritative date/time representation
	switch v.FieldType {
	case "DATE":
		// Try parsing StrValue first as it's the display value
		if t, err := parseQvdDateString(v.StrValue); err == nil {
			return t
		}
		return intToDate(v.IntValue)
	case "TIMESTAMP":
		// Try parsing StrValue first
		if t, err := parseQvdTimestampString(v.StrValue); err == nil {
			return t
		}
		// Timestamps at midnight may be stored as integers
		return intToDate(v.IntValue)
	default:
		return int64(v.IntValue)
	}
}

// DualDoubleValue represents a dual double with both numeric and string representations
type DualDoubleValue struct {
	DblValue  float64
	StrValue  string
	FieldType string // For timestamp/time/interval interpretation
}

func (v DualDoubleValue) CalculationValue() interface{} {
	// For dual values, the StrValue often contains the authoritative date/time representation
	// The DblValue might be a different value (like a modified timestamp or record ID)
	switch v.FieldType {
	case "DATE":
		// Try parsing StrValue first as it's the display value
		if t, err := parseQvdDateString(v.StrValue); err == nil {
			return t
		}
		// Fall back to converting DblValue
		return floatToDate(v.DblValue)
	case "TIMESTAMP":
		// Try parsing StrValue first
		if t, err := parseQvdTimestampString(v.StrValue); err == nil {
			return t
		}
		// Fall back to converting DblValue
		return floatToTimestamp(v.DblValue)
	case "TIME":
		// Try parsing StrValue first
		if t, err := parseQvdTimeString(v.StrValue); err == nil {
			return t
		}
		return floatToTime(v.DblValue)
	case "INTERVAL":
		// Return string representation for intervals
		return floatToInterval(v.DblValue)
	default:
		return v.DblValue
	}
}

// QVD represents a QVD file reader
type QVD struct {
	reader         io.ReadSeeker
	Header         *QvdHeader
	SymbolTable    [][]QvdValue
	indexTableData []byte
	currentRecord  int
}

// NewQvdStream creates a new QVD stream
func NewQvdStream(reader io.ReadSeeker) (q *QVD, err error) {
	q = &QVD{
		reader: reader,
	}

	// Parse XML header
	if err = q.parseHeader(); err != nil {
		return nil, g.Error(err, "failed to parse QVD header")
	}

	// Parse symbol table
	if err = q.parseSymbolTable(); err != nil {
		return nil, g.Error(err, "failed to parse symbol table")
	}

	// Read index table data
	if err = q.readIndexTable(); err != nil {
		return nil, g.Error(err, "failed to read index table")
	}

	return q, nil
}

// Columns returns the columns of the QVD file
func (q *QVD) Columns() Columns {
	cols := make(Columns, 0, len(q.Header.Fields))
	for i, field := range q.Header.Fields {
		col := Column{
			Name: field.FieldName,
			Type: q.mapFieldType(field),
		}
		col.Position = i + 1
		cols = append(cols, col)
	}
	return cols
}

// nextFunc returns the function that advances the iterator
func (q *QVD) nextFunc() func(it *Iterator) bool {
	return func(it *Iterator) bool {
		if q.currentRecord >= q.Header.NoOfRecords {
			return false
		}

		// Decode record
		recordOffset := q.currentRecord * q.Header.RecordByteSize
		recordBuffer := q.indexTableData[recordOffset : recordOffset+q.Header.RecordByteSize]

		recordIndices, err := q.decodeRecord(recordBuffer)
		if err != nil {
			it.Context.CaptureErr(g.Error(err, "failed to decode record %d", q.currentRecord))
			return false
		}

		// Convert indices to values
		for fieldIdx, symbolIndex := range recordIndices {
			if symbolIndex < 0 || symbolIndex >= len(q.SymbolTable[fieldIdx]) {
				it.Row[fieldIdx] = nil
			} else {
				it.Row[fieldIdx] = q.SymbolTable[fieldIdx][symbolIndex].CalculationValue()
			}
		}

		q.currentRecord++
		return true
	}
}

// parseHeader reads and parses the XML header
func (q *QVD) parseHeader() error {
	// Seek to beginning
	if _, err := q.reader.Seek(0, io.SeekStart); err != nil {
		return g.Error(err, "failed to seek to start")
	}

	// Read until header delimiter
	buf := make([]byte, 0, 4096)
	chunk := make([]byte, 512)
	delimiter := []byte(qvdHeaderDelimiter)

	for {
		n, err := q.reader.Read(chunk)
		if err != nil && err != io.EOF {
			return g.Error(err, "failed to read header")
		}

		buf = append(buf, chunk[:n]...)

		// Check for delimiter
		if idx := bytes.Index(buf, delimiter); idx != -1 {
			buf = buf[:idx+len(delimiter)]
			break
		}

		if err == io.EOF {
			return g.Error("QVD header delimiter not found")
		}
	}

	// Parse XML header
	q.Header = &QvdHeader{}
	if err := xml.Unmarshal(buf, q.Header); err != nil {
		return g.Error(err, "failed to unmarshal XML header")
	}

	return nil
}

// parseSymbolTable reads and parses the symbol table
func (q *QVD) parseSymbolTable() error {
	// Calculate symbol table offset
	symbolTableOffset, err := q.getSymbolTableOffset()
	if err != nil {
		return err
	}

	if _, err := q.reader.Seek(int64(symbolTableOffset), io.SeekStart); err != nil {
		return g.Error(err, "failed to seek to symbol table")
	}

	// Read symbol table data
	symbolData := make([]byte, q.Header.Offset)
	if _, err := io.ReadFull(q.reader, symbolData); err != nil {
		return g.Error(err, "failed to read symbol table")
	}

	// Parse symbols for each field
	q.SymbolTable = make([][]QvdValue, len(q.Header.Fields))

	for fieldIdx, field := range q.Header.Fields {
		symbols := make([]QvdValue, 0, field.NoOfSymbols)
		pointer := field.Offset

		for pointer < field.Offset+field.Length {
			if pointer >= len(symbolData) {
				break
			}

			symbolType := symbolData[pointer]
			pointer++

			var symbol QvdValue

			switch symbolType {
			case symbolTypeInteger:
				if pointer+4 > len(symbolData) {
					return g.Error("insufficient data for integer symbol")
				}
				value := int32(binary.LittleEndian.Uint32(symbolData[pointer : pointer+4]))
				symbol = IntegerValue{
					Value:     value,
					FieldType: field.NumberFormat.Type,
				}
				pointer += 4

			case symbolTypeDouble:
				if pointer+8 > len(symbolData) {
					return g.Error("insufficient data for double symbol")
				}
				bits := binary.LittleEndian.Uint64(symbolData[pointer : pointer+8])
				value := math.Float64frombits(bits)
				symbol = DoubleValue{
					Value:     value,
					FieldType: field.NumberFormat.Type,
				}
				pointer += 8

			case symbolTypeString:
				// Read null-terminated string
				end := pointer
				for end < len(symbolData) && symbolData[end] != 0 {
					end++
				}
				if end >= len(symbolData) {
					return g.Error("unterminated string symbol")
				}
				value := string(symbolData[pointer:end])
				symbol = StringValue{Value: value}
				pointer = end + 1 // +1 for null terminator

			case symbolTypeDualInteger:
				if pointer+4 > len(symbolData) {
					return g.Error("insufficient data for dual integer symbol")
				}
				intValue := int32(binary.LittleEndian.Uint32(symbolData[pointer : pointer+4]))
				pointer += 4

				// Read string
				end := pointer
				for end < len(symbolData) && symbolData[end] != 0 {
					end++
				}
				if end >= len(symbolData) {
					return g.Error("unterminated string in dual integer")
				}
				strValue := string(symbolData[pointer:end])
				symbol = DualIntegerValue{
					IntValue:  intValue,
					StrValue:  strValue,
					FieldType: field.NumberFormat.Type,
				}
				pointer = end + 1

			case symbolTypeDualDouble:
				if pointer+8 > len(symbolData) {
					return g.Error("insufficient data for dual double symbol")
				}
				bits := binary.LittleEndian.Uint64(symbolData[pointer : pointer+8])
				dblValue := math.Float64frombits(bits)
				pointer += 8

				// Read string
				end := pointer
				for end < len(symbolData) && symbolData[end] != 0 {
					end++
				}
				if end >= len(symbolData) {
					return g.Error("unterminated string in dual double")
				}
				strValue := string(symbolData[pointer:end])
				symbol = DualDoubleValue{
					DblValue:  dblValue,
					StrValue:  strValue,
					FieldType: field.NumberFormat.Type,
				}
				pointer = end + 1

			default:
				return g.Error("unknown symbol type: 0x%02x", symbolType)
			}

			symbols = append(symbols, symbol)
		}

		q.SymbolTable[fieldIdx] = symbols
	}

	return nil
}

// readIndexTable reads the index table data
func (q *QVD) readIndexTable() error {
	symbolTableOffset, err := q.getSymbolTableOffset()
	if err != nil {
		return err
	}
	indexTableOffset := symbolTableOffset + q.Header.Offset

	// Seek to index table
	if _, err := q.reader.Seek(int64(indexTableOffset), io.SeekStart); err != nil {
		return g.Error(err, "failed to seek to index table")
	}

	// Read index table data
	indexTableSize := q.Header.Length
	q.indexTableData = make([]byte, indexTableSize)
	if _, err := io.ReadFull(q.reader, q.indexTableData); err != nil {
		return g.Error(err, "failed to read index table")
	}

	return nil
}

// getSymbolTableOffset calculates the offset to the symbol table
func (q *QVD) getSymbolTableOffset() (int, error) {
	// Seek to beginning
	if _, err := q.reader.Seek(0, io.SeekStart); err != nil {
		return 0, g.Error(err, "failed to seek to start")
	}

	// Read until header delimiter to find offset
	buf := make([]byte, 0, 4096)
	chunk := make([]byte, 512)
	delimiter := []byte(qvdHeaderDelimiter)

	for {
		n, err := q.reader.Read(chunk)
		if err != nil && err != io.EOF {
			return 0, g.Error(err, "failed to read header")
		}

		buf = append(buf, chunk[:n]...)

		// Check for delimiter
		if idx := bytes.Index(buf, delimiter); idx != -1 {
			return idx + len(delimiter), nil
		}

		if err == io.EOF {
			return 0, g.Error("QVD header delimiter not found")
		}
	}
}

// decodeRecord decodes a record from the bit mask format
func (q *QVD) decodeRecord(recordBuffer []byte) ([]int, error) {
	// Convert bytes to binary string (big-endian format)
	var bitStr string
	for _, b := range recordBuffer {
		bitStr += fmt.Sprintf("%08b", b)
	}

	// Reverse the entire bit string for little-endian bit ordering
	bitStr = reverseString(bitStr)

	// Extract field indices
	indices := make([]int, len(q.Header.Fields))
	for fieldIdx, field := range q.Header.Fields {
		if field.BitWidth == 0 {
			indices[fieldIdx] = field.Bias
		} else {
			// Extract bits at the specified offset
			start := field.BitOffset
			end := start + field.BitWidth
			if end > len(bitStr) {
				return nil, g.Error("bit field exceeds record size")
			}

			bitField := bitStr[start:end]

			// Reverse bit field for little-endian
			bitField = reverseString(bitField)

			// Convert binary string to integer
			symbolIndex := parseBits(bitField)

			// Add bias
			symbolIndex += field.Bias
			indices[fieldIdx] = symbolIndex
		}
	}

	return indices, nil
}

// mapFieldType maps QVD field type to Sling column type
func (q *QVD) mapFieldType(field struct {
	FieldName     string `xml:"FieldName"`
	BitOffset     int    `xml:"BitOffset"`
	BitWidth      int    `xml:"BitWidth"`
	Bias          int    `xml:"Bias"`
	NumberFormat  struct {
		Type    string `xml:"Type"`
		NDec    int    `xml:"nDec"`
		UseThou int    `xml:"UseThou"`
		Fmt     string `xml:"Fmt"`
		Dec     string `xml:"Dec"`
		Thou    string `xml:"Thou"`
	} `xml:"NumberFormat"`
	NoOfSymbols int    `xml:"NoOfSymbols"`
	Offset      int    `xml:"Offset"`
	Length      int    `xml:"Length"`
	Comment     string `xml:"Comment"`
	Tags        struct {
		Tag []string `xml:",any"`
	} `xml:"Tags"`
}) ColumnType {

	switch field.NumberFormat.Type {
	case "DATE":
		return DateType
	case "TIME":
		return TimeType
	case "TIMESTAMP":
		return TimestampType
	case "INTERVAL":
		return TextType // Store interval as text
	case "INTEGER":
		return IntegerType
	case "MONEY", "FIX":
		return DecimalType
	case "REAL":
		return FloatType
	case "ASCII":
		return TextType
	case "UNKNOWN":
		// For unknown types, infer from bit width
		if field.BitWidth == 0 {
			// Constant value
			return TextType
		} else if field.BitWidth <= 8 && field.NoOfSymbols > 0 {
			// Likely a text/enum field
			return TextType
		}
		return TextType
	default:
		// Try to infer from bit width and symbols
		if field.NoOfSymbols > 0 && field.BitWidth > 0 {
			// Could be any type, default to text for safety
			return TextType
		}
		return TextType
	}
}

// Helper functions

// reverseString reverses a string
func reverseString(s string) string {
	runes := []rune(s)
	for i, j := 0, len(runes)-1; i < j; i, j = i+1, j-1 {
		runes[i], runes[j] = runes[j], runes[i]
	}
	return string(runes)
}

// parseBits converts a binary string to int
func parseBits(bitStr string) int {
	var val int
	for _, c := range bitStr {
		val = val << 1
		if c == '1' {
			val |= 1
		}
	}
	return val
}

// intToDate converts days since base date to time.Time
func intToDate(days int32) time.Time {
	baseDate, _ := time.Parse("2006-01-02", qvdBaseDate)
	return baseDate.AddDate(0, 0, int(days))
}

// floatToDate converts Excel serial date to time.Time (date only, no time component)
func floatToDate(serial float64) time.Time {
	baseDate, _ := time.Parse("2006-01-02", qvdBaseDate)
	days := int(serial) // Truncate to integer, discarding any time component
	return baseDate.AddDate(0, 0, days)
}

// floatToTimestamp converts Excel serial date to time.Time
func floatToTimestamp(serial float64) time.Time {
	baseDate, _ := time.Parse("2006-01-02", qvdBaseDate)
	days := int(serial)
	fraction := serial - float64(days)

	// Convert fraction to seconds/minutes/hours
	seconds := int(fraction * 86400)
	hours := seconds / 3600
	minutes := (seconds % 3600) / 60
	secs := seconds % 60

	return baseDate.AddDate(0, 0, days).Add(time.Duration(hours)*time.Hour +
		time.Duration(minutes)*time.Minute +
		time.Duration(secs)*time.Second)
}

// floatToTime converts fraction of day to time.Time
func floatToTime(fraction float64) time.Time {
	totalSeconds := int(fraction * 86400)
	hours := totalSeconds / 3600
	minutes := (totalSeconds % 3600) / 60
	secs := totalSeconds % 60

	return time.Date(0, 1, 1, hours, minutes, secs, 0, time.UTC)
}

// floatToInterval converts fraction of day to string
func floatToInterval(fraction float64) string {
	days := int(fraction)
	seconds := int((fraction - float64(days)) * 86400)
	hours := seconds / 3600
	minutes := (seconds % 3600) / 60
	secs := seconds % 60

	return fmt.Sprintf("%d %02d:%02d:%02d", days, hours, minutes, secs)
}

// parseQvdDateString parses a date string from QVD StrValue
func parseQvdDateString(s string) (time.Time, error) {
	if s == "" {
		return time.Time{}, fmt.Errorf("empty string")
	}

	// Common QlikView date formats
	formats := []string{
		"2006-01-02",
		"2006/01/02",
		"01/02/2006",
		"02/01/2006",
		"Jan 2, 2006",
		"2 Jan 2006",
		"02-Jan-2006",
		"20060102",
	}

	for _, format := range formats {
		if t, err := time.Parse(format, s); err == nil {
			return t, nil
		}
	}

	return time.Time{}, fmt.Errorf("unable to parse date: %s", s)
}

// parseQvdTimestampString parses a timestamp string from QVD StrValue
func parseQvdTimestampString(s string) (time.Time, error) {
	if s == "" {
		return time.Time{}, fmt.Errorf("empty string")
	}

	// Common QlikView timestamp formats
	formats := []string{
		"2006-01-02 15:04:05",
		"2006-01-02T15:04:05",
		"2006-01-02 15:04:05.000",
		"2006-01-02T15:04:05.000",
		"2006/01/02 15:04:05",
		"01/02/2006 15:04:05",
		"02/01/2006 15:04:05",
		"01/02/2006 3:04:05 PM",
		"2006-01-02 15:04",
		"2006-01-02T15:04",
		time.RFC3339,
	}

	for _, format := range formats {
		if t, err := time.Parse(format, s); err == nil {
			return t, nil
		}
	}

	return time.Time{}, fmt.Errorf("unable to parse timestamp: %s", s)
}

// parseQvdTimeString parses a time string from QVD StrValue
func parseQvdTimeString(s string) (time.Time, error) {
	if s == "" {
		return time.Time{}, fmt.Errorf("empty string")
	}

	// Common QlikView time formats
	formats := []string{
		"15:04:05",
		"15:04",
		"3:04:05 PM",
		"3:04 PM",
		"15:04:05.000",
	}

	for _, format := range formats {
		if t, err := time.Parse(format, s); err == nil {
			// Return time with zero date
			return time.Date(0, 1, 1, t.Hour(), t.Minute(), t.Second(), t.Nanosecond(), time.UTC), nil
		}
	}

	return time.Time{}, fmt.Errorf("unable to parse time: %s", s)
}
