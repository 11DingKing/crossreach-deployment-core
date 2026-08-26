package httpapi

import (
	"context"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/11DingKing/crossreach-deployment-core/internal/apperr"
	"github.com/11DingKing/crossreach-deployment-core/internal/audit"
	"github.com/11DingKing/crossreach-deployment-core/internal/domain"
)

type principalKey struct{}

type statusWriter struct {
	http.ResponseWriter
	status int
	bytes  int
}

func (w *statusWriter) WriteHeader(status int) {
	if w.status == 0 {
		w.status = status
	}
	w.ResponseWriter.WriteHeader(status)
}

func (w *statusWriter) Write(payload []byte) (int, error) {
	if w.status == 0 {
		w.WriteHeader(http.StatusOK)
	}
	count, err := w.ResponseWriter.Write(payload)
	w.bytes += count
	return count, err
}

func (s *Server) requestID(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requestID := strings.TrimSpace(r.Header.Get("X-Request-ID"))
		if requestID == "" || len(requestID) > 128 {
			generated, err := domain.NewID("req")
			if err != nil {
				writeError(w, r, apperr.Wrap(apperr.CodeInternal, "generate request id", err))
				return
			}
			requestID = generated
		}
		w.Header().Set("X-Request-ID", requestID)
		ctx := audit.WithRequestID(r.Context(), requestID)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func RequestID(ctx context.Context) string { return audit.RequestID(ctx) }

func (s *Server) accessLog(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		started := time.Now()
		writer := &statusWriter{ResponseWriter: w}
		next.ServeHTTP(writer, r)
		s.logger.InfoContext(r.Context(), "http request",
			slog.String("method", r.Method), slog.String("path", r.URL.Path),
			slog.Int("status", writer.status), slog.Int("bytes", writer.bytes),
			slog.Duration("duration", time.Since(started)), slog.String("request_id", RequestID(r.Context())))
	})
}

func (s *Server) recoverPanic(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if recovered := recover(); recovered != nil {
				s.logger.ErrorContext(r.Context(), "http panic recovered", "panic", recovered, "request_id", RequestID(r.Context()))
				writeError(w, r, apperr.New(apperr.CodeInternal, "unexpected server failure"))
			}
		}()
		next.ServeHTTP(w, r)
	})
}

func (s *Server) requireAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		header := strings.TrimSpace(r.Header.Get("Authorization"))
		parts := strings.SplitN(header, " ", 2)
		if len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") {
			writeError(w, r, apperr.New(apperr.CodeUnauthenticated, "valid bearer token is required"))
			return
		}
		actor, err := s.identity.Authenticate(r.Context(), parts[1])
		if err != nil {
			writeError(w, r, err)
			return
		}
		ctx := context.WithValue(r.Context(), principalKey{}, actor)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}
