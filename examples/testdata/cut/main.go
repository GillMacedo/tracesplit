// Command storefront is the shop's public API. It calls inventory, billing,
// shipping, search and reviews over HTTP, and ledger over gRPC.
package main

import (
	"io"
	"log"
	"net/http"
	"os"
	"time"

	"example.com/cut/internal/telemetry"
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

	conn, err :