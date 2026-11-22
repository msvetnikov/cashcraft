// Package gateway exposes the public HTTP API and translates requests to gRPC.
package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"time"

	"cashcraft/api/pb"
	"cashcraft/internal/security"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type Server struct {
	auth   pb.AuthServiceClient
	ledger pb.LedgerServiceClient
	secret string
}

type endpoint func(http.ResponseWriter, *http.Request, string) error

type auditWriter struct {
	http.ResponseWriter
	code int
}

func (w *auditWriter) WriteHeader(code int) {
	w.code = code
	w.ResponseWriter.WriteHeader(code)
}

func New(auth pb.AuthServiceClient, ledger pb.LedgerServiceClient, secret string) http.Handler {
	s := &Server{auth, ledger, secret}
	mux := http.NewServeMux()
	ping := func(w http.ResponseWriter, r *http.Request, _ string) error {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
		return nil
	}
	for path, methods := range map[string]map[string]endpoint{
		"/ping":                        {"GET": ping},
		"/auth/register":               {"POST": s.register},
		"/auth/login":                  {"POST": s.login},
		"/api/transactions":            {"GET": s.transactions, "POST": s.createTransaction},
		"/api/transactions/{id}":       {"GET": s.getTransaction, "PUT": s.updateTransaction, "DELETE": s.deleteTransaction},
		"/api/transactions/export.csv": {"GET": s.exportCSV},
		"/api/transactions/import.csv": {"POST": s.importCSV},
		"/api/budgets":                 {"GET": s.budgets, "POST": s.setBudget},
		"/api/budgets/{category}":      {"GET": s.getBudget, "PUT": s.setBudget, "DELETE": s.deleteBudget},
		"/api/reports/summary":         {"GET": s.summary},
	} {
		protected := strings.HasPrefix(path, "/api/")
		mux.HandleFunc(path, s.wrap(func(w http.ResponseWriter, r *http.Request, user string) error {
			if handler, ok := methods[r.Method]; ok {
				return handler(w, r, user)
			}
			var allow []string
			for method := range methods {
				allow = append(allow, method)
			}
			slices.Sort(allow)
			w.Header().Set("Allow", strings.Join(allow, ", "))
			writeJSON(w, 405, map[string]any{"error": map[string]string{"code": "method_not_allowed", "message": "method not allowed"}})
			return nil
		}, protected))
	}
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		writeError(w, status.Error(codes.NotFound, "route not found"))
	})
	return mux
}

func (s *Server) wrap(next endpoint, protected bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		var user string
		var err error
		if protected {
			fields := strings.Fields(r.Header.Get("Authorization"))
			if len(fields) != 2 || !strings.EqualFold(fields[0], "Bearer") {
				err = status.Error(codes.Unauthenticated, "bearer token required")
			} else if user, err = security.Verify(fields[1], s.secret); err != nil {
				err = status.Error(codes.Unauthenticated, "invalid or expired token")
			}
		}
		response := &auditWriter{w, http.StatusOK}
		if err == nil {
			ctx, cancel := context.WithTimeout(r.Context(), 110*time.Second)
			defer cancel()
			err = next(response, r.WithContext(ctx), user)
		}
		if err != nil {
			writeError(response, err)
		}
		slog.Info("http request", "method", r.Method, "route", r.Pattern, "user_id", user, "status", response.code, "duration", time.Since(start))
	}
}

func writeJSON(w http.ResponseWriter, code int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(value)
}

func bad(message string) error { return status.Error(codes.InvalidArgument, message) }

func writeError(w http.ResponseWriter, err error) {
	kind := status.Code(err)
	if errors.Is(err, context.DeadlineExceeded) {
		kind = codes.DeadlineExceeded
	}
	httpCode, key := http.StatusInternalServerError, "internal"
	message := status.Convert(err).Message()
	switch kind {
	case codes.InvalidArgument:
		httpCode, key = 400, "invalid_argument"
	case codes.OutOfRange:
		httpCode, key = 400, "out_of_range"
	case codes.Unauthenticated:
		httpCode, key = 401, "unauthenticated"
		w.Header().Set("WWW-Authenticate", "Bearer")
	case codes.PermissionDenied:
		httpCode, key = 403, "forbidden"
	case codes.NotFound:
		httpCode, key = 404, "not_found"
	case codes.FailedPrecondition, codes.AlreadyExists, codes.Aborted:
		httpCode, key = 409, "conflict"
	case codes.ResourceExhausted:
		httpCode, key = 413, "too_large"
	case codes.Unavailable:
		httpCode, key, message = 503, "unavailable", "service unavailable"
	case codes.DeadlineExceeded:
		httpCode, key, message = 504, "timeout", "service timed out"
	default:
		message = "internal server error"
	}
	writeJSON(w, httpCode, map[string]any{"error": map[string]string{"code": key, "message": message}})
}

func decode(w http.ResponseWriter, r *http.Request, dst any) error {
	reader := http.MaxBytesReader(w, r.Body, 64<<10)
	decoder := json.NewDecoder(reader)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(dst); err != nil {
		var large *http.MaxBytesError
		if errors.As(err, &large) {
			return status.Error(codes.ResourceExhausted, "request body too large")
		}
		return bad("invalid JSON object or field type")
	}
	if err := decoder.Decode(&struct{}{}); err != io.EOF {
		return bad("expected one JSON object")
	}
	return nil
}

func (s *Server) register(w http.ResponseWriter, r *http.Request, _ string) error {
	return s.credentials(w, r, true)
}

func (s *Server) login(w http.ResponseWriter, r *http.Request, _ string) error {
	return s.credentials(w, r, false)
}

func (s *Server) credentials(w http.ResponseWriter, r *http.Request, register bool) error {
	var in struct{ Email, Password string }
	if err := decode(w, r, &in); err != nil {
		return err
	}
	req := &pb.Credentials{Email: in.Email, Password: in.Password}
	var token *pb.Token
	var err error
	code := http.StatusOK
	if register {
		token, err = s.auth.Register(r.Context(), req)
		code = http.StatusCreated
	} else {
		token, err = s.auth.Login(r.Context(), req)
	}
	if err != nil {
		return err
	}
	writeJSON(w, code, map[string]string{"access_token": token.AccessToken})
	return nil
}
