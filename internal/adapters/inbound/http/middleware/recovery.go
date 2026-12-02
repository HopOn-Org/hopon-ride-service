package middleware

import (
	"log/slog"
	"net/http"
)

func Recovery(
	logger *slog.Logger,
) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(
			w http.ResponseWriter,
			r *http.Request,
		) {
			defer func() {
				if recovered := recover(); recovered != nil {
					logger.Error(
						"HTTP panic recovered",
						"error", recovered,
					)

					http.Error(
						w,
						"Internal server error",
						http.StatusInternalServerError,
					)
				}
			}()

			next.ServeHTTP(w, r)
		})
	}
}
