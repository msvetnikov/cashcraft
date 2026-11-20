package grpcserver

import (
	"context"
	"errors"
	"log/slog"
	"strings"

	"cashcraft/api/pb"
	"cashcraft/internal/ledger"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type Server struct {
	pb.UnimplementedLedgerServiceServer
	s *ledger.Service
}

func New(s *ledger.Service) *Server { return &Server{s: s} }

// Only the gateway can reach this server in the Compose network. It supplies
// user_id from the verified JWT, independently of HTTP request fields.
func Interceptor(ctx context.Context, req any, info *grpc.UnaryServerInfo, handler grpc.UnaryHandler) (any, error) {
	scoped, ok := req.(interface{ GetUserId() string })
	if !ok || strings.TrimSpace(scoped.GetUserId()) == "" {
		return nil, status.Error(codes.InvalidArgument, "user_id is required")
	}
	response, err := handler(ctx, req)
	switch {
	case err == nil:
		return response, nil
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		return nil, status.FromContextError(err).Err()
	case errors.Is(err, ledger.ErrCSVTooLarge):
		return nil, status.Error(codes.ResourceExhausted, err.Error())
	case errors.Is(err, ledger.ErrInvalid):
		return nil, status.Error(codes.InvalidArgument, err.Error())
	case errors.Is(err, ledger.ErrBudget):
		return nil, status.Error(codes.FailedPrecondition, err.Error())
	case errors.Is(err, ledger.ErrMissing):
		return nil, status.Error(codes.NotFound, err.Error())
	default:
		slog.Error("ledger request failed", "method", info.FullMethod, "error", err)
		return nil, status.Error(codes.Internal, "ledger operation failed")
	}
}

func toTransaction(t ledger.Transaction) *pb.Transaction {
	return &pb.Transaction{Id: t.ID, AmountCents: t.AmountCents, Category: t.Category, Description: t.Description, Date: t.Date}
}

func (s *Server) saveTransaction(ctx context.Context, in *pb.TransactionInput) (*pb.Transaction, error) {
	t, err := s.s.SaveTransaction(ctx, in.UserId, ledger.Transaction{ID: in.Id, AmountCents: in.AmountCents, Category: in.Category, Description: in.Description, Date: in.Date})
	return toTransaction(t), err
}

func (s *Server) CreateTransaction(ctx context.Context, in *pb.TransactionInput) (*pb.Transaction, error) {
	if in.Id != 0 {
		return nil, ledger.ErrInvalid
	}
	return s.saveTransaction(ctx, in)
}

func (s *Server) UpdateTransaction(ctx context.Context, in *pb.TransactionInput) (*pb.Transaction, error) {
	if in.Id <= 0 {
		return nil, ledger.ErrInvalid
	}
	return s.saveTransaction(ctx, in)
}

func (s *Server) GetTransaction(ctx context.Context, in *pb.ResourceID) (*pb.Transaction, error) {
	if in.Id <= 0 {
		return nil, ledger.ErrInvalid
	}
	t, err := s.s.Transaction(ctx, in.UserId, in.Id)
	return toTransaction(t), err
}

func (s *Server) DeleteTransaction(ctx context.Context, in *pb.ResourceID) (*pb.Empty, error) {
	if in.Id <= 0 {
		return nil, ledger.ErrInvalid
	}
	return &pb.Empty{}, s.s.DeleteTransaction(ctx, in.UserId, in.Id)
}

func (s *Server) ListTransactions(ctx context.Context, in *pb.User) (*pb.Transactions, error) {
	rows, err := s.s.Transactions(ctx, in.UserId)
	if err != nil {
		return nil, err
	}
	out := &pb.Transactions{}
	for _, t := range rows {
		out.Items = append(out.Items, toTransaction(t))
	}
	return out, nil
}

func toBudget(b ledger.Budget) *pb.Budget {
	return &pb.Budget{Category: b.Category, LimitCents: b.LimitCents}
}

func (s *Server) SetBudget(ctx context.Context, in *pb.BudgetInput) (*pb.Budget, error) {
	b, err := s.s.SaveBudget(ctx, in.UserId, ledger.Budget{Category: in.Category, LimitCents: in.LimitCents})
	return toBudget(b), err
}

func (s *Server) GetBudget(ctx context.Context, in *pb.CategoryID) (*pb.Budget, error) {
	b, err := s.s.Budget(ctx, in.UserId, in.Category)
	return toBudget(b), err
}

func (s *Server) ListBudgets(ctx context.Context, in *pb.User) (*pb.Budgets, error) {
	rows, err := s.s.Budgets(ctx, in.UserId)
	if err != nil {
		return nil, err
	}
	out := &pb.Budgets{}
	for _, b := range rows {
		out.Items = append(out.Items, toBudget(b))
	}
	return out, nil
}

func (s *Server) DeleteBudget(ctx context.Context, in *pb.CategoryID) (*pb.Empty, error) {
	return &pb.Empty{}, s.s.DeleteBudget(ctx, in.UserId, in.Category)
}

func (s *Server) GetReportSummary(ctx context.Context, in *pb.Period) (*pb.Summary, error) {
	report, err := s.s.Summary(ctx, in.UserId, in.From, in.To)
	if err != nil {
		return nil, err
	}
	out := &pb.Summary{TotalCents: report.TotalCents}
	for _, c := range report.Categories {
		out.Categories = append(out.Categories, &pb.CategorySummary{Category: c.Category, SpentCents: c.SpentCents, LimitCents: c.LimitCents, BudgetPercent: c.BudgetPercent})
	}
	return out, nil
}
