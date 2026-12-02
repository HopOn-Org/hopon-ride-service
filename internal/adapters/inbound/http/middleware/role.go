package middleware

import "net/http"

func RequireRole(
	roles ...string,
) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(
			w http.ResponseWriter,
			r *http.Request,
		) {
			claims, ok := GetClaims(r.Context())
			if !ok {
				http.Error(
					w, "Unauthorized",
					http.StatusUnauthorized,
				)
				return
			}

			for _, role := range roles {
				if claims.Roles[role] {
					next.ServeHTTP(w, r)
					return
				}
			}

			http.Error(
				w, "Forbidden",
				http.StatusForbidden,
			)
		})
	}
}
