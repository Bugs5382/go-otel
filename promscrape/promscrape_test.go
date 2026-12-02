package promscrape_test

/*
MIT License

Copyright (c) 2026 Shane

Permission is hereby granted, free of charge, to any person obtaining a copy
of this software and associated documentation files (the "Software"), to deal
in the Software without restriction, including without limitation the rights
to use, copy, modify, merge, publish, distribute, sublicense, and/or sell
copies of the Software, and to permit persons to whom the Software is
furnished to do so, subject to the following conditions:

The above copyright notice and this permission notice shall be included in all
copies or substantial portions of the Software.

THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR
IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY,
FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE
AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER
LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING FROM,
OUT OF OR IN CONNECTION WITH THE USE OR PERFORMANCE OF THIS SOFTWARE.
*/

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	gootel "github.com/Bugs5382/go-otel"
	"github.com/Bugs5382/go-otel/promscrape"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
	colmetricpb "go.opentelemetry.io/proto/otlp/collector/metrics/v1"
	"google.golang.org/grpc"
)

// start runs an Init with a fresh scrape endpoint and returns its handler.
func start(t *testing.T, endpoint string, opts ...gootel.Option) http.Handler {
	t.Helper()
	scrape, handler, err := promscrape.New()
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	t.Setenv("OTEL_EXPORTER_OTLP_TIMEOUT", "500")
	shutdown, err := gootel.InitWithOptions(context.Background(), "test-service", endpoint, append(opts, scrape)...)
	if err != nil {
		t.Fatalf("InitWithOptions: %v", err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		_ = shutdown(ctx)
	})
	return handler
}

func get(t *testing.T, handler http.Handler) string {
	t.Helper()
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("scrape status %d: %s", rec.Code, rec.Body)
	}
	return rec.Body.String()
}

// series returns the sample line of the one series called name.
func series(t *testing.T, body, name string) string {
	t.Helper()
	for line := range strings.Lines(body) {
		if strings.HasPrefix(line, name+"{") {
			return strings.TrimSpace(line)
		}
	}
	t.Fatalf("no series %q in scrape:\n%s", name, body)
	return ""
}

func TestScrapeWithoutEndpoint(t *testing.T) {
	handler := start(t, "")
	ctx := context.Background()

	gootel.NewCounter("orders.placed", "Orders placed.").Add(ctx, 3, gootel.KV("outcome", "ok"))
	gootel.NewGauge("queue.depth", "Queue depth.", "").Set(ctx, 7)
	gootel.NewHistogram("query.duration", "Query duration.", "s").Record(ctx, 0.5)

	body := get(t, handler)
	for name, value := range map[string]string{"orders_placed_total": " 3", "queue_depth": " 7", "query_duration_seconds_sum": " 0.5"} {
		if line := series(t, body, name); !strings.HasSuffix(line, value) {
			t.Errorf("%s = %q, want value%s", name, line, value)
		}
	}
	if line := series(t, body, "orders_placed_total"); !strings.Contains(line, `outcome="ok"`) {
		t.Errorf("attribute label missing: %q", line)
	}
}

type metricCollector struct {
	colmetricpb.UnimplementedMetricsServiceServer
	batches atomic.Int64
}

func (c *metricCollector) Export(context.Context, *colmetricpb.ExportMetricsServiceRequest) (*colmetricpb.ExportMetricsServiceResponse, error) {
	c.batches.Add(1)
	return &colmetricpb.ExportMetricsServiceResponse{}, nil
}

func TestScrapeNextToOTLPExport(t *testing.T) {
	lis, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	collector := &metricCollector{}
	srv := grpc.NewServer()
	colmetricpb.RegisterMetricsServiceServer(srv, collector)
	go func() { _ = srv.Serve(lis) }()
	t.Cleanup(srv.Stop)

	handler := start(t, lis.Addr().String())
	gootel.NewCounter("both.count", "Count.").Add(context.Background(), 1)

	series(t, get(t, handler), "both_count_total")
	flusher, ok := otel.GetMeterProvider().(interface{ ForceFlush(context.Context) error })
	if !ok {
		t.Fatalf("meter provider %T cannot flush", otel.GetMeterProvider())
	}
	if err := flusher.ForceFlush(context.Background()); err != nil {
		t.Fatalf("flush: %v", err)
	}
	if collector.batches.Load() == 0 {
		t.Fatal("the collector got no metrics")
	}
}

// emitCanaries records a canary as a data point attribute and as an
// instrumentation scope attribute.
func emitCanaries(t *testing.T) {
	t.Helper()
	meter := otel.Meter("canary", metric.WithInstrumentationAttributes(attribute.String("tenant", "CANARY-SCOPE")))
	counter, err := meter.Int64Counter("canary.count")
	if err != nil {
		t.Fatalf("counter: %v", err)
	}
	counter.Add(context.Background(), 1, metric.WithAttributes(attribute.String("input", "CANARY-POINT")))
}

func TestScrapeCarriesNoResourceOrScopeAttributes(t *testing.T) {
	t.Setenv("OTEL_RESOURCE_ATTRIBUTES", "deployment.note=CANARY-RESOURCE")
	handler := start(t, "")
	emitCanaries(t)

	body := get(t, handler)
	if !strings.Contains(body, "CANARY-POINT") {
		t.Errorf("data point attribute missing:\n%s", body)
	}
	for _, absent := range []string{"CANARY-RESOURCE", "CANARY-SCOPE", "target_info"} {
		if strings.Contains(body, absent) {
			t.Errorf("scrape carries %s:\n%s", absent, body)
		}
	}
	if line := series(t, body, "canary_count_total"); !strings.Contains(line, `otel_scope_name="canary"`) {
		t.Errorf("scope name label missing: %q", line)
	}
}

func TestScrapeHonoursTheMetricFilter(t *testing.T) {
	handler := start(t, "", gootel.WithTelemetryFilter(true))
	t.Cleanup(func() { _, _ = gootel.Init(context.Background(), "reset", "") })
	emitCanaries(t)

	body := get(t, handler)
	series(t, body, "canary_count_total")
	if strings.Contains(body, "CANARY") {
		t.Errorf("filtered scrape carries a canary:\n%s", body)
	}
}

// The Metrics middleware and other instrumentation can use one instrument name
// under different scopes, which must not fail the scrape.
func TestScrapeKeepsScopesApart(t *testing.T) {
	handler := start(t, "")
	for _, scope := range []string{"first", "second"} {
		counter, err := otel.Meter(scope).Int64Counter("shared.count")
		if err != nil {
			t.Fatalf("counter: %v", err)
		}
		counter.Add(context.Background(), 1)
	}

	if got := strings.Count(get(t, handler), "\nshared_count_total{"); got != 2 {
		t.Fatalf("got %d series, want one per scope", got)
	}
}
