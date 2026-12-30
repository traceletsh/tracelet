package otlp

import (
	"context"
	"log/slog"
	"net"
	"testing"
	"time"

	collogspb "go.opentelemetry.io/proto/otlp/collector/logs/v1"
	colmetricspb "go.opentelemetry.io/proto/otlp/collector/metrics/v1"
	coltracepb "go.opentelemetry.io/proto/otlp/collector/trace/v1"
	"google.golang.org/genproto/googleapis/rpc/errdetails"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/encoding/gzip"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/grpc/test/bufconn"

	"github.com/traceletsh/tracelet/internal/queue"
)

func dial(t *testing.T, h *harness) *grpc.ClientConn {
	t.Helper()
	ln := bufconn.Listen(1 << 20)
	s := h.handler.GRPC()
	go func() { _ = s.Serve(ln) }()
	t.Cleanup(s.Stop)
	conn, err := grpc.NewClient("passthrough:///otlp",
		grpc.WithContextDialer(func(ctx context.Context, _ string) (net.Conn, error) { return ln.DialContext(ctx) }),
		grpc.WithTransportCredentials(insecure.NewCredentials()),
	)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	return conn
}

func withKey(t *testing.T, key string) context.Context {
	if key == "" {
		return t.Context()
	}
	return metadata.AppendToOutgoingContext(t.Context(), "x-tracelet-key", key)
}

func request(t *testing.T, name string) *coltracepb.ExportTraceServiceRequest {
	return &coltracepb.ExportTraceServiceRequest{ResourceSpans: fixture(t, name).GetResourceSpans()}
}

func TestGRPCTraces(t *testing.T) {
	h := newHarness(t, 0)
	client := coltracepb.NewTraceServiceClient(dial(t, h))
	resp, err := client.Export(withKey(t, "good"), request(t, "python"), grpc.UseCompressor(gzip.Name))
	if err != nil || resp.GetPartialSuccess() != nil {
		t.Fatalf("export = %v, %v", resp, err)
	}
	if len(h.spans.spans) != 5 || h.spans.spans[0].ProjectID != 7 || len(h.queue.events) != 2 {
		t.Fatalf("spans %d, events %d", len(h.spans.spans), len(h.queue.events))
	}

	h = newHarness(t, 2)
	client = coltracepb.NewTraceServiceClient(dial(t, h))
	resp, err = client.Export(withKey(t, "good"), request(t, "java"))
	if err != nil || resp.GetPartialSuccess().GetRejectedSpans() != 4 || len(h.spans.spans) != 2 {
		t.Errorf("partial success = %v, %v", resp, err)
	}
}

func TestGRPCFailures(t *testing.T) {
	h := newHarness(t, 0)
	conn := dial(t, h)
	client := coltracepb.NewTraceServiceClient(conn)
	for key, want := range map[string]codes.Code{"": codes.Unauthenticated, "nope": codes.PermissionDenied, "off": codes.PermissionDenied} {
		if _, err := client.Export(withKey(t, key), request(t, "node")); status.Code(err) != want {
			t.Errorf("key %q: %v", key, err)
		}
	}
	if _, err := collogspb.NewLogsServiceClient(conn).Export(withKey(t, ""), &collogspb.ExportLogsServiceRequest{}); status.Code(err) != codes.Unauthenticated {
		t.Errorf("logs without a key: %v", err)
	}

	h.spans.err = queue.ErrFull
	_, err := client.Export(withKey(t, "good"), request(t, "node"))
	st := status.Convert(err)
	if st.Code() != codes.ResourceExhausted || len(st.Details()) != 1 {
		t.Fatalf("busy: %v", err)
	}
	if info, ok := st.Details()[0].(*errdetails.RetryInfo); !ok || info.GetRetryDelay().AsDuration() != time.Second {
		t.Errorf("retry info = %v", st.Details())
	}
}

func TestGRPCOtherSignals(t *testing.T) {
	conn := dial(t, newHarness(t, 0))
	if _, err := collogspb.NewLogsServiceClient(conn).Export(withKey(t, "good"), &collogspb.ExportLogsServiceRequest{}); err != nil {
		t.Errorf("logs: %v", err)
	}
	if _, err := colmetricspb.NewMetricsServiceClient(conn).Export(withKey(t, "good"), &colmetricspb.ExportMetricsServiceRequest{}); err != nil {
		t.Errorf("metrics: %v", err)
	}
}

func TestServeGRPC(t *testing.T) {
	h := newHarness(t, 0)
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() {
		done <- ServeGRPC(ctx, h.handler.GRPC(), "127.0.0.1:0", time.Second, slog.New(slog.DiscardHandler))
	}()
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Errorf("serve = %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("did not stop")
	}
}
