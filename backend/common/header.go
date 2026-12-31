//nolint:revive
package common

// HeaderReader reads request headers. An [net/http.Header] and a Connect call's
// header both satisfy it.
type HeaderReader interface {
	Get(key string) string
	Values(key string) []string
}
