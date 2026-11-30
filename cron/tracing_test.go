package cron

import (
	"context"
	"errors"
	"testing"

	"github.com/slice-soft/ss-keel-core/contracts"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/codes"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace"
)

func withSpans(t *testing.T) *tracetest.InMemoryExporter {
	t.Helper()
	exp := tracetest.NewInMemoryExporter()
	tp := sdktrace.NewTracerProvider(sdktrace.WithSyncer(exp))
	prev := otel.GetTracerProvider()
	otel.SetTracerProvider(tp)
	t.Cleanup(func() { otel.SetTracerProvider(prev); _ = tp.Shutdown(context.Background()) })
	return exp
}

func TestRun_RecordsSpanAndNestsHandlerSpans(t *testing.T) {
	exp := withSpans(t)
	s := newTestScheduler(t, Config{})
	_ = s.Add(contracts.Job{Name: "sync", Schedule: "*/15 * * * *", Handler: func(ctx context.Context) error {
		_, child := otel.Tracer("db").Start(ctx, "SELECT", trace.WithSpanKind(trace.SpanKindClient))
		child.End()
		return errors.New("upstream down")
	}})
	_ = s.Run(context.Background(), "sync")

	spans := exp.GetSpans()
	if len(spans) != 2 {
		t.Fatalf("got %d spans, want 2", len(spans))
	}
	child, run := spans[0], spans[1]
	if run.Name != "cron sync" || run.SpanKind != trace.SpanKindInternal {
		t.Fatalf("run span = %q kind %v", run.Name, run.SpanKind)
	}
	if run.Status.Code != codes.Error {
		t.Fatalf("failed run span status = %v", run.Status)
	}
	attrs := map[string]string{}
	for _, a := range run.Attributes {
		attrs[string(a.Key)] = a.Value.Emit()
	}
	if attrs["cron.job.name"] != "sync" || attrs["cron.job.schedule"] != "*/15 * * * *" || attrs["cron.job.trigger"] != "manual" {
		t.Fatalf("run span attributes = %v", attrs)
	}
	if child.Parent.SpanID() != run.SpanContext.SpanID() {
		t.Fatal("the handler's span is not a child of the run span")
	}
}

func TestDisableTracing(t *testing.T) {
	exp := withSpans(t)
	s := newTestScheduler(t, Config{DisableTracing: true})
	_ = s.Add(contracts.Job{Name: "quiet", Schedule: "@hourly", Handler: noop})
	_ = s.Run(context.Background(), "quiet")
	if n := len(exp.GetSpans()); n != 0 {
		t.Fatalf("got %d spans with tracing disabled", n)
	}
}
