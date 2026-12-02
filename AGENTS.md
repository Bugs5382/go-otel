# AGENTS.md - go-otel

Guide for AI agents working in this repository. Pair with `CLAUDE.md` (the working agreement and
hook-enforced rules). Keep this file current when the build, layout, or public API changes.

## What this is

A tiny OpenTelemetry bootstrap library for Go services. A single `Init` wires
OTLP/gRPC trace and metric exporters into the global Tracer and Meter providers
over one shared resource, with a Prometheus scrape endpoint in `promscrape`, opt-in filtered log export and default-deny telemetry filters, and the package adds
instrument helpers plus RED HTTP middleware so consumers don't hand-roll setup.

## Using go-otel

The public surface is small and additive; keep it stable:

- `Init(ctx, service, otlpEndpoint) (shutdown func(context.Context) error, err error)` — sets up
  traces and metrics on the same endpoint and installs W3C propagation. The endpoint is a bare
  `host:port` (insecure) or an `http`/`https` URL (plaintext or TLS, by scheme); any other URL
  fails `Init`. The `shutdown` flushes both pipelines. An empty (or all-whitespace) endpoint installs the providers and propagator with
  no exporter, so trace context still propagates while spans are dropped, and metrics too unless a
  reader was added. Existing
  trace-only callers must keep working unchanged.
- `InitWithOptions(ctx, service, otlpEndpoint, opts ...Option)` — `Init` with options; `Init` calls it
  with none. `WithInsecureSkipVerify(bool)` turns off certificate validation on `https` endpoints and
  does nothing on plaintext ones, except that logs stay off whenever it's on.
- `WithMetricReader(sdkmetric.Reader)` — adds a reader to the meter provider, with or without an endpoint.
  The metric filter's views, exemplar rule and cardinality limit come from `meterOptions` and so cover every
  reader; scope attribute clearing and the resource filter are OTLP-only.
- `promscrape.New() (otel.Option, http.Handler, error)` — a Prometheus scrape endpoint on a private
  registry, one per `Init`. It never emits `target_info` or scope attribute labels, so a scrape isn't a way
  around the filters. Keep Prometheus imports inside this package.
- `WithLogs(bool)` and `LogWriter() io.Writer` — opt-in log export over the same endpoint, TLS,
  resource and shutdown flush. `LogWriter` takes JSON lines, is a no-op outside a logs Init, always
  reports success and never blocks. Filters are export-only and default-deny: `WithLogAllowFields`,
  `WithLogClassOnlyFields`, `WithLogDropFields`, `WithLogMinLevel` (`LogLevel`, default info),
  `WithLogRedactPatterns`, `WithLogRedactValues`. No filter may be bypassed: don't install the global
  `LoggerProvider`, and don't let an `otel/log` type into the public API (it isn't stable at this
  version).
- `WithTelemetryFilter(bool)` — turns on every default-deny filter: trace, metric, resource, baggage
  and SDK error redaction. `WithTraceAllowAttributes`, `WithTraceAllowEvents`, `WithTraceAllowSpanNames`
  (`*regexp.Regexp`), `WithMetricAllowAttributes` and `WithResourceAllowAttributes` name what may pass and
  each turns on its own filter, even with nothing named. `WithAttributeValuePattern(name, pattern)` bounds an
  allowed value. `WithBaggage(bool)` and `WithRedactedErrors(bool)` control those two alone. All of them are
  off by default and must stay additive: with none set, `Init` exports what it always has. The redactor is the
  log one, so `WithLogRedactPatterns` and `WithLogRedactValues` apply. Exception events never pass, even named.
- `ExportState() ExportStatus` — `Configured`, plus a `SignalStatus` (`LastSuccess`, `LastErrorAt`,
  `LastError`, `Disabled`) each for `Traces`, `Metrics` and `Logs`. Follows the latest successful `Init`; zero with no
  exporters. `LastError` is redacted text, never the raw error.
- `Counter(name, description string) metric.Int64Counter` and
  `Histogram(name, description, unit string) metric.Float64Histogram` — build instruments off the
  global meter; they panic only on a malformed instrument name (a programming error). Raw-returning;
  kept unchanged for existing callers. `Gauge(name, description, unit string) metric.Float64Gauge` is
  the same for a current value.
- `Metrics(next http.Handler) http.Handler` — RED middleware recording
  `http.server.request.duration` and `http.server.request.count` with HTTP semconv attributes.
  Depends on stdlib `net/http` only.
- Neutral surface, for callers that must never import a raw `go.opentelemetry.io/otel/...` package:
  - `Attr{Key string; Val any}` and `KV(key string, val any) Attr`.
  - `NewCounter(name, description string) CounterMetric` and
    `NewHistogram(name, description, unit string) HistogramMetric` — wrap the same instruments
    `Counter`/`Histogram` build. Named `*Metric`, not `Counter`/`Histogram`, because those names are
    already the raw-returning functions above (a func and a type can't share a name in one package).
    `NewGauge(name, description, unit string) GaugeMetric` does the same over `Gauge`, with `Set`.
  - `GRPCServerStatsHandler() stats.Handler` / `GRPCClientStatsHandler() stats.Handler` — wrap
    `otelgrpc.NewServerHandler`/`NewClientHandler`; the return type is a `google.golang.org/grpc/stats`
    type (gRPC transport, not otel), so a caller wires gRPC instrumentation without an otelgrpc import.

## Layout

- `otel.go` - `Init`/`InitWithOptions`: trace + metric providers (exporting, or local when no
  endpoint), resource, propagation, joined shutdown, options.
- `export.go` - `ExportState`, the exporter wrappers that feed it, and error redaction.
- `logs.go` - `LogWriter`, the log options and the field and level filters.
- `redact.go` - the redactor for exported text.
- `filter.go` - the telemetry filter options, the span exporter wrapper, the metric attribute filter, the
  wire-level resource filter, the propagator and the redacted error handler and internal logger.
- `metrics.go` - `Counter`/`Histogram`/`Gauge` raw instrument helpers, plus the neutral `CounterMetric`/
  `HistogramMetric`/`GaugeMetric` interfaces and `NewCounter`/`NewHistogram`/`NewGauge` constructors that
  wrap them.
- `attr.go` - neutral `Attr`/`KV`, and the internal conversion to `attribute.KeyValue`.
- `grpc.go` - `GRPCServerStatsHandler`/`GRPCClientStatsHandler`, wrapping `otelgrpc`.
- `middleware.go` - `Metrics` RED HTTP middleware.
- `doc.go` - package doc.
- `promscrape/` - the Prometheus scrape endpoint, a separate package so the root never builds in the
  Prometheus libraries.
- `*_test.go` - table-free tests; metrics tests assert via an SDK `ManualReader`, not a collector.
  `export_test.go` runs a real in-process OTLP/gRPC collector, with TLS where it matters, and
  `logs_test.go` uses it for every log filter. `filter_test.go` sends a canary down every path twice:
  unfiltered to prove the path is real, and filtered to prove nothing gets out. Stderr and process exit need
  a second process, so those tests re-run the test binary through `TestChildProcess`.
- `example_test.go` - runnable `Example`/`ExampleGRPCServerStatsHandler` for the neutral surface;
  `promscrape/example_test.go` serves `/metrics`.

## Build, test, lint

- Build: `task build`
- Test: `task test` (no external service required; tests use an in-process manual reader and collector)
- Lint: `task lint` (runs tests, then gofmt check + golangci-lint + yamllint)
- License headers: `task license` (verify) / `task license:fix` (inject)

## Conventions and gotchas

- See `CLAUDE.md` for the branch/commit/PR rules; they are enforced by the git hooks in
  `.claude/hooks` (run `bash .claude/hooks/install.sh` once per clone).
- Open every PR as a draft. CI skips drafts, so run the full checks locally, push once they pass,
  and mark the PR ready when the work is finished; see CLAUDE.md "CI and Actions minutes".
- Keep `Init`'s signature stable — trace-only consumers depend on it. Add capabilities additively.
- Build the resource without a pinned semconv schema URL: the service attributes are schemaless and
  merged over `resource.Default()`, so they inherit the SDK's schema URL. Importing a versioned
  `semconv` package for the resource makes `resource.Merge` fail with `ErrSchemaURLConflict` the
  next time the SDK moves to a newer semconv.
- Filtering the resource before giving it to a provider does nothing: each provider's `WithResource` merges
  `OTEL_RESOURCE_ATTRIBUTES` back in, and a log record has no way to change its resource. Keep that filter on
  the gRPC interceptor, at the wire.
- A metric view moves the attributes it drops into exemplars, so exemplars must stay off wherever the view is on.
- Traces and metrics use separate OTLP exporters (the SDK has no single dual-signal exporter) but
  share one endpoint and one resource, so keep them constructed together in `Init`.
