package api

import (
	"fmt"
	"log/slog"
	"mime"
	"net/http"
	"strings"
)

// LocalOnly accepts only requests from programs on this Mac, and never from a web page:
//
//   - The Host header must name this machine (localhost, 127.0.0.1 or ::1). A page that points
//     its own domain at 127.0.0.1 (DNS rebinding) sends its domain, and is refused.
//   - Requests from a browser are refused: browsers add Origin to cross-site requests and
//     Sec-Fetch-Site to every request they make. KubeDesk and command-line tools send neither.
//   - A request with a body must say it's JSON. A page can only send a cross-site request
//     without the browser asking the server first ("simple" request) with a form or plain-text
//     content type, so this stops it even in a browser that doesn't send the headers above.
//
// Binding to the loopback address keeps other computers out; this keeps web pages out.
func LocalOnly(port int, next http.Handler) http.Handler {
	allowedHosts := map[string]bool{}
	for _, host := range []string{"localhost", "127.0.0.1", "[::1]"} {
		allowedHosts[host] = true
		allowedHosts[fmt.Sprintf("%s:%d", host, port)] = true
	}

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if reason := refusal(r, allowedHosts); reason != "" {
			slog.Warn("Refused request", "reason", reason, "method", r.Method, "path", r.URL.Path, "remote", r.RemoteAddr)
			status := http.StatusForbidden
			if reason == reasonNotJSON {
				status = http.StatusUnsupportedMediaType
			}
			http.Error(w, reason, status)
			return
		}
		next.ServeHTTP(w, r)
	})
}

const (
	reasonHost    = "only requests to localhost are accepted"
	reasonBrowser = "requests from web browsers are not accepted"
	reasonNotJSON = "request body must be application/json"
)

// refusal returns why a request is refused, or "" to accept it.
func refusal(r *http.Request, allowedHosts map[string]bool) string {
	if !allowedHosts[strings.ToLower(r.Host)] {
		return reasonHost
	}
	if r.Header.Get("Origin") != "" {
		return reasonBrowser
	}
	// "none" is a page the user opened by typing its address; anything else came from a page.
	if site := r.Header.Get("Sec-Fetch-Site"); site != "" && site != "none" {
		return reasonBrowser
	}
	if r.ContentLength != 0 && r.Method != http.MethodGet && r.Method != http.MethodHead {
		mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if err != nil || mediaType != "application/json" {
			return reasonNotJSON
		}
	}
	return ""
}
