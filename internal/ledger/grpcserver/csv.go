package grpcserver

import (
	"context"

	"cashcraft/api/pb"
)

func (s *Server) ExportCSV(ctx context.Context, in *pb.User) (*pb.CSVFile, error) {
	data, err := s.s.ExportCSV(ctx, in.UserId)
	if err != nil {
		return nil, err
	}
	return &pb.CSVFile{Content: data}, nil
}

func (s *Server) ImportCSV(ctx context.Context, in *pb.ImportCSVRequest) (*pb.ImportCSVResult, error) {
	result, err := s.s.ImportCSV(ctx, in.UserId, in.Content)
	if err != nil {
		return nil, err
	}
	out := &pb.ImportCSVResult{Imported: int32(result.Imported), Interrupted: result.Interrupted}
	for _, p := range result.Errors {
		out.Errors = append(out.Errors, &pb.CSVRowError{Row: int32(p.Row), Message: p.Message})
	}
	return out, nil
}
