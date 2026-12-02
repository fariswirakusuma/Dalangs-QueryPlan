package proxy

import (
	"bufio"
	"net/http"

	"github.com/gofiber/fiber/v2"
)

// relay pipes the upstream body to the browser chunk by chunk. Nothing is
// buffered beyond one read: a slow 30 MB stream must not become 30 MB of RSS in
// a container capped at 256 MB.
//
// The body is read after this handler returns, so it is closed here by the
// writer. A deferred Close in the handler would shut the source before fasthttp
// drains it, which kills the connection with EOF.
func (u *upstream) relay(c *fiber.Ctx, resp *http.Response) error {
	contentType := resp.Header.Get("Content-Type")
	if contentType == "" {
		contentType = "text/event-stream"
	}
	c.Set("Content-Type", contentType)
	c.Set("Cache-Control", "no-store")
	c.Set("X-Accel-Buffering", "no")
	// Upstream status is passed through unchanged so a provider 429 is not
	// disguised as a proxy fault.
	c.Status(resp.StatusCode)

	c.Response().SetBodyStreamWriter(func(w *bufio.Writer) {
		defer resp.Body.Close()
		buf := make([]byte, 2048)
		for {
			n, readErr := resp.Body.Read(buf)
			if n > 0 {
				if _, writeErr := w.Write(buf[:n]); writeErr != nil {
					return
				}
				// SSE frames are small: flush per chunk instead of waiting for
				// the 4 KiB fasthttp buffer to fill.
				if flushErr := w.Flush(); flushErr != nil {
					return
				}
			}
			if readErr != nil {
				return
			}
		}
	})
	return nil
}
