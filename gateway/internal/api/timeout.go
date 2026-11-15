package api

import (
	"bytes"
	"context"
	"log"
	"net/http"
	"os"
	"time"
)

const defaultTimeout = 2 * time.Second
const timeoutMessage = "request timeout"

func configuredTimeout(logger *log.Logger) time.Duration {
	value := os.Getenv("REQUEST_TIMEOUT")
	if value == "" {
		return defaultTimeout
	}

	d, err := time.ParseDuration(value)
	if err != nil || d <= 0 {
		logger.Printf("invalid REQUEST_TIMEOUT=%q; using %s", value, defaultTimeout)
		return defaultTimeout
	}

	return d
}

type pendingResponse struct {
	header http.Header
	body   bytes.Buffer
	status int
}

func (p *pendingResponse) Header() http.Header {
	return p.header
}

func (p *pendingResponse) WriteHeader(code int) {
	if p.status == 0 {
		p.status = code
	}
}

func (p *pendingResponse) Write(b []byte) (int, error) {
	if p.status == 0 {
		p.status = http.StatusOK
	}
	return p.body.Write(b)
}

func (p *pendingResponse) send(w http.ResponseWriter) {
	for k, values := range p.header {
		w.Header()[k] = values
	}
	if p.status == 0 {
		p.status = http.StatusOK
	}
	w.WriteHeader(p.status)
	_, _ = w.Write(p.body.Bytes())
}

func Timeout(d time.Duration) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ctx, cancel := context.WithTimeout(r.Context(), d)
			defer cancel()

			if ctx.Err() != nil {
				writeError(w, http.StatusGatewayTimeout, timeoutMessage)
				return
			}

			p := &pendingResponse{header: make(http.Header)}

			// Обработчик сможет завершиться, даже если 504 уже отправлен.
			done := make(chan any, 1)

			go func() {
				defer func() { done <- recover() }()
				next.ServeHTTP(p, r.WithContext(ctx))
			}()

			select {
			case failure := <-done:
				if failure != nil {
					panic(failure)
				}
				if ctx.Err() == nil {
					p.send(w)
					return
				}
			case <-ctx.Done():
			}

			writeError(w, http.StatusGatewayTimeout, timeoutMessage)
		})
	}
}
