// Command loom-project-agent serves a project workspace over HTTP inside the
// project's container. The engine on the control plane calls it to run
// commands, read and write files, and drive git.
package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/jordanhubbard/loom/internal/projectagent"
	"github.com/jordanhubbard/loom/internal/telemetry"
	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
)

func main() {
	var (
		projectID = flag.String("project-id", os.Getenv("PROJECT_ID"), "Project ID")
		port      = flag.String("port", getEnvOrDefault("PORT", "8090"), "HTTP port for agent API")
		workDir   = flag.String("work-dir", getEnvOrDefault("WORK_DIR", "/workspace"), "Project workspace directory")
	)

	flag.Parse()

	if *projectID == "" {
		log.Fatal("PROJECT_ID is required")
	}

	// Initialize OpenTelemetry tracing.
	if otelEndpoint := os.Getenv("OTEL_ENDPOINT"); otelEndpoint != "" {
		shutdown, err := telemetry.InitTelemetry(context.Background(), "loom-agent", otelEndpoint)
		if err != nil {
			log.Printf("Warning: OTel init failed: %v", err)
		} else {
			defer shutdown(context.Background())
		}
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	agent, err := projectagent.New(projectagent.Config{
		ProjectID: *projectID,
		WorkDir:   *workDir,
	})
	if err != nil {
		log.Fatalf("Failed to create agent: %v", err)
	}

	mux := http.NewServeMux()
	agent.RegisterHandlers(mux)

	server := &http.Server{
		Addr:    fmt.Sprintf(":%s", *port),
		Handler: otelhttp.NewHandler(mux, "loom-agent-http"),
	}

	log.Printf("Serving workspace %s for project %s on :%s", *workDir, *projectID, *port) // #nosec G706 -- flags come from whoever started this process
	go func() {
		if err := server.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("HTTP server error: %v", err)
		}
	}()

	<-ctx.Done()
	log.Println("Shutting down agent...")

	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer shutdownCancel()
	if err := server.Shutdown(shutdownCtx); err != nil {
		log.Printf("HTTP server shutdown error: %v", err)
	}
	log.Println("Agent stopped")
}

func getEnvOrDefault(key, defaultValue string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return defaultValue
}
