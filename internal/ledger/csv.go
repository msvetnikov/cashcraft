package ledger

import (
	"bytes"
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"slices"
	"strconv"
	"strings"
)

var csvHeader = []string{"date", "category", "amount_cents", "description"}
var ErrCSVTooLarge = errors.New("CSV exceeds 2 MiB or 2000 data rows")

type CSVRowError struct {
	Row     int
	Message string
}
type ImportResult struct {
	Imported    int
	Errors      []CSVRowError
	Interrupted bool
}
type csvRow struct {
	line   int
	fields []string
}

func (s *Service) ExportCSV(ctx context.Context, user string) ([]byte, error) {
	items, err := s.Transactions(ctx, user)
	if err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	w := csv.NewWriter(&buf)
	if err := w.Write(csvHeader); err != nil {
		return nil, err
	}
	for _, t := range items {
		err = w.Write([]string{t.Date, t.Category, strconv.FormatInt(t.AmountCents, 10), t.Description})
		if err != nil {
			return nil, err
		}
	}
	w.Flush()
	return buf.Bytes(), w.Error()
}

// Validate the file structure before applying its first row. Quoted descriptions
// may span lines, so diagnostics refer to the first physical line of each record.
func csvRows(data []byte) ([]csvRow, error) {
	if len(data) > 2<<20 {
		return nil, ErrCSVTooLarge
	}
	reader := csv.NewReader(bytes.NewReader(data))
	reader.FieldsPerRecord = -1
	header, err := reader.Read()
	if err == nil && len(header) > 0 {
		header[0] = strings.TrimPrefix(header[0], "\uFEFF")
	}
	if err != nil || !slices.Equal(header, csvHeader) {
		return nil, fmt.Errorf("%w: expected CSV header: %s", ErrInvalid, strings.Join(csvHeader, ","))
	}
	var rows []csvRow
	for {
		fields, err := reader.Read()
		if errors.Is(err, io.EOF) {
			return rows, nil
		}
		if err != nil {
			return nil, fmt.Errorf("%w: %v", ErrInvalid, err)
		}
		if len(rows) == 2000 {
			return nil, ErrCSVTooLarge
		}
		line, _ := reader.FieldPos(0)
		rows = append(rows, csvRow{line, fields})
	}
}

func csvTransaction(fields []string) (Transaction, error) {
	if len(fields) != len(csvHeader) {
		return Transaction{}, fmt.Errorf("%w: expected four fields", ErrInvalid)
	}
	cents, err := strconv.ParseInt(fields[2], 10, 64)
	if err != nil {
		return Transaction{}, fmt.Errorf("%w: amount_cents must be an integer", ErrInvalid)
	}
	return Transaction{Date: fields[0], Category: fields[1], AmountCents: cents, Description: fields[3]}, nil
}

func (s *Service) ImportCSV(ctx context.Context, user string, data []byte) (ImportResult, error) {
	var result ImportResult
	rows, err := csvRows(data)
	if err != nil {
		return result, err
	}
	for i, row := range rows {
		if err := ctx.Err(); err != nil {
			return result, err
		}
		t, err := csvTransaction(row.fields)
		if err == nil {
			_, err = s.SaveTransaction(ctx, user, t)
		}
		if err == nil {
			result.Imported++
			continue
		}
		if errors.Is(err, ErrInvalid) || errors.Is(err, ErrBudget) {
			result.Errors = append(result.Errors, CSVRowError{row.line, err.Error()})
			continue
		}
		slog.Error("CSV import interrupted", "user_id", user, "row", row.line, "error", err)
		result.Interrupted = true
		msg := fmt.Sprintf("service interrupted; check this transaction before retrying. %d subsequent rows skipped", len(rows)-i-1)
		result.Errors = append(result.Errors, CSVRowError{row.line, msg})
		break
	}
	return result, nil
}
