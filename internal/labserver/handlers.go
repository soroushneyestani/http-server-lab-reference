package labserver

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

const (
	defaultChunks   = 4
	maxStreamChunks = 64
	streamChunkSize = 16 * 1024
	streamInterval  = 25 * time.Millisecond
	maxLabelBytes   = 128
)

var streamChunk = strings.Repeat("0123456789abcdef", streamChunkSize/16)

type handler struct {
	maxBodyBytes int64
}

func (h handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if r.ProtoMajor != 1 || r.ProtoMinor != 1 {
		reject(w, r, "HTTP/1.1 is required", http.StatusHTTPVersionNotSupported)
		return
	}
	if !strings.HasPrefix(r.RequestURI, "/") {
		reject(w, r, "an origin-form request target is required", http.StatusBadRequest)
		return
	}

	path := r.URL.EscapedPath()
	switch path {
	case "/digest":
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", "POST")
			reject(w, r, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		h.digest(w, r)
	case "/health", "/info", "/headers", "/stream":
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			reject(w, r, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		if hasBody(r) {
			reject(w, r, "request body is not allowed", http.StatusBadRequest)
			return
		}
		switch path {
		case "/health":
			writePayload(w, r, "text/plain; charset=utf-8", []byte("ok\n"))
		case "/info":
			writeJSON(w, r, struct {
				Name     string `json:"name"`
				Protocol string `json:"protocol"`
			}{"HTTP Server Laboratory", "HTTP/1.1"})
		case "/headers":
			describeHeaders(w, r)
		case "/stream":
			stream(w, r)
		}
	default:
		reject(w, r, "not found", http.StatusNotFound)
	}
}

func hasBody(r *http.Request) bool {
	return r.ContentLength != 0 || len(r.TransferEncoding) > 0
}

func reject(w http.ResponseWriter, r *http.Request, message string, status int) {
	if hasBody(r) {
		w.Header().Set("Connection", "close")
	}
	http.Error(w, message, status)
}

func describeHeaders(w http.ResponseWriter, r *http.Request) {
	values := r.Header.Values("X-Lab-Label")
	var label string
	switch len(values) {
	case 0:
	case 1:
		label = values[0]
	default:
		reject(w, r, "X-Lab-Label must appear at most once", http.StatusBadRequest)
		return
	}
	if len(label) > maxLabelBytes || !utf8.ValidString(label) || strings.ContainsFunc(label, unicode.IsControl) {
		reject(w, r, "X-Lab-Label must have at most 128 UTF-8 bytes and no control characters", http.StatusBadRequest)
		return
	}
	writeJSON(w, r, struct {
		Label string `json:"label"`
	}{label})
}

func stream(w http.ResponseWriter, r *http.Request) {
	count, err := streamCount(r.URL.RawQuery)
	if err != nil {
		reject(w, r, err.Error(), http.StatusBadRequest)
		return
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	if r.Method == http.MethodHead {
		w.WriteHeader(http.StatusOK)
		return
	}

	flusher := http.NewResponseController(w)
	// Reset an expired timer to pace each block after the first flush.
	var timer *time.Timer
	if count > 1 {
		timer = time.NewTimer(streamInterval)
		timer.Stop()
		defer timer.Stop()
	}
	for i := 0; i < count; i++ {
		if i > 0 {
			timer.Reset(streamInterval)
			select {
			case <-r.Context().Done():
				return
			case <-timer.C:
			}
		}
		if r.Context().Err() != nil {
			return
		}
		if _, err := io.WriteString(w, streamChunk); err != nil {
			return
		}
		if err := flusher.Flush(); err != nil {
			return
		}
	}
}

func streamCount(rawQuery string) (int, error) {
	params, err := url.ParseQuery(rawQuery)
	if err != nil {
		return 0, errors.New("invalid stream query")
	}
	if len(params) == 0 {
		return defaultChunks, nil
	}
	values, ok := params["chunks"]
	if !ok || len(params) != 1 || len(values) != 1 {
		return 0, errors.New("only a single chunks parameter is allowed")
	}
	count, err := strconv.ParseUint(values[0], 10, 8)
	if err != nil || count < 1 || count > maxStreamChunks {
		return 0, errors.New("chunks must be an integer from 1 to 64")
	}
	return int(count), nil
}

func (h handler) digest(w http.ResponseWriter, r *http.Request) {
	if r.ContentLength > h.maxBodyBytes {
		reject(w, r, "request body is too large", http.StatusRequestEntityTooLarge)
		return
	}
	body := http.MaxBytesReader(w, r.Body, h.maxBodyBytes)
	digest := sha256.New()
	n, err := io.CopyBuffer(digest, body, make([]byte, 32*1024))
	if err != nil {
		var limitError *http.MaxBytesError
		var netError net.Error
		switch {
		case errors.As(err, &limitError):
			reject(w, r, "request body is too large", http.StatusRequestEntityTooLarge)
		case errors.As(err, &netError) && netError.Timeout():
			reject(w, r, "request body read timed out", http.StatusRequestTimeout)
		default:
			reject(w, r, "request body could not be read completely", http.StatusBadRequest)
		}
		return
	}
	writeJSON(w, r, struct {
		Bytes  int64  `json:"bytes"`
		SHA256 string `json:"sha256"`
	}{n, hex.EncodeToString(digest.Sum(nil))})
}

func writeJSON(w http.ResponseWriter, r *http.Request, value any) {
	data, err := json.Marshal(value)
	if err != nil {
		http.Error(w, "response could not be encoded", http.StatusInternalServerError)
		return
	}
	writePayload(w, r, "application/json", append(data, '\n'))
}

func writePayload(w http.ResponseWriter, r *http.Request, mediaType string, data []byte) {
	w.Header().Set("Content-Type", mediaType)
	w.Header().Set("Content-Length", strconv.Itoa(len(data)))
	if r.Method == http.MethodHead {
		w.WriteHeader(http.StatusOK)
		return
	}
	_, _ = w.Write(data)
}
