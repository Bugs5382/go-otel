package otel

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
	"testing"

	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
)

func collectedSum(t *testing.T, reader *sdkmetric.ManualReader, name string) metricdata.Sum[int64] {
	t.Helper()
	m := findMetric(t, reader, name)
	sum, ok := m.Data.(metricdata.Sum[int64])
	if !ok || len(sum.DataPoints) != 1 {
		t.Fatalf("metric %q: want one int64 sum point, got %#v", name, m.Data)
	}
	return sum
}

func TestWithMetricReaderWithoutEndpoint(t *testing.T) {
	reader := sdkmetric.NewManualReader()
	initForTest(t, "", WithMetricReader(reader))

	NewCounter("reader.local.count", "counted").Add(context.Background(), 2)

	if got := collectedSum(t, reader, "reader.local.count").DataPoints[0].Value; got != 2 {
		t.Fatalf("value = %d, want 2", got)
	}
}

func TestWithMetricReaderKeepsOTLPExport(t *testing.T) {
	c := &otlpCollector{}
	c.serve(t, "127.0.0.1:0", nil)
	reader := sdkmetric.NewManualReader()
	initForTest(t, c.addr, WithMetricReader(reader))

	emit(t)

	assertDelivered(t, c, ExportState())
	if got := collectedSum(t, reader, "test.export.count").DataPoints[0].Value; got != 1 {
		t.Fatalf("value = %d, want 1", got)
	}
}

func TestMetricFilterCoversMetricReader(t *testing.T) {
	t.Setenv("OTEL_METRICS_EXEMPLAR_FILTER", "always_on")
	collector := &otlpCollector{}
	collector.serve(t, "127.0.0.1:0", nil)
	for name, endpoint := range map[string]string{"without endpoint": "", "with endpoint": collector.addr} {
		t.Run(name, func(t *testing.T) {
			resetTelemetry(t)
			reader := sdkmetric.NewManualReader()
			initForTest(t, endpoint, WithMetricReader(reader), WithMetricAllowAttributes("kept"))

			NewCounter("reader.filtered.count", "counted").Add(context.Background(), 1,
				KV("kept", "ok"), KV("dropped", "CANARY"))

			point := collectedSum(t, reader, "reader.filtered.count").DataPoints[0]
			if _, ok := point.Attributes.Value("dropped"); ok {
				t.Errorf("dropped attribute reached the reader: %v", point.Attributes.ToSlice())
			}
			if _, ok := point.Attributes.Value("kept"); !ok {
				t.Errorf("allowed attribute missing: %v", point.Attributes.ToSlice())
			}
			if len(point.Exemplars) != 0 {
				t.Errorf("exemplars reached the reader: %v", point.Exemplars)
			}
		})
	}
}

func TestGaugeRecords(t *testing.T) {
	reader := installManualReader(t)

	g := Gauge("test.queue.depth", "depth of the test queue", "{item}")
	g.Record(context.Background(), 7)
	g.Record(context.Background(), 4)

	m := findMetric(t, reader, "test.queue.depth")
	if m.Unit != "{item}" || m.Description != "depth of the test queue" {
		t.Fatalf("unit %q, description %q", m.Unit, m.Description)
	}
	gauge, ok := m.Data.(metricdata.Gauge[float64])
	if !ok || len(gauge.DataPoints) != 1 {
		t.Fatalf("want one float64 gauge point, got %#v", m.Data)
	}
	if got := gauge.DataPoints[0].Value; got != 4 {
		t.Fatalf("value = %v, want the last recorded 4", got)
	}
}

func TestNewGaugeSetsWithNeutralAttrs(t *testing.T) {
	reader := installManualReader(t)

	NewGauge("test.neutral.depth", "depth", "").Set(context.Background(), 2.5, KV("queue", "in"))

	gauge, ok := findMetric(t, reader, "test.neutral.depth").Data.(metricdata.Gauge[float64])
	if !ok || len(gauge.DataPoints) != 1 {
		t.Fatalf("want one float64 gauge point, got %#v", gauge)
	}
	point := gauge.DataPoints[0]
	if v, ok := point.Attributes.Value("queue"); !ok || v.AsString() != "in" || point.Value != 2.5 {
		t.Fatalf("point = %v %v", point.Value, point.Attributes.ToSlice())
	}
}
