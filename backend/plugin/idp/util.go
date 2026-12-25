// Package idp is the plugin for Identity Provider.
//
// The server log and the audit log keep what the oauth2 and oidc packages log
// and the errors they return. Neither may carry a client secret, an authorization
// code, a token, a claim value that describes the user, or the body of a response
// to a request that carried a code or a token.
package idp

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/pkg/errors"
	"golang.org/x/oauth2"
)

// ExchangeError returns err, the failure of an OAuth2 token exchange, in a form
// that is safe to log. [oauth2.RetrieveError] can print the response body, and a
// provider can repeat the secrets of the request in its error description.
func ExchangeError(err error, secrets ...string) error {
	var retrieveErr *oauth2.RetrieveError
	if !errors.As(err, &retrieveErr) {
		return err
	}
	message := fmt.Sprintf("token endpoint returned status %d", retrieveErr.Response.StatusCode)
	if retrieveErr.ErrorCode == "" {
		return errors.New(message)
	}
	for _, detail := range []string{retrieveErr.ErrorCode, retrieveErr.ErrorDescription} {
		if detail == "" {
			continue
		}
		for _, secret := range secrets {
			if secret != "" {
				detail = strings.ReplaceAll(detail, secret, "[redacted]")
			}
		}
		message += fmt.Sprintf(" %q", detail)
	}
	return errors.New(message)
}

// ClaimNames returns the sorted names of claims, which are safe to log.
func ClaimNames(claims map[string]any) []string {
	return slices.Sorted(maps.Keys(claims))
}

// GetValueWithKey returns the value of the key in the data.
func GetValueWithKey(data map[string]any, key string) any {
	keys := strings.Split(key, ".")
	value := data[keys[0]]

	if len(keys) > 1 {
		if subData, ok := value.(map[string]any); ok {
			return GetValueWithKey(subData, strings.Join(keys[1:], "."))
		}
		return nil
	}

	return value
}
