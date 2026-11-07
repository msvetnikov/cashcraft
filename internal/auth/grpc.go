package auth

import (
	"context"
	"errors"
	"log/slog"

	"cashcraft/api/pb"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type Server struct {
	pb.UnimplementedAuthServiceServer
	Service Service
}

func tokenReply(token string, err error) (*pb.Token, error) {
	switch {
	case err == nil:
		return &pb.Token{AccessToken: token}, nil
	case errors.Is(err, ErrInvalid):
		return nil, status.Error(codes.InvalidArgument, err.Error())
	case errors.Is(err, ErrCredentials):
		return nil, status.Error(codes.Unauthenticated, err.Error())
	case errors.Is(err, ErrRegistered):
		return nil, status.Error(codes.AlreadyExists, err.Error())
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		return nil, status.FromContextError(err).Err()
	default:
		slog.Error("auth operation failed", "kind", "storage or signing error")
		return nil, status.Error(codes.Internal, "account service error")
	}
}

func (s Server) Register(ctx context.Context, req *pb.Credentials) (*pb.Token, error) {
	return tokenReply(s.Service.Register(ctx, req.GetEmail(), req.GetPassword()))
}
func (s Server) Login(ctx context.Context, req *pb.Credentials) (*pb.Token, error) {
	return tokenReply(s.Service.Login(ctx, req.GetEmail(), req.GetPassword()))
}
