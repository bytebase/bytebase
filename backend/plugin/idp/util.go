// Package idp is the plugin for Identity Provider.
//
// The server log and the audit log keep what the provider packages log and the
// errors they return. Neither may carry a client secret, an authorization code,
// a token, a claim value, or the body of a response to a request that carried a
// code or a token.
package idp

import (
	"maps"
	"slices"
	"strings"

	"github.com/pkg/errors"
	"golang.org/x/oauth2"
)

// ExchangeError returns err, the failure of an OAuth2 token exchange, without
// the response body. [oauth2.RetrieveError] prints the body when the response
// has no OAuth2 error code.
func ExchangeError(err error) error {
	var retrieveErr *oauth2.RetrieveError
	if errors.As(err, &retrieveErr) && retrieveErr.ErrorCode == "" {
		return errors.Errorf("token endpoint returned %s", retrieveErr.Response.Status)
	}
	return err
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
