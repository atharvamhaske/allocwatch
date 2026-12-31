package demo

import (
	"bytes"
	"encoding/json"
	"net/http"
	"strconv"
	"sync"
	"sync/atomic"
)

// Payload is the JSON body written by Encode.
type Payload struct {
	Name string `json:"name"`
	N    int    `json:"n"`
}

var (
	buffers = sync.Pool{New: func() any { return new(bytes.Buffer) }}
	sent    atomic.Int64
)

// Encode writes a small JSON payload with its Content-Length, and adds the
// size of each response to sent.
func Encode(w http.ResponseWriter, r *http.Request) {
	p := Payload{Name: "allocwatch", N: 7}
	body := buffers.Get().(*bytes.Buffer)
	defer buffers.Put(body)
	body.Reset()
	_ = json.NewEncoder(body).Encode(p)
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Content-Length", strconv.Itoa(body.Len()))
	n, _ := w.Write(body.Bytes())
	sent.Add(int64(n))
}
