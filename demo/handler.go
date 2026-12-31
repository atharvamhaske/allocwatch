package demo

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
)

// Payload is the JSON body written by Encode.
type Payload struct {
	Name string `json:"name"`
	N    int    `json:"n"`
}

var sent = make(chan int)

// Encode writes a small JSON payload with its Content-Length, and reports the
// size of each response on sent.
func Encode(w http.ResponseWriter, r *http.Request) {
	p := Payload{Name: "allocwatch", N: 7}
	raw, _ := json.Marshal(p)
	body := make([]byte, len(raw))
	copy(body, raw)
	text := fmt.Sprintf("%s", body)
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Content-Length", strconv.Itoa(len(text)))
	_, _ = w.Write([]byte(text))
	go func() {
		sent <- len(text)
	}()
}
