package runtime

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"sync"

	"google.golang.org/grpc/metadata"
)

type cachingReadCloser struct {
	rc            io.ReadCloser
	buf           bytes.Buffer
	limit         int64
	restored      bool
	rewoundReader io.Reader
	mu            sync.Mutex
}

func (c *cachingReadCloser) Read(p []byte) (n int, err error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.restored {
		return c.rewoundReader.Read(p)
	}
	n, err = c.rc.Read(p)
	if n > 0 && c.buf.Len() < int(c.limit) {
		allowed := int(c.limit) - c.buf.Len()
		if allowed > 0 {
			writeLen := n
			if writeLen > allowed {
				writeLen = allowed
			}
			c.buf.Write(p[:writeLen])
		}
	}
	return n, err
}

func (c *cachingReadCloser) Close() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.buf.Reset()
	return c.rc.Close()
}

func (c *cachingReadCloser) restore() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.restored {
		return
	}
	c.restored = true
	c.rewoundReader = io.MultiReader(bytes.NewReader(c.buf.Bytes()), c.rc)
}

// WithPreserveRequestBodyOnError returns a ServeMuxOption that enables preserving the request body on error.
// If enabled, the ServeMux will wrap the incoming http.Request.Body with a caching reader.
// If an error occurs during decoding or handling, the cached bytes will be restored to r.Body
// so that wrapping middleware can read the exact payload that caused the error.
func WithPreserveRequestBodyOnError(limit int64) ServeMuxOption {
	return func(mux *ServeMux) {
		mux.metadataAnnotators = append(mux.metadataAnnotators, func(ctx context.Context, r *http.Request) metadata.MD {
			r.Body = &cachingReadCloser{
				rc:    r.Body,
				limit: limit,
			}
			return nil
		})

		origHandler := mux.errorHandler
		mux.errorHandler = func(ctx context.Context, sm *ServeMux, m Marshaler, w http.ResponseWriter, r *http.Request, err error) {
			if cb, ok := r.Body.(*cachingReadCloser); ok {
				cb.restore()
			}
			origHandler(ctx, sm, m, w, r, err)
		}
	}
}
