package gateway

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"cashcraft/api/pb"
	"cashcraft/internal/security"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

const secret = "a-long-secret-used-for-handler-tests-only"

type testLedger struct {
	pb.LedgerServiceClient
	created []*pb.TransactionInput
}

func (l *testLedger) CreateTransaction(_ context.Context, t *pb.TransactionInput, _ ...grpc.CallOption) (*pb.Transaction, error) {
	if t.AmountCents > 5000 {
		return nil, status.Error(codes.FailedPrecondition, "budget exceeded")
	}
	l.created = append(l.created, t)
	return &pb.Transaction{Id: 1, AmountCents: t.AmountCents, Category: t.Category, Description: t.Description, Date: t.Date}, nil
}

func (l *testLedger) ImportCSV(_ context.Context, in *pb.ImportCSVRequest, _ ...grpc.CallOption) (*pb.ImportCSVResult, error) {
	if in.UserId != "user-123" || string(in.Content) != "example" {
		return nil, status.Error(codes.Internal, "unexpected CSV request")
	}
	return &pb.ImportCSVResult{Imported: 1, Errors: []*pb.CSVRowError{{Row: 3, Message: "invalid date"}}}, nil
}

func request(t *testing.T, h http.Handler, method, path, body string, authorized bool) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if authorized {
		token, err := security.Issue("user-123", secret, time.Hour)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer "+token)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	return w
}

func TestTransactionHandler(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		auth       bool
		code       int
		problem    string
	}{
		{"anonymous", `{}`, false, 401, "unauthenticated"},
		{"malformed", `{"amount_cents":`, true, 400, "invalid_argument"},
		{"injected user", `{"user_id":"other"}`, true, 400, "invalid_argument"},
		{"invalid date", `{"category":"Food","amount_cents":5,"date":"2026-02-30"}`, true, 400, "invalid_argument"},
		{"fraction", `{"category":"Food","amount_cents":5.7,"date":"2026-11-02"}`, true, 400, "invalid_argument"},
		{"over budget", `{"category":"Food","amount_cents":6000,"date":"2026-11-01"}`, true, 409, "conflict"},
		{"valid", `{"category":"Food","amount_cents":500,"date":"2026-11-01"}`, true, 201, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ledger := new(testLedger)
			w := request(t, New(nil, ledger, secret), "POST", "/api/transactions", tc.body, tc.auth)
			if w.Code != tc.code {
				t.Fatalf("status %d, body %s", w.Code, w.Body)
			}
			if tc.problem != "" {
				var problem struct {
					Error struct{ Code, Message string }
				}
				if json.Unmarshal(w.Body.Bytes(), &problem) != nil || problem.Error.Code != tc.problem || problem.Error.Message == "" {
					t.Fatalf("unexpected body %s", w.Body)
				}
				if len(ledger.created) != 0 {
					t.Fatal("invalid request saved")
				}
			} else if len(ledger.created) != 1 || ledger.created[0].UserId != "user-123" || !strings.Contains(w.Body.String(), `"amount_cents":500`) {
				t.Fatalf("unexpected response %s or tenant", w.Body)
			}
		})
	}
}

func TestCSVProxy(t *testing.T) {
	h := New(nil, new(testLedger), secret)
	w := request(t, h, "POST", "/api/transactions/import.csv", "example", true)
	var result struct {
		Imported int
		Errors   []rowError
	}
	if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if w.Code != 200 || result.Imported != 1 || len(result.Errors) != 1 || result.Errors[0].Row != 3 {
		t.Fatalf("unexpected import response: %s", w.Body)
	}
}

func TestReportDateOrder(t *testing.T) {
	w := request(t, New(nil, nil, secret), "GET", "/api/reports/summary?from=2026-03-01&to=2026-02-01", "", true)
	if w.Code != 400 {
		t.Fatalf("reversed period: status %d", w.Code)
	}
}
