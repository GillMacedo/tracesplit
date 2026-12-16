// Command reviews serves product reviews.
package main

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"os"

	"example.com/fixed/internal/telemetry"
	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/propagation"
)

var tracer = otel.Tracer("reviews")

func main() {
	tp := telemetry.NewProvider("reviews")
	defer tp.Shutdown(context.Background())
	otel.SetTracerProvider(tp)
	otel.SetTextMapPropagator(propagation.NewCompositeTextMapPropagator(propagation.TraceContext{}, propagation.Baggage{}))

	srv := &http.Server{
		Addr:    os.Getenv("ADDR"),
		Handler: otelhttp.NewHandler(http.HandlerFunc(reviews), "reviews"),
	}
	log.Fatal(srv.ListenAndServe())
}

func reviews(w http.ResponseWriter, r *http.Request) {
	_, span := tracer.Start(r.Context(), "load reviews")
	defer span.End()
	fmt.Fprintln(w, "4.5 stars")
}
