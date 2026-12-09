package ports

import "context"

// ResolveDriver calls Identity's /me API with the verified driver's bearer token.
type DriverIdentityResolver interface {
	ResolveDriver(context.Context, string) (string, error)
}
