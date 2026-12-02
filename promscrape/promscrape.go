// Package promscrape serves the metrics of a go-otel Init for Prometheus to
// scrape. It is a package of its own so that only a service that imports it
// builds the Prometheus libraries in.
//
//	scrape, handler, err := promscrape.New()
//	// ...
//	shutdown, err := otel.InitWithOptions(ctx, "my-service", endpoint, scrape)
//	// ...
//	mux.Handle("GET /metrics", handler)
//
// A scrape carries instruments, their data point attributes and the name,
// version and schema URL of their instrumentation scope. It never carries the
// resource (there is no target_info; Prometheus names the target with its own
// job and instance labels) or instrumentation scope attributes, because the
// go-otel resource filter and scope clearing work on the OTLP export, and a
// scrape must not be a way around them. Two scopes that differ only by their
// attributes therefore end up as the same series: give them different names.
package promscrape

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
	"fmt"
	"net/http"
	"slices"
	"strings"

	gootel "github.com/Bugs5382/go-otel"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	dto "github.com/prometheus/client_model/go"
	"github.com/prometheus/otlptranslator"
	otelprom "go.opentelemetry.io/otel/exporters/prometheus"
)

const scopeLabelPrefix = "otel_scope_"

// New builds a scrape endpoint: the option makes go-otel's InitWithOptions feed
// it, with or without an OTLP endpoint, and the handler answers the scrape.
// Metric names follow the Prometheus conventions, so a counter orders.placed is
// orders_placed_total and a histogram in "s" ends in _seconds. The Go runtime
// and process collectors aren't included.
//
// Each call has its own registry and serves one Init: pass the option once.
// Before that Init and after its shutdown the handler has no instruments to
// report. The metric filter options apply to the scrape as they do to the
// export. The handler has no authentication, so serve it where only the scraper
// can reach it.
func New() (gootel.Option, http.Handler, error) {
	registry := prometheus.NewRegistry()
	exporter, err := otelprom.New(
		otelprom.WithRegisterer(registry),
		otelprom.WithTranslationStrategy(otlptranslator.UnderscoreEscapingWithSuffixes),
		otelprom.WithoutTargetInfo(),
	)
	if err != nil {
		return nil, nil, fmt.Errorf("create prometheus exporter: %w", err)
	}
	return gootel.WithMetricReader(exporter), promhttp.HandlerFor(withoutScopeAttributes(registry), promhttp.HandlerOpts{}), nil
}

// withoutScopeAttributes removes the labels the exporter makes from scope
// attributes. The exporter can only drop all scope labels, and without the
// scope name two libraries using one instrument name would fail the scrape.
func withoutScopeAttributes(next prometheus.Gatherer) prometheus.Gatherer {
	return prometheus.GathererFunc(func() ([]*dto.MetricFamily, error) {
		families, err := next.Gather()
		for _, family := range families {
			for _, m := range family.Metric {
				m.Label = slices.DeleteFunc(m.Label, isScopeAttribute)
			}
		}
		return families, err
	})
}

func isScopeAttribute(label *dto.LabelPair) bool {
	switch name := label.GetName(); name {
	case scopeLabelPrefix + "name", scopeLabelPrefix + "version", scopeLabelPrefix + "schema_url":
		return false
	default:
		return strings.HasPrefix(name, scopeLabelPrefix)
	}
}
