package controller

import (
	"io"
	"net/http"

	"unifi-unplugged/daemon/internal/wire"
)

// ServeHTTP is the inform endpoint.
func (c *Controller) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	var reply []byte
	if r.Method == http.MethodPost && r.URL.Path == "/inform" {
		if b, err := io.ReadAll(http.MaxBytesReader(w, r.Body, wire.MaxPacket)); err == nil {
			reply = c.Inform(b)
		}
	}
	if reply == nil {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Type", "application/x-binary")
	w.Write(reply)
}
