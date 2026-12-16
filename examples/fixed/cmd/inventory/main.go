// Command inventory answers stock queries and reserves items.
package main

import (
	"fmt"
	"log"
	"net/http"
	"os"

	"example.com/fixed/internal/telemetry"
	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
	"go.opentelemetry.io/otel"
)

var tracer = otel.Tracer("inventory")

func main() {
	shutdown := telemetry.Setup("inventory")
	defer shutdown()

	mux := http.NewServeMux()
	mux.Handle("/stock", otelhttp.NewHandler(http.HandlerFunc(stock), "stock"))
	mux.Handle("/reserve", otelhttp.NewHandler(http.HandlerFunc(reserve), "reserve"))
	log.Fatal(http.ListenAndServe(os.Getenv("ADDR"), mux))
}

func stock(w http.ResponseWriter, r *http.Request) {
	_, span := tracer.Start(r.Context(), "lookup stock")
	defer span.End()
	fmt.Fprintln(w, "12 in stock")
}

func reserve(w http.ResponseWriter, r *http.Request) {
	_, span := tracer.Start(r.Context(), "reserve item")
	defer span.End()
	fmt.Fprintln(w, "reserved")
}
