// Package luciproxy passes LuCI through the inform port. GL.iNet firmware runs
// LuCI on 8080, which is also the only port a factory switch looks for, so the
// daemon takes LAN traffic for 8080 and hands on what is not from a switch
// (spec 6.2.1).
package luciproxy

import (
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httputil"
	"net/url"
	"time"
)

// Handler sends /inform to inform and everything else to LuCI at target.
func Handler(inform http.Handler, target string, log *slog.Logger) (http.Handler, error) {
	u, err := url.Parse(target)
	if err != nil || u.Scheme != "http" || u.Host == "" {
		return nil, fmt.Errorf("LuCI address %q is not an http URL", target)
	}
	p := &httputil.ReverseProxy{
		Rewrite: func(r *httputil.ProxyRequest) {
			r.SetURL(u)
			r.Out.Host = r.In.Host // so LuCI's own links and redirects stay right
			r.SetXForwarded()
		},
		Transport: &http.Transport{ // no Proxy: this never leaves the router
			DisableCompression:  true,
			MaxIdleConnsPerHost: 4,
			// uhttpd drops idle connections after 20 seconds; let go first.
			IdleConnTimeout: 10 * time.Second,
		},
		ErrorHandler: func(w http.ResponseWriter, r *http.Request, err error) {
			log.Debug("LuCI did not answer", "path", r.URL.Path, "err", err)
			http.Error(w, "LuCI is not answering", http.StatusBadGateway)
		},
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/inform" {
			inform.ServeHTTP(w, r)
			return
		}
		// The inform timeouts are too short for LuCI's uploads and slow pages.
		c := http.NewResponseController(w)
		c.SetReadDeadline(time.Time{})
		c.SetWriteDeadline(time.Time{})
		p.ServeHTTP(w, r)
	}), nil
}
