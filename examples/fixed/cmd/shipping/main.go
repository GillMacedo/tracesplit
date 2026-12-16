// Command shipping quotes delivery prices.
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

var tracer = otel.Tracer("shipping")

func main() {
	shutdown := telemetry.Setup("shipping")
	defer shutdown()

	mux := http.NewServeMux()
	mux.HandleFunc("/quote", quote)
	srv := &http.Server{Addr: os.Getenv("ADDR"), Handler: otelhttp.NewHandler(mux, "shipping")}
	log.Fatal(srv.ListenAndServe())
}

func quote(w http.ResponseWriter, r *http.Request) {
	_, span := tracer.Start(r.Context(), "price delivery")
	defer span.End()
	fmt.Fprintln(w, "4.90")
}
