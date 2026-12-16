// Command search finds products. It was written by another team that uses
// B3 headers, and now sends and reads W3C trace context too.
package main

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"os"

	"example.com/fixed/internal/telemetry"
	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
	"go.opentelemetry.io/contrib/propagators/b3"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/propagation"
)

var tracer = otel.Tracer("search")

func main() {
	tp := telemetry.NewProvider("search")
	defer tp.Shutdown(context.Background())
	otel.SetTracerProvider(tp)
	otel.SetTextMapPropagator(propagation.NewCompositeTextMapPropagator(propagation.TraceContext{}, b3.New()))

	handler := otelhttp.NewHandler(http.HandlerFunc(search), "search")
	log.Fatal(http.ListenAndServe(os.Getenv("ADDR"), handler))
}

func search(w http.ResponseWriter, r *http.Request) {
	_, span := tracer.Start(r.Context(), "query index")
	defer span.End()
	fmt.Fprintln(w, "3 results")
}
