// Package grpc exposes CreateUser and GetUser over gRPC.
package grpc

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"time"

	grpclib "google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"

	userv1 "github.com/karncomsci/backend-challenge/gen/user/v1"
	"github.com/karncomsci/backend-challenge/internal/application"
	"github.com/karncomsci/backend-challenge/internal/domain"
)

// UserService is what the gRPC server needs from the User use cases.
type UserService interface {
	Create(ctx context.Context, in application.CreateUserInput) (domain.User, error)
	Get(ctx context.Context, id string) (domain.User, error)
}

// TokenVerifier checks an Access Token and returns the ID of its User.
type TokenVerifier interface {
	VerifyToken(token string) (string, error)
}

// NewServer returns a gRPC server with the user service registered. Every
// call must carry a valid Access Token in the "authorization" metadata.
func NewServer(users UserService, verifier TokenVerifier, logger *slog.Logger) *grpclib.Server {
	server := grpclib.NewServer(grpclib.ChainUnaryInterceptor(logCalls(logger), requireAuth(verifier)))
	userv1.RegisterUserServiceServer(server, &userServer{users: users, logger: logger})
	return server
}

type userServer struct {
	userv1.UnimplementedUserServiceServer
	users  UserService
	logger *slog.Logger
}

func (s *userServer) CreateUser(ctx context.Context, req *userv1.CreateUserRequest) (*userv1.CreateUserResponse, error) {
	user, err := s.users.Create(ctx, application.CreateUserInput{
		Name:     req.GetName(),
		Email:    req.GetEmail(),
		Password: req.GetPassword(),
	})
	if err != nil {
		return nil, s.toStatus("CreateUser", err)
	}
	return &userv1.CreateUserResponse{User: toProto(user)}, nil
}

func (s *userServer) GetUser(ctx context.Context, req *userv1.GetUserRequest) (*userv1.GetUserResponse, error) {
	user, err := s.users.Get(ctx, req.GetId())
	if err != nil {
		return nil, s.toStatus("GetUser", err)
	}
	return &userv1.GetUserResponse{User: toProto(user)}, nil
}

func toProto(u domain.User) *userv1.User {
	return &userv1.User{
		Id:        u.ID,
		Name:      u.Name,
		Email:     u.Email,
		CreatedAt: timestamppb.New(u.CreatedAt),
	}
}

// toStatus is the single place where errors become gRPC status codes.
// Unexpected errors are logged and hidden from the client.
func (s *userServer) toStatus(method string, err error) error {
	var validation *domain.ValidationError
	switch {
	case errors.As(err, &validation):
		return status.Error(codes.InvalidArgument, validation.Error())
	case errors.Is(err, domain.ErrUserNotFound):
		return status.Error(codes.NotFound, err.Error())
	case errors.Is(err, domain.ErrEmailTaken):
		return status.Error(codes.AlreadyExists, err.Error())
	default:
		s.logger.Error("grpc call failed", "method", method, "error", err)
		return status.Error(codes.Internal, "internal server error")
	}
}

// logCalls logs the method, status code, and execution time of every call.
// It never logs metadata or messages: they carry Access Tokens and passwords.
func logCalls(logger *slog.Logger) grpclib.UnaryServerInterceptor {
	return func(ctx context.Context, req any, info *grpclib.UnaryServerInfo, handler grpclib.UnaryHandler) (any, error) {
		start := time.Now()
		resp, err := handler(ctx, req)
		logger.Info("grpc call",
			"method", info.FullMethod,
			"code", status.Code(err).String(),
			"duration", time.Since(start).String(),
		)
		return resp, err
	}
}

// requireAuth rejects calls that lack a valid "authorization: Bearer <token>"
// metadata entry.
func requireAuth(verifier TokenVerifier) grpclib.UnaryServerInterceptor {
	return func(ctx context.Context, req any, _ *grpclib.UnaryServerInfo, handler grpclib.UnaryHandler) (any, error) {
		md, _ := metadata.FromIncomingContext(ctx)
		values := md.Get("authorization")
		if len(values) != 1 {
			return nil, status.Error(codes.Unauthenticated, "missing or invalid access token")
		}
		scheme, token, found := strings.Cut(values[0], " ")
		if !found || !strings.EqualFold(scheme, "Bearer") {
			return nil, status.Error(codes.Unauthenticated, "missing or invalid access token")
		}
		if _, err := verifier.VerifyToken(token); err != nil {
			return nil, status.Error(codes.Unauthenticated, "missing or invalid access token")
		}
		return handler(ctx, req)
	}
}
