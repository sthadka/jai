package output

import (
	"encoding/csv"
	"io"
	"strings"
)

// WriteCSV streams RFC 4180 CSV (header + rows) directly to w.
func WriteCSV(w io.Writer, columns []string, rows [][]interface{}) error {
	cw := csv.NewWriter(w)
	if err := cw.Write(columns); err != nil {
		return err
	}
	strRow := make([]string, len(columns))
	for _, row := range rows {
		if len(strRow) != len(row) {
			strRow = make([]string, len(row))
		}
		for i, val := range row {
			strRow[i] = ValueStr(val)
		}
		if err := cw.Write(strRow); err != nil {
			return err
		}
	}
	cw.Flush()
	return cw.Error()
}

// CSV returns a CSV-formatted string (RFC 4180 compliant) with header and data rows.
func CSV(columns []string, rows [][]interface{}) string {
	var buf strings.Builder
	if err := WriteCSV(&buf, columns, rows); err != nil {
		return ""
	}
	return buf.String()
}

// WriteTSV streams tab-separated values directly to w.
func WriteTSV(w io.Writer, columns []string, rows [][]interface{}) error {
	for i, col := range columns {
		if i > 0 {
			if _, err := io.WriteString(w, "\t"); err != nil {
				return err
			}
		}
		if _, err := io.WriteString(w, escapeTSV(col)); err != nil {
			return err
		}
	}
	if _, err := io.WriteString(w, "\n"); err != nil {
		return err
	}
	for _, row := range rows {
		for i, val := range row {
			if i > 0 {
				if _, err := io.WriteString(w, "\t"); err != nil {
					return err
				}
			}
			if _, err := io.WriteString(w, escapeTSV(ValueStr(val))); err != nil {
				return err
			}
		}
		if _, err := io.WriteString(w, "\n"); err != nil {
			return err
		}
	}
	return nil
}

// TSV returns a tab-separated values string with header and data rows.
// Tabs and newlines within values are replaced with spaces.
func TSV(columns []string, rows [][]interface{}) string {
	var buf strings.Builder
	_ = WriteTSV(&buf, columns, rows)
	return buf.String()
}

// escapeTSV replaces tabs and newlines with spaces for TSV format.
func escapeTSV(s string) string {
	s = strings.ReplaceAll(s, "\t", " ")
	s = strings.ReplaceAll(s, "\n", " ")
	s = strings.ReplaceAll(s, "\r", " ")
	return s
}

// Markdown returns a GitHub-flavored Markdown pipe table.
func Markdown(columns []string, rows [][]interface{}) string {
	var buf strings.Builder

	// Write header.
	buf.WriteString("| ")
	for i, col := range columns {
		if i > 0 {
			buf.WriteString(" | ")
		}
		buf.WriteString(escapeMD(col))
	}
	buf.WriteString(" |\n")

	// Write separator row.
	buf.WriteString("|")
	for i := 0; i < len(columns); i++ {
		buf.WriteString(" --- |")
	}
	buf.WriteByte('\n')

	// Write data rows.
	for _, row := range rows {
		buf.WriteString("| ")
		for i, val := range row {
			if i > 0 {
				buf.WriteString(" | ")
			}
			buf.WriteString(escapeMD(ValueStr(val)))
		}
		buf.WriteString(" |\n")
	}

	return buf.String()
}

// escapeMD escapes pipes and newlines for Markdown table format.
func escapeMD(s string) string {
	s = strings.ReplaceAll(s, "|", "\\|")
	s = strings.ReplaceAll(s, "\n", " ")
	s = strings.ReplaceAll(s, "\r", " ")
	return s
}
