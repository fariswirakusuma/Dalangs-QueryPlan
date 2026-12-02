// Command lambda hosts the same stateless proxy on the Go Lambda runtime.
//
// The Web Adapter extension is gone: this binary is the function. It keeps the
// browser contract intact by serving /healthz and /api/chat from internal/proxy,
// and it keeps /api/chat streaming: Fiber writes each SSE frame to a loopback
// socket, and the Lambda runtime reads that socket frame by frame. Buffering the
// body (as an http.Handler adapter would) would break the stream.
//
// The binary must be built with -tags lambda.norpc for Function URL response
// streaming, and the Function URL must set InvokeMode: RESPONSE_STREAM.
package main

import (
	"log"

	"github.com/aws/aws-lambda-go/lambda"

	"github.com/fariswirakusuma/Dalangs-QueryPlan-Agentic/internal/lambdahost"
	"github.com/fariswirakusuma/Dalangs-QueryPlan-Agentic/internal/proxy"
)

func main() {
	cfg, err := proxy.FromEnv()
	if err != nil {
		log.Fatalf("dalangs-lambda: %v", err)
	}
	host, err := lambdahost.New(cfg)
	if err != nil {
		log.Fatalf("dalangs-lambda: %v", err)
	}
	// The proxy listens for the life of the execution environment; Lambda freezes
	// and thaws the process between invocations, so the socket is reused.
	lambda.Start(host.Handle)
}
