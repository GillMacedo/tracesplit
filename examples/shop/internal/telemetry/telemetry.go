// Package telemetry sets up OpenTelemetry tracing for the shop's programs.
// Spans are written as JSON lines to the file named by TRACE_FILE.
package telemetry

import (
	"context"
	"log"
	"os"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/exporters/stdout/stdouttrace"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/sdk/resource"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
)

// Setup installs a tracer provider and the W3C propagators.
func Setup(service string) func() {
	tp := NewProvider(service)
	otel.SetTracerProvider(tp)
	otel.SetTextMapPropagator(propagation.NewCompositeTextMapPropagator(propagation.TraceContext{}, propagation.Baggage{}))
	return func() { tp.Shutdown(context.Background()) }
}

// NewProvider returns a tracer provider that writes spans to TRACE_FILE.
func NewProvider(service string) *sdktrace.TracerProvider {
	out := os.Stdout
	if name := os.Getenv("TRACE_FILE"); name != "" {
		f, err := os.Create(name)
		if err != nil {
			log.Fatal(err)
		}
		out = f
	}
	exp, err := stdouttrace.New(stdouttrace.WithWriter(out))
	if err != nil {
		log.Fatal(err)
	}
	return sdktrace.NewTracerProvider(
		sdktrace.WithSyncer(exp),
		sdktrace.WithResource(resource.NewSchemaless(attribute.String("service.name", service))),
	)
}
