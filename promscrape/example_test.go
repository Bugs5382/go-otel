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
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"

	gootel "github.com/Bugs5382/go-otel"
	"github.com/Bugs5382/go-otel/promscrape"
)

// Example serves /metrics next to the OTLP export, which stays off while the
// endpoint variable is empty.
func Example() {
	ctx := context.Background()

	scrape, metrics, err := promscrape.New()
	if err != nil {
		fmt.Println(err)
		return
	}
	shutdown, err := gootel.InitWithOptions(ctx, "my-service", os.Getenv("OTEL_EXPORTER_OTLP_ENDPOINT"), scrape)
	if err != nil {
		fmt.Println(err)
		return
	}
	defer func() { _ = shutdown(ctx) }()

	mux := http.NewServeMux()
	mux.Handle("GET /metrics", metrics)

	// Create instruments after Init.
	gootel.NewGauge("queue.depth", "Jobs waiting.", "").Set(ctx, 3)

	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	for line := range strings.Lines(rec.Body.String()) {
		if strings.HasPrefix(line, "# HELP queue_depth") {
			fmt.Print(line)
		}
	}
	// Output: # HELP queue_depth Jobs waiting.
}
