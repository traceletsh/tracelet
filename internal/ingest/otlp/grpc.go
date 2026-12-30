package otlp

import (
	"context"
	"errors"
	"log/slog"
	"math"
	"net"
	"strings"
	"time"

	collogspb "go.opentelemetry.io/proto/otlp/collector/logs/v1"
	colmetricspb "go.opentelemetry.io/proto/otlp/collector/metrics/v1"
	coltracepb "go.opentelemetry.io/proto/otlp/collector/trace/v1"
	"google.golang.org/grpc"
	_ "google.golang.org/grpc/encoding/gzip" // exporters may compress with gzip
	"google.golang.org/grpc/metadata"

	"github.com/traceletsh/tracelet/internal/ingest"
	"github.com/traceletsh/tracelet/internal/store"
)

// GRPC returns a server for OTLP/gRPC's trace, logs and metrics services. Like OTLP/HTTP, it
// accepts metrics without keeping them.
func (h *Handler) GRPC() *grpc.Server {
	s := grpc.NewServer(
		// The limit applies to the decompressed message.
		grpc.MaxRecvMsgSize(int(min(h.Limits.MaxDecompressedSize, math.MaxInt32))),
		grpc.UnaryInterceptor(h.authenticate),
	)
	coltracepb.RegisterTraceServiceServer(s, traceService{h: h})
	collogspb.RegisterLogsServiceServer(s, logsService{h: h})
	colmetricspb.RegisterMetricsServiceServer(s, metricsService{})
	return s
}

type keyContext struct{}

func (h *Handler) authenticate(ctx context.Context, req any, _ *grpc.UnaryServerInfo, handle grpc.UnaryHandler) (any, error) {
	var publicKey string
	if v := metadata.ValueFromIncomingContext(ctx, strings.ToLower(KeyHeader)); len(v) > 0 {
		publicKey = v[0]
	}
	k, err := h.authorize(ctx, publicKey)
	if err != nil {
		return nil, h.grpcError(ctx, err)
	}
	release, ok := h.Gate.EnterTelemetry(ctx)
	if !ok {
		return nil, h.grpcError(ctx, ingest.ErrBusy)
	}
	defer release()
	return handle(context.WithValue(ctx, keyContext{}, k), req)
}

func (h *Handler) grpcError(ctx context.Context, err error) error {
	e := ingest.Refusal(ctx, h.Logger, err)
	if e == nil {
		return ctx.Err()
	}
	return grpcStatus(e).Err()
}

type traceService struct {
	coltracepb.UnimplementedTraceServiceServer
	h *Handler
}

func (s traceService) Export(ctx context.Context, req *coltracepb.ExportTraceServiceRequest) (*coltracepb.ExportTraceServiceResponse, error) {
	key, _ := ctx.Value(keyContext{}).(store.IngestKey)
	partial, err := s.h.exportTraces(ctx, key, req.GetResourceSpans())
	if err != nil {
		return nil, s.h.grpcError(ctx, err)
	}
	return &coltracepb.ExportTraceServiceResponse{PartialSuccess: partial}, nil
}

type logsService struct {
	collogspb.UnimplementedLogsServiceServer
	h *Handler
}

func (s logsService) Export(ctx context.Context, req *collogspb.ExportLogsServiceRequest) (*collogspb.ExportLogsServiceResponse, error) {
	key, _ := ctx.Value(keyContext{}).(store.IngestKey)
	partial, err := s.h.exportLogs(ctx, key, req.GetResourceLogs())
	if err != nil {
		return nil, s.h.grpcError(ctx, err)
	}
	return &collogspb.ExportLogsServiceResponse{PartialSuccess: partial}, nil
}

type metricsService struct {
	colmetricspb.UnimplementedMetricsServiceServer
}

func (metricsService) Export(context.Context, *colmetricspb.ExportMetricsServiceRequest) (*colmetricspb.ExportMetricsServiceResponse, error) {
	return &colmetricspb.ExportMetricsServiceResponse{}, nil
}

// ServeGRPC serves s on addr until ctx ends, then gives exports in flight up to grace to finish.
func ServeGRPC(ctx context.Context, s *grpc.Server, addr string, grace time.Duration, logger *slog.Logger) error {
	var lc net.ListenConfig
	ln, err := lc.Listen(ctx, "tcp", addr)
	if err != nil {
		return err
	}
	logger.Info("otlp grpc server listening", slog.String("addr", ln.Addr().String()))

	errCh := make(chan error, 1)
	go func() { errCh <- s.Serve(ln) }()
	select {
	case err := <-errCh:
		return err
	case <-ctx.Done():
	}

	logger.Info("shutting down otlp grpc server")
	stopped := make(chan struct{})
	go func() {
		s.GracefulStop()
		close(stopped)
	}()
	select {
	case <-stopped:
	case <-time.After(grace):
		s.Stop()
	}
	if err := <-errCh; err != nil && !errors.Is(err, grpc.ErrServerStopped) {
		return err
	}
	return nil
}
