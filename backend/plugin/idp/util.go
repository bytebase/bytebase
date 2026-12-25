// Package idp is the plugin for Identity Provider.
//
// The server log and the audit log keep what the oauth2 and oidc packages log
// and the errors they return. Neither may carry a client secret, an authorization
// code, a token, a claim value that describes the user, or the body of a response
// to a request that carried a code or a token. A provider can repeat any of these,
// in any encoding, so its text is left out rather than searched for secrets. See
// [ResponseRecorder].
package idp

import (
	"maps"
	"slices"
	"strings"
)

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
