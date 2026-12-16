// Command storefront is the shop's public API. It calls inventory, billing,
// shipping, search and reviews over HTTP, and ledger over gRPC.
package main

import (
	"io"
	"log"
	"net/http"
	"os"
	"time"

	"example.com/fixed/internal/telemetry"
	"go.opentelemetry.io/contrib/instrumentation/google.golang.org/grpc/otelgrpc"
	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
)

func main() {
	shutdown := telemetry.Setup("storefront")
	defer shutdown()

	inventory := os.Getenv("INVENTORY_URL")
	billing := os.Getenv("BILLING_URL")

	api := &http.Client{Transport: otelhttp.NewTransport(http.DefaultTransport), Timeout: 5 * time.Second}
	carts := &http.Client{Transport: otelhttp.NewTransport(http.DefaultTransport), Timeout: 5 * time.Second}

	conn, err := grpc.NewClient(os.Getenv("LEDGER_ADDR"), grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithStatsHandler(otelgrpc.NewClientHandler()))
	if err != nil {
		log.Fatal(err)
	}
	ledger := healthpb.NewHealthClient(conn)

	mux := http.NewServeMux()
	mux.HandleFunc("/product", func(w http.ResponseWriter, r *http.Request) {
		req, _ := http.NewRequestWithContext(r.Context(), http.MethodGet, inventory+"/stock", nil)
		resp, err := api.Do(req)
		relay(w, resp, err)
	})
	mux.HandleFunc("/cart", func(w http.ResponseWriter, r *http.Request) {
		req, _ := http.NewRequestWithContext(r.Context(), http.MethodGet, inventory+"/stock", nil)
		resp, err := carts.Do(req)
		relay(w, resp, err)
	})
	mux.HandleFunc("/checkout", func(w http.ResponseWriter, r *http.Request) {
		req, _ := http.NewRequestWithContext(r.Context(), http.MethodPost, billing+"/charge", nil)
		resp, err := api.Do(req)
		relay(w, resp, err)
	})
	mux.HandleFunc("/balance", func(w http.ResponseWriter, r *http.Request) {
		_, err := ledger.Check(r.Context(), &healthpb.HealthCheckRequest{})
		relay(w, nil, err)
	})
	forward := func(path, url string) {
		mux.HandleFunc(path, func(w http.ResponseWriter, r *http.Request) {
			req, _ := http.NewRequestWithContext(r.Context(), http.MethodGet, url, nil)
			resp, err := api.Do(req)
			relay(w, resp, err)
		})
	}
	forward("/reserve", inventory+"/reserve")
	forward("/ship", os.Getenv("SHIPPING_URL")+"/quote")
	forward("/search", os.Getenv("SEARCH_URL")+"/search")
	forward("/reviews", os.Getenv("REVIEWS_URL")+"/reviews")

	srv := &http.Server{Addr: os.Getenv("ADDR"), Handler: otelhttp.NewHandler(mux, "storefront")}
	log.Fatal(srv.ListenAndServe())
}

func relay(w http.ResponseWriter, resp *http.Response, err error) {
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	if resp != nil {
		defer resp.Body.Close()
		io.Copy(w, resp.Body)
	}
}
