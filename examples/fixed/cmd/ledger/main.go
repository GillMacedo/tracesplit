// Command ledger serves account balances over gRPC. It uses the gRPC health
// service as its API to keep the example free of generated code.
package main

import (
	"context"
	"log"
	"net"
	"os"

	"example.com/fixed/internal/telemetry"
	"go.opentelemetry.io/contrib/instrumentation/google.golang.org/grpc/otelgrpc"
	"go.opentelemetry.io/otel"
	"google.golang.org/grpc"
	"google.golang.org/grpc/health"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
)

var tracer = otel.Tracer("ledger")

type ledger struct{ *health.Server }

func (l ledger) Check(ctx context.Context, req *healthpb.HealthCheckRequest) (*healthpb.HealthCheckResponse, error) {
	_, span := tracer.Start(ctx, "read balance")
	defer span.End()
	return l.Server.Check(ctx, req)
}

func main() {
	shutdown := telemetry.Setup("ledger")
	defer shutdown()

	lis, err := net.Listen("tcp", os.Getenv("ADDR"))
	if err != nil {
		log.Fatal(err)
	}
	srv := grpc.NewServer(grpc.StatsHandler(otelgrpc.NewServerHandler()))
	healthpb.RegisterHealthServer(srv, ledger{health.NewServer()})
	log.Fatal(srv.Serve(lis))
}
