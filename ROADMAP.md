# Roadmap

## 0.1.0 (done)
- Propagator, HTTP client, HTTP server, route and gRPC rules for net/http, ServeMux, chi, gorilla/mux and grpc-go.
- A replay of every rule on real programs, and exit 3 for input that can't be trusted.

## Next
- gin, echo and fiber: their otel middleware and their own `Run`, `Start` and `Listen` methods.
- Goroutines and background jobs started from a handler with `context.Background()`.
- Message queues: Kafka (sarama, franz-go), NATS and SQS producers and consumers that don't inject or extract trace context.
- Clients built by common libraries: resty, go-retryablehttp, the AWS SDK's HTTP client option.
- Following values through function parameters, so a mux or client passed to a helper can still be judged.
- A GitHub Action example that runs `tracesplit -fail` on pull requests.

## Not planned
- Changing code, or running or building the programs it reads.
- Other languages.
