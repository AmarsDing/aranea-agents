package main

import (
	"context"
	"testing"
	"time"

	"aranea-agents/internal/llmgateway"
	"aranea-agents/internal/mcphub"
	"aranea-agents/internal/server"
	"aranea-agents/pkg/loggateway"
)

func TestPhase3Runtime_StartAndCancelGracefully(t *testing.T) {
	prevGW := server.ActiveLLMGateway()
	prevHub := server.ActiveMCPHub()
	prevExt := server.ActiveExtensionsEndpoints()
	t.Cleanup(func() {
		server.SetLLMGateway(prevGW)
		server.SetMCPHub(prevHub)
		server.SetActiveExtensionsEndpoints(prevExt)
	})

	lg := loggateway.NewNoop()
	gw := llmgateway.New(
		llmgateway.NewRouter(),
		llmgateway.NewRedactor(llmgateway.RedactOptions{Mode: llmgateway.RedactModeMask}),
		llmgateway.NewMiddlewareChain(),
		llmgateway.NewKeyStore(nil),
		lg,
	)
	hub := mcphub.New(lg)
	ext := server.NewExtensionsEndpoints(nil, lg)

	server.SetLLMGateway(gw)
	server.SetMCPHub(hub)
	server.SetActiveExtensionsEndpoints(ext)

	rt := providePhase3Runtime(nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, lg)
	rt.hibInterval = 5 * time.Millisecond
	rt.evoInterval = 5 * time.Millisecond

	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Millisecond)
	defer cancel()

	done := make(chan struct{})
	go func() {
		defer close(done)
		rt.Start(ctx)
	}()

	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("phase3Runtime.Start did not exit after context cancellation")
	}
}
