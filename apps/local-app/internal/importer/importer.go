// Package importer reads contact spreadsheets (CSV/TSV/TXT and Excel .xlsx)
// into a header row plus string rows. Mapping columns to phone, name and
// attributes happens in the dashboard, so any layout works.
package importer

import (
	"bytes"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/xuri/excelize/v2"
)

// MaxRows caps a single import so the browser stays responsive.
const MaxRows = 50000

var ErrUnsupported = errors.New("unsupported file type: use .csv, .txt, .tsv or .xlsx")

type Sheet struct {
	Headers []string   `json:"headers"`
	Rows    [][]string `json:"rows"`
	Total   int        `json:"total"` // data rows in the file (Rows is capped at MaxRows)
}

func Parse(fileName string, data []byte) (Sheet, error) {
	switch strings.ToLower(filepath.Ext(fileName)) {
	case ".xlsx", ".xlsm":
		return parseXLSX(data)
	case ".csv", ".txt", ".tsv", "":
		return parseCSV(data)
	case ".xls":
		return Sheet{}, errors.New("old .xls files are not supported: save the file as .xlsx or .csv")
	}
	return Sheet{}, ErrUnsupported
}

func parseXLSX(data []byte) (Sheet, error) {
	f, err := excelize.OpenReader(bytes.NewReader(data))
	if err != nil {
		return Sheet{}, fmt.Errorf("could not read the Excel file: %w", err)
	}
	defer f.Close()
	sheets := f.GetSheetList()
	if len(sheets) == 0 {
		return Sheet{}, errors.New("the Excel file has no sheets")
	}
	rows, err := f.GetRows(sheets[0], excelize.Options{RawCellValue: false})
	if err != nil {
		return Sheet{}, err
	}
	return build(rows), nil
}

func parseCSV(data []byte) (Sheet, error) {
	data = bytes.TrimPrefix(data, []byte("\xef\xbb\xbf")) // Excel's UTF-8 BOM
	if !utf8.Valid(data) {
		return Sheet{}, errors.New("the file is not UTF-8 text: in Excel use \"CSV UTF-8\" when saving")
	}
	r := csv.NewReader(bytes.NewReader(data))
	r.Comma = detectDelimiter(data)
	r.FieldsPerRecord = -1
	r.LazyQuotes = true
	r.TrimLeadingSpace = true
	var rows [][]string
	for {
		rec, err := r.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return Sheet{}, fmt.Errorf("line %d: %w", len(rows)+1, err)
		}
		rows = append(rows, rec)
	}
	return build(rows), nil
}

// detectDelimiter picks the most frequent of , ; tab | in the first line.
func detectDelimiter(data []byte) rune {
	line := data
	if i := bytes.IndexByte(data, '\n'); i >= 0 {
		line = data[:i]
	}
	best, n := ',', 0
	for _, d := range []rune{',', ';', '\t', '|'} {
		if c := bytes.Count(line, []byte(string(d))); c > n {
			best, n = d, c
		}
	}
	return best
}

// build trims empty rows/columns and uses the first row as headers when it
// doesn't look like data (no phone number in it). Otherwise headers are
// "Column 1..n".
func build(raw [][]string) Sheet {
	var rows [][]string
	width := 0
	for _, r := range raw {
		for i := range r {
			r[i] = strings.TrimSpace(r[i])
		}
		if strings.Join(r, "") == "" {
			continue
		}
		rows = append(rows, r)
		if len(r) > width {
			width = len(r)
		}
	}
	for i, r := range rows {
		if len(r) < width {
			rows[i] = append(r, make([]string, width-len(r))...)
		}
	}
	var headers []string
	if len(rows) > 0 && !looksLikeData(rows[0]) {
		headers, rows = rows[0], rows[1:]
		for i, h := range headers {
			if h == "" {
				headers[i] = fmt.Sprintf("Column %d", i+1)
			}
		}
	} else {
		for i := 0; i < width; i++ {
			headers = append(headers, fmt.Sprintf("Column %d", i+1))
		}
	}
	s := Sheet{Headers: headers, Total: len(rows)}
	if len(rows) > MaxRows {
		rows = rows[:MaxRows]
	}
	s.Rows = rows
	if s.Rows == nil {
		s.Rows = [][]string{}
	}
	return s
}

func looksLikeData(row []string) bool {
	for _, c := range row {
		digits := 0
		for _, ch := range c {
			if ch >= '0' && ch <= '9' {
				digits++
			}
		}
		if digits >= 7 {
			return true
		}
	}
	return false
}
