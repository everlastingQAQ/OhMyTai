//go:build devbridge

// What stands in for the panel's window: it keeps what the page asked of it,
// and a test says when it is opened and closed.
package main

import (
	"encoding/json"
	"net/http"
	"sync"
)

type panelSeen struct {
	// Heights are those the page reported, in order.
	Heights []int `json:"heights"`
	Closes  int   `json:"closes"`
	Mains   int   `json:"mains"`
}

func panelRoutes(mux *http.ServeMux, h *hub, writeJSON func(http.ResponseWriter, any)) {
	var mu sync.Mutex
	seen := panelSeen{Heights: []int{}}
	mux.HandleFunc("POST /bridge/panel", func(w http.ResponseWriter, r *http.Request) {
		var q struct {
			Drawn       int `json:"drawn"`
			Close, Main bool
		}
		_ = json.NewDecoder(r.Body).Decode(&q)
		mu.Lock()
		if q.Drawn > 0 {
			seen.Heights = append(seen.Heights, q.Drawn)
		}
		if q.Close {
			seen.Closes++
		}
		if q.Main {
			seen.Mains++
		}
		mu.Unlock()
		writeJSON(w, nil)
	})
	mux.HandleFunc("GET /bridge/panel", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		writeJSON(w, seen)
	})
	mux.HandleFunc("POST /bridge/panel-view", func(w http.ResponseWriter, r *http.Request) {
		var view struct {
			Open     bool `json:"open"`
			Keyboard bool `json:"keyboard"`
		}
		_ = json.NewDecoder(r.Body).Decode(&view)
		h.send("panel", view)
		writeJSON(w, nil)
	})
}
