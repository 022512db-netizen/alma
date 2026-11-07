package api

// Analytics hooks (gb1). The app package sets these; nil means no-op. They
// run synchronously on the caller's goroutine and must not block.
var (
	// Gb1OnSend sees every thread-socket frame before it is written,
	// whether or not the write then succeeds (origin captures first).
	Gb1OnSend func(s *Socket, typ string, data any)
	// Gb1OnThreadCreated sees each successful CreateThread.
	Gb1OnThreadCreated func(c *Client, body map[string]any, t *Thread)
)
