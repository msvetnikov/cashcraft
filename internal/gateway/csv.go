package gateway

import (
	"errors"
	"io"
	"net/http"

	"cashcraft/api/pb"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func (s *Server) exportCSV(w http.ResponseWriter, r *http.Request, user string) error {
	file, err := s.ledger.ExportCSV(r.Context(), &pb.User{UserId: user})
	if err != nil {
		return err
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="transactions.csv"`)
	_, _ = w.Write(file.Content)
	return nil
}

type rowError struct {
	Row     int32  `json:"row"`
	Message string `json:"message"`
}

func (s *Server) importCSV(w http.ResponseWriter, r *http.Request, user string) error {
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 2<<20))
	if err != nil {
		var large *http.MaxBytesError
		if errors.As(err, &large) {
			return status.Error(codes.ResourceExhausted, "CSV exceeds 2 MiB")
		}
		return bad("could not read CSV")
	}
	result, err := s.ledger.ImportCSV(r.Context(), &pb.ImportCSVRequest{UserId: user, Content: data})
	if err != nil {
		return err
	}
	problems := make([]rowError, 0, len(result.Errors))
	for _, p := range result.Errors {
		problems = append(problems, rowError{p.Row, p.Message})
	}
	response := map[string]any{"imported": result.Imported, "errors": problems}
	code := http.StatusOK
	if result.Interrupted {
		code = http.StatusServiceUnavailable
		response["error"] = map[string]string{"code": "unavailable", "message": "import interrupted"}
	}
	writeJSON(w, code, response)
	return nil
}
