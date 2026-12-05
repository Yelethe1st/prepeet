package telemetry

import (
	"context"
	"net"
	"sync/atomic"
	"testing"
	"time"

	metricscollector "go.opentelemetry.io/proto/otlp/collector/metrics/v1"
	tracecollector "go.opentelemetry.io/proto/otlp/collector/trace/v1"
	"google.golang.org/grpc"
)

// T-21: a clean shutdown flushes and reports no error.
//
// Every process logged "telemetry did not flush: gRPC exporter is shutdown"
// on every exit. The providers own their exporters and shut them down as part
// of their own shutdown, flushing on the way; shutting the exporters down a
// second time afterwards was what failed. A shutdown error on every exit is an
// alarm that has stopped meaning anything, so a real failure to flush would
// have read exactly the same.

// collector is the smallest OTLP receiver: it accepts what it is sent and
// counts the requests, so a test can see that the shutdown flushed.
type collector struct {
	tracecollector.UnimplementedTraceServiceServer
	metricscollector.UnimplementedMetricsServiceServer
	traces, metrics atomic.Int32
}

func (c *collector) Export(context.Context, *tracecollector.ExportTraceServiceRequest) (*tracecollector.ExportTraceServiceResponse, error) {
	c.traces.Add(1)
	return &tracecollector.ExportTraceServiceResponse{}, nil
}

type metricsReceiver struct{ *collector }

func (m metricsReceiver) Export(context.Context, *metricscollector.ExportMetricsServiceRequest) (*metricscollector.ExportMetricsServiceResponse, error) {
	m.metrics.Add(1)
	return &metricscollector.ExportMetricsServiceResponse{}, nil
}

func listeningCollector(t *testing.T) (string, *collector) {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	server := grpc.NewServer()
	received := &collector{}
	tracecollector.RegisterTraceServiceServer(server, received)
	metricscollector.RegisterMetricsServiceServer(server, metricsReceiver{received})
	go func() { _ = server.Serve(listener) }()
	t.Cleanup(server.Stop)
	return listener.Addr().String(), received
}

func TestACleanShutdownFlushesAndReportsNoError(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	address, received := listeningCollector(t)

	shutdown, err := Setup(ctx, Config{
		ServiceName: "prepeet-test", Environment: "test",
		Endpoint: address, SampleRatio: 1,
	})
	if err != nil {
		t.Fatalf("setup: %v", err)
	}
	// One span, so there is something buffered for the shutdown to flush.
	_, span := Tracer("shutdown-test").Start(ctx, "work")
	span.End()

	if err := shutdown(ctx); err != nil {
		t.Fatalf("shutdown reported %v; a clean shutdown must report nothing", err)
	}
	if received.traces.Load() == 0 {
		t.Fatal("the buffered span never reached the collector: the shutdown did not flush")
	}
}
