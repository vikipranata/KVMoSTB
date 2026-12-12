package main

import (
	"net/http"
	"time"
)

// buildServer assembles the HTTP server with bounded reads. WriteTimeout
// stays zero: MJPEG stream responses are long-lived.
func buildServer(handler http.Handler) *http.Server {
	return &http.Server{
		Addr:              *flagListen,
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		IdleTimeout:       120 * time.Second,
	}
}
