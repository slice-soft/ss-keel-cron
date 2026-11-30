package cron

import (
	"context"

	"github.com/slice-soft/ss-keel-core/contracts"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"
)

const tracerName = "github.com/slice-soft/ss-keel-cron"

// startSpan opens the span of one run: a new trace for scheduled runs, a
// child of the caller's span for Run. Database and HTTP spans the handler
// creates from its ctx nest under it. With no SDK installed (OTEL disabled)
// the global provider is a no-op.
func (s *Scheduler) startSpan(ctx context.Context, job contracts.Job, trigger string) (context.Context, func(error)) {
	if s.cfg.DisableTracing {
		return ctx, func(error) {}
	}
	ctx, span := otel.Tracer(tracerName).Start(ctx, "cron "+job.Name,
		trace.WithSpanKind(trace.SpanKindInternal),
		trace.WithAttributes(
			attribute.String("cron.job.name", job.Name),
			attribute.String("cron.job.schedule", job.Schedule),
			attribute.String("cron.job.trigger", trigger),
		),
	)
	return ctx, func(err error) {
		if err != nil {
			span.RecordError(err)
			span.SetStatus(codes.Error, err.Error())
		}
		span.End()
	}
}
