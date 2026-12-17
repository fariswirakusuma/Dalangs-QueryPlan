package proxy

import (
	"bufio"
	"bytes"
	"context"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/gofiber/fiber/v2"
)

// maxErrorBody caps the buffered upstream error. A provider error is a few
// hundred bytes; anything larger is not an error document worth relaying.
const maxErrorBody = 64 << 10

// relay pipes the upstream body to the browser chunk by chunk. Nothing is
// buffered beyond one read: a slow 30 MB stream must not become 30 MB of RSS in
// a container capped at 256 MB.
//
// The body is read after this handler returns, so it is closed here by the
// writer. A deferred Close in the handler would shut the source before fasthttp
// drains it, which kills the connection with EOF.
//
// Cancellation: the read runs in its own goroutine so the writer can stay
// responsive to ctx.Done() (server shutdown) and an idle heartbeat. A failed
// write means the browser is gone, so returning cancels ctx and closes the body,
// which aborts the upstream read immediately. Heartbeats exist to make that
// detection happen on a silent stream too.
func (u *upstream) relay(ctx context.Context, cancel context.CancelFunc, c *fiber.Ctx, resp *http.Response) error {
	contentType := resp.Header.Get("Content-Type")
	if contentType == "" {
		contentType = "text/event-stream"
	}
	// A provider that echoes request headers in its error body must not hand the
	// server key back to the browser. Error bodies are small, so buffering one is
	// cheaper than trusting the provider's wording.
	if resp.StatusCode >= http.StatusBadRequest {
		defer cancel()
		defer resp.Body.Close()
		body, err := io.ReadAll(io.LimitReader(resp.Body, maxErrorBody))
		if err != nil {
			return c.Status(fiber.StatusBadGateway).JSON(fiber.Map{"error": "upstream_unreachable"})
		}
		if u.key != "" {
			body = bytes.ReplaceAll(body, []byte(u.key), []byte("[redacted]"))
		}
		c.Set("Content-Type", contentType)
		c.Set("Cache-Control", "no-store")
		return c.Status(resp.StatusCode).Send(body)
	}
	c.Set("Content-Type", contentType)
	c.Set("Cache-Control", "no-store")
	c.Set("X-Accel-Buffering", "no")
	// Upstream status is passed through unchanged so a provider 429 is not
	// disguised as a proxy fault.
	c.Status(resp.StatusCode)

	c.Response().SetBodyStreamWriter(func(w *bufio.Writer) {
		defer cancel()
		// Close first (LIFO), so a blocked Read is unblocked before the
		// context watcher goroutine exits.
		defer resp.Body.Close()

		chunks := make(chan []byte)
		go func() {
			defer close(chunks)
			buf := make([]byte, 2048)
			for {
				n, readErr := resp.Body.Read(buf)
				if n > 0 {
					// The writer consumes the slice asynchronously; send a copy
					// so the next Read cannot overwrite a chunk in flight.
					chunk := append([]byte(nil), buf[:n]...)
					select {
					case chunks <- chunk:
					case <-ctx.Done():
						return
					}
				}
				if readErr != nil {
					return
				}
			}
		}()

		// Ping only an event stream: a JSON error body must not get comment
		// lines mixed into it.
		var beat <-chan time.Time
		if strings.HasPrefix(contentType, "text/event-stream") {
			ticker := time.NewTicker(u.heartbeat)
			defer ticker.Stop()
			beat = ticker.C
		}

		for {
			select {
			case chunk, ok := <-chunks:
				if !ok {
					return
				}
				if _, err := w.Write(chunk); err != nil {
					return
				}
				// SSE frames are small: flush per chunk instead of waiting for
				// the 4 KiB fasthttp buffer to fill.
				if err := w.Flush(); err != nil {
					return
				}
			case <-beat:
				// A comment frame keeps the connection honest for proxies and
				// makes a dead browser socket fail the next write.
				if _, err := w.WriteString(": ping\n\n"); err != nil {
					return
				}
				if err := w.Flush(); err != nil {
					return
				}
			case <-ctx.Done():
				return
			}
		}
	})
	return nil
}
