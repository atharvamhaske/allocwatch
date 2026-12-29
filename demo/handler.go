package demo

import (
	"encoding/json"
	"net/http"
)

// Payload is the JSON body written by Encode.
type Payload struct {
	Name string `json:"name"`
	N    int    `json:"n"`
}

// Encode writes a small JSON payload. This is the passing version:
// one encoder write, no extra copies, no leftover goroutine.
func Encode(w http.ResponseWriter, r *http.Request) {
	p := Payload{Name: "allocwatch", N: 7}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(p)
}
