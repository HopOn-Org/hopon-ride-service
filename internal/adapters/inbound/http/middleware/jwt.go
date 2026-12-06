package middleware

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/MicahParks/keyfunc/v3"
	"github.com/golang-jwt/jwt/v5"
)

type contextKey string

const claimsKey contextKey = "keycloak_claims"

type Claims struct {
	UserID    string
	Roles     map[string]bool
	ExpiresAt time.Time
}

type Auth struct {
	JWKS     keyfunc.Keyfunc
	Issuer   string
	Audience string
}

func NewAuth(
	jwksURL string,
	issuer string,
	audience string,
) (*Auth, error) {
	jwks, err := keyfunc.NewDefault(
		[]string{jwksURL},
	)
	if err != nil {
		return nil, err
	}

	return &Auth{
		JWKS:     jwks,
		Issuer:   issuer,
		Audience: audience,
	}, nil
}

func (a *Auth) RequireAuth(
	next http.Handler,
) http.Handler {
	return http.HandlerFunc(func(
		w http.ResponseWriter,
		r *http.Request,
	) {
		header := r.Header.Get("Authorization")
		parts := strings.Fields(header)

		if len(parts) != 2 ||
			!strings.EqualFold(parts[0], "Bearer") {
			http.Error(
				w, "Missing bearer token",
				http.StatusUnauthorized,
			)
			return
		}

		claims := jwt.MapClaims{}

		token, err := jwt.ParseWithClaims(
			parts[1],
			claims,
			a.JWKS.Keyfunc,
			jwt.WithValidMethods([]string{"RS256"}),
			jwt.WithIssuer(a.Issuer),
			jwt.WithAudience(a.Audience),
			jwt.WithExpirationRequired(),
		)

		if err != nil || !token.Valid {
			http.Error(
				w, "Invalid access token",
				http.StatusUnauthorized,
			)
			return
		}

		sub, err := claims.GetSubject()
		if err != nil || sub == "" {
			http.Error(
				w, "Invalid token subject",
				http.StatusUnauthorized,
			)
			return
		}

		userClaims := Claims{
			UserID: sub,
			Roles:  make(map[string]bool),
		}
		expires, _ := claims.GetExpirationTime()
		userClaims.ExpiresAt = expires.Time

		if realm, ok := claims["realm_access"].(map[string]any); ok {
			if roles, ok := realm["roles"].([]any); ok {
				for _, value := range roles {
					if role, ok := value.(string); ok {
						userClaims.Roles[role] = true
					}
				}
			}
		}

		ctx := context.WithValue(
			r.Context(),
			claimsKey,
			userClaims,
		)

		next.ServeHTTP(
			w,
			r.WithContext(ctx),
		)
	})
}

func GetClaims(ctx context.Context) (Claims, bool) {
	value, ok := ctx.Value(claimsKey).(Claims)
	return value, ok
}
