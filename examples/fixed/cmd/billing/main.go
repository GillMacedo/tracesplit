// Command billing charges and refunds orders.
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

var tracer = otel.Tracer("billing")

func main() {
	tp := telemetry.NewProvider("billing")
	defer tp.Shutdown(context.Background())
	otel.SetTracerProvider(tp)
	otel.SetTextMapPropagator(propagation.NewCompositeTextMapPropagator(propagation.TraceContext{}, propagation.Baggage{}))

	mux := http.NewServeMux()
	mux.HandleFunc("/charge", charge)
	mux.HandleFunc("/refund", refund)
	log.Fatal(http.ListenAndServe(os.Getenv("ADDR"), otelhttp.NewHandler(mux, "billing")))
}

func charge(w http.ResponseWriter, r *http.Request) {
	_, span := tracer.Start(r.Context(), "charge card")
	defer span.End()
	fmt.Fprintln(w, "charged")
}

func refund(w http.ResponseWriter, r *http.Request) {
	_, span := tracer.Start(r.Context(), "refund card")
	defer span.End()
	fmt.Fprintln(w, "refunded")
}
