package main

import (
	"context"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"slices"
	"time"

	"github.com/go-chi/chi/v5"
	chimw "github.com/go-chi/chi/v5/middleware"

	"ambar/api/auth"
)

type sessionKey struct{}

// authenticated is the gate for every private route (routes.go mounts them under it): without a live
// session (cookie or Bearer) it answers 401 before any handler runs; with one, the handler reads it
// with sessionFrom. Private by default: a route inside the group can't forget to check.
func (a *api) authenticated(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token, _ := a.sessionToken(r)

		session, err := a.auth.Session(r.Context(), token)
		if err != nil {
			a.authError(w, r, err)

			return
		}

		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), sessionKey{}, session)))
	})
}

// sessionFrom is the session authenticated put on the request. Only valid inside the private group.
func sessionFrom(ctx context.Context) auth.Session {
	session, _ := ctx.Value(sessionKey{}).(auth.Session)

	return session
}

// requestLogger writes one line per request with OpenTelemetry attribute names (docs/reference/logs.md)
// and returns the request ID as X-Request-Id so a client can quote it. It logs the route pattern
// ("/v1/moments/{id}"), never the raw path or query, so IDs, tokens and emails stay out of the logs.
func requestLogger(logger *slog.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			start := time.Now()
			ww := chimw.NewWrapResponseWriter(w, r.ProtoMajor)
			requestID := chimw.GetReqID(r.Context())
			ww.Header().Set("X-Request-Id", requestID)

			next.ServeHTTP(ww, r)

			status := ww.Status()
			level := slog.LevelInfo

			switch {
			case status >= 500:
				level = slog.LevelError
			case status >= 400:
				level = slog.LevelWarn
			}

			logger.Log(r.Context(), level, "request",
				"request_id", requestID,
				"http.request.method", r.Method,
				"http.route", chi.RouteContext(r.Context()).RoutePattern(),
				"http.response.status_code", status,
				"duration_ms", time.Since(start).Milliseconds(),
				"client.address", clientIP(r),
			)
		})
	}
}

// realIP takes the client IP from CF-Connecting-IP, which Cloudflare's edge sets (overwriting whatever the
// client sent) and cloudflared passes on. Only mounted with TRUST_PROXY=true, when the Cloudflare Tunnel is
// the only way in: the API listens on 127.0.0.1 and the VPS opens no port. Not chi's RealIP: it also trusts
// True-Client-IP and the leftmost X-Forwarded-For entry, both client-controlled, which would let anyone
// dodge the rate limit.
func realIP(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if ip, err := netip.ParseAddr(r.Header.Get("CF-Connecting-IP")); err == nil {
			r.RemoteAddr = ip.String()
		}

		next.ServeHTTP(w, r)
	})
}

// clientIP is the caller's IP: the TCP peer, or the proxy-reported one after realIP.
func clientIP(r *http.Request) string {
	if host, _, err := net.SplitHostPort(r.RemoteAddr); err == nil {
		return host
	}

	return r.RemoteAddr
}

// cors lets the listed browser origins (landing, app) call the API with credentials (the session
// cookie). Other origins get no CORS headers, so browsers refuse them.
func cors(allowedOrigins []string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			origin := r.Header.Get("Origin")
			h := w.Header()
			h.Add("Vary", "Origin")

			allowed := slices.Contains(allowedOrigins, origin)
			if allowed {
				h.Set("Access-Control-Allow-Origin", origin)
				h.Set("Access-Control-Allow-Credentials", "true")
			}

			if r.Method == http.MethodOptions && r.Header.Get("Access-Control-Request-Method") != "" {
				if allowed {
					h.Set("Access-Control-Allow-Methods", "GET, POST, DELETE")
					h.Set("Access-Control-Allow-Headers", "Content-Type, Authorization")
					h.Set("Access-Control-Max-Age", "600")
				}

				w.WriteHeader(http.StatusNoContent)

				return
			}

			next.ServeHTTP(w, r)
		})
	}
}

// originGuard refuses state-changing requests sent by a browser from another site (CSRF). Requests
// without Origin (native apps, server-to-server) carry no cookie of ours to abuse and pass.
func originGuard(allowedOrigins []string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			origin := r.Header.Get("Origin")
			changes := r.Method != http.MethodGet && r.Method != http.MethodHead && r.Method != http.MethodOptions

			if changes && origin != "" && !slices.Contains(allowedOrigins, origin) {
				writeProblem(w, r, http.StatusForbidden, "forbidden", "Not allowed from this site.")

				return
			}

			next.ServeHTTP(w, r)
		})
	}
}

// noStore: API responses carry per-user data and must never be cached.
func noStore(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		next.ServeHTTP(w, r)
	})
}
