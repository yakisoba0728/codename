//go:build integration

package postgres_test

// bearerSessionToken reads the session credential of a finishLogin reply.
// These tests sign in without sessionTransport, which defaults to the bearer
// transport, so the reply carries the token; the cookie transport would leave
// it out (ruling web-ui-v02 R-1).
func bearerSessionToken(token *string) string {
	if token == nil {
		return ""
	}
	return *token
}
