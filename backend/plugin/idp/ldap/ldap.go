// Package ldap is the plugin for LDAP Identity Provider.
package ldap

import (
	"crypto/tls"
	"fmt"
	"log/slog"
	"strings"
	"unicode/utf8"

	"github.com/go-ldap/ldap/v3"
	"github.com/pkg/errors"

	"github.com/bytebase/bytebase/backend/common"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
)

// ErrInvalidCredentials marks an authentication failure caused by the submitted
// username or password — the user filter matched no one, or the directory
// rejected the bind — as opposed to connectivity or configuration failures.
// Callers surface it as Unauthenticated rather than Internal.
var ErrInvalidCredentials = errors.New("invalid credentials")

// IdentityProvider represents an LDAP Identity Provider.
type IdentityProvider struct {
	config IdentityProviderConfig
}

// IdentityProviderConfig is the configuration to be consumed by the LDAP
// Identity Provider.
type IdentityProviderConfig struct {
	// Host is the hostname or IP address of the LDAP server, e.g.
	// "ldap.example.com".
	Host string `json:"host"`
	// Port is the port number of the LDAP server, e.g. 389. When not set, the
	// default port of the corresponding security protocol will be used, i.e. 389
	// for StartTLS and 636 for LDAPS.
	Port int `json:"port"`
	// SkipTLSVerify controls whether to skip TLS certificate verification.
	SkipTLSVerify bool `json:"skipTlsVerify"`
	// BindDN is the DN of the user to bind as a service account to perform
	// search requests.
	BindDN string `json:"bindDn"`
	// BindPassword is the password of the user to bind as a service account.
	BindPassword string `json:"bindPassword"`
	// BaseDN is the base DN to search for users, e.g. "ou=users,dc=example,dc=com".
	BaseDN string `json:"baseDn"`
	// UserFilter is the filter to search for users, e.g. "(uid=%s)".
	UserFilter string `json:"userFilter"`
	// SecurityProtocol is the security protocol to be used for establishing
	// connections with the LDAP server.
	SecurityProtocol storepb.LDAPIdentityProviderConfig_SecurityProtocol `json:"securityProtocol"`
	// FieldMapping is the mapping of the user attributes returned by the LDAP
	// server.
	FieldMapping *storepb.FieldMapping `json:"fieldMapping"`
}

// NewIdentityProvider initializes a new LDAP Identity Provider with the given
// configuration.
func NewIdentityProvider(config IdentityProviderConfig) (*IdentityProvider, error) {
	for v, field := range map[string]string{
		config.Host:                         "host",
		config.BindDN:                       "bindDn",
		config.BindPassword:                 "bindPassword",
		config.BaseDN:                       "baseDn",
		config.UserFilter:                   "userFilter",
		config.FieldMapping.GetIdentifier(): "fieldMapping.identifier",
	} {
		if v == "" {
			return nil, errors.Errorf("the field %q is empty but required", field)
		}
	}

	config.Port = EffectivePort(config.Port, config.SecurityProtocol)

	return &IdentityProvider{
		config: config,
	}, nil
}

// EffectivePort returns the port to connect to: port, or the default of the
// security protocol when port is not set.
func EffectivePort(port int, protocol storepb.LDAPIdentityProviderConfig_SecurityProtocol) int {
	if port > 0 {
		return port
	}
	if protocol == storepb.LDAPIdentityProviderConfig_LDAPS {
		return 636
	}
	return 389
}

func (p *IdentityProvider) dial() (*ldap.Conn, error) {
	tlsConfig := &tls.Config{
		ServerName:         p.config.Host,
		InsecureSkipVerify: p.config.SkipTLSVerify,
	}
	switch p.config.SecurityProtocol {
	case storepb.LDAPIdentityProviderConfig_LDAPS:
		url := fmt.Sprintf("ldaps://%s:%d", p.config.Host, p.config.Port)
		conn, err := ldap.DialURL(url, ldap.DialWithTLSConfig(tlsConfig))
		if err != nil {
			return nil, errors.Errorf("dial TLS: %v", err)
		}
		return conn, nil
	case storepb.LDAPIdentityProviderConfig_START_TLS:
		url := fmt.Sprintf("ldap://%s:%d", p.config.Host, p.config.Port)
		conn, err := ldap.DialURL(url)
		if err != nil {
			return nil, errors.Errorf("dial: %v", err)
		}
		if err := conn.StartTLS(tlsConfig); err != nil {
			_ = conn.Close()
			return nil, errors.Errorf("start TLS: %v", err)
		}
		return conn, nil
	default:
		url := fmt.Sprintf("ldap://%s:%d", p.config.Host, p.config.Port)
		conn, err := ldap.DialURL(url)
		if err != nil {
			return nil, errors.Errorf("dial: %v", err)
		}
		return conn, nil
	}
}

// Connect establishes a connection using the bind DN and bind password.
func (p *IdentityProvider) Connect() (*ldap.Conn, error) {
	conn, err := p.dial()
	if err != nil {
		return nil, err
	}

	// Bind with a system account
	err = conn.Bind(p.config.BindDN, p.config.BindPassword)
	if err != nil {
		_ = conn.Close()
		return nil, errors.Errorf("bind: %v", err)
	}
	return conn, nil
}

// Authenticate authenticates the user with the given username and password.
func (p *IdentityProvider) Authenticate(username, password string) (*storepb.IdentityProviderUserInfo, error) {
	entry, err := p.searchAndBind(username, password, p.mappedAttributes())
	if err != nil {
		return nil, err
	}
	return p.userInfoFromEntry(entry), nil
}

// TestAuthenticate runs the same flow as Authenticate but requests every user
// attribute of the matched entry, returning them alongside the mapped user
// info so admins can verify their field mapping against real directory data.
func (p *IdentityProvider) TestAuthenticate(username, password string) (*storepb.IdentityProviderUserInfo, map[string]string, error) {
	// "*" requests all user attributes for the discovery view, but operational
	// attributes (e.g. OpenLDAP entryUUID) are only returned when named explicitly.
	// Append the mapped attributes so a mapping onto an operational attribute is
	// still returned here, matching what real Authenticate requests — otherwise the
	// test could report a mapped value as missing when sign-in would actually work.
	entry, err := p.searchAndBind(username, password, append([]string{"*"}, p.mappedAttributes()...))
	if err != nil {
		return nil, nil, err
	}
	return p.userInfoFromEntry(entry), entryAttributes(entry), nil
}

// searchAndBind searches for the user matching the configured filter, binds as
// the matched entry to verify the password, and returns the entry carrying the
// requested attributes.
func (p *IdentityProvider) searchAndBind(username, password string, attributes []string) (*ldap.Entry, error) {
	conn, err := p.Connect()
	if err != nil {
		return nil, errors.Errorf("connect: %v", err)
	}
	defer func() { _ = conn.Close() }()

	sr, err := conn.Search(
		ldap.NewSearchRequest(
			p.config.BaseDN,
			ldap.ScopeWholeSubtree,
			ldap.NeverDerefAliases,
			0,
			0,
			false,
			strings.ReplaceAll(p.config.UserFilter, "%s", ldap.EscapeFilter(username)),
			attributes,
			nil,
		),
	)
	if err != nil {
		return nil, errors.Errorf("search user DN: %v", err)
	}
	if len(sr.Entries) == 0 {
		// Log detailed information for admin troubleshooting
		slog.Error("LDAP authentication failed: user filter matched no users",
			slog.String("username", username),
			slog.String("filter", p.config.UserFilter),
			slog.String("base_dn", p.config.BaseDN),
			slog.String("hint", "filter may be too restrictive or user does not exist in the directory"),
		)
		// Return generic error to prevent information disclosure
		return nil, ErrInvalidCredentials
	} else if len(sr.Entries) > 1 {
		// Log detailed information for admin troubleshooting
		slog.Error("LDAP authentication failed: user filter matched multiple users",
			slog.String("username", username),
			slog.Int("matched_count", len(sr.Entries)),
			slog.String("filter", p.config.UserFilter),
			slog.String("base_dn", p.config.BaseDN),
			slog.String("hint", "filter is too broad and needs to be more specific"),
		)
		// Return generic error to prevent information disclosure
		return nil, errors.New("authentication configuration error, please contact your administrator")
	}
	entry := sr.Entries[0]

	// Bind as the user to verify their password
	err = conn.Bind(entry.DN, password)
	if err != nil {
		return nil, bindError(err)
	}
	return entry, nil
}

// bindError classifies a failed bind: a credential the directory rejected
// becomes ErrInvalidCredentials, anything else stays a generic server error.
// The directory's own diagnostic is logged and kept in the message — AD's
// result 49 sub-codes distinguish a wrong password (data 52e) from an
// expired (532), disabled (533), or locked (775) account, which login hides
// behind a generic 401 but the admin test-sign-in flow and operators need.
func bindError(err error) error {
	if ldap.IsErrorWithCode(err, ldap.LDAPResultInvalidCredentials) {
		slog.Warn("LDAP authentication failed: bind rejected",
			slog.String("hint", "wrong password, or an expired/disabled/locked directory account — see the result data code"),
			slog.String("error", err.Error()),
		)
		return errors.Wrapf(ErrInvalidCredentials, "bind user: %v", err)
	}
	return errors.Errorf("bind user: %v", err)
}

// mappedAttributes returns the attributes to request for the configured field
// mapping, skipping unset mappings: LDAP servers only return explicitly
// requested attributes.
func (p *IdentityProvider) mappedAttributes() []string {
	attributes := []string{"dn", p.config.FieldMapping.Identifier}
	for _, attribute := range []string{p.config.FieldMapping.DisplayName, p.config.FieldMapping.Phone} {
		if attribute != "" {
			attributes = append(attributes, attribute)
		}
	}
	return attributes
}

func (p *IdentityProvider) userInfoFromEntry(entry *ldap.Entry) *storepb.IdentityProviderUserInfo {
	userInfo := &storepb.IdentityProviderUserInfo{
		Identifier:  entry.GetAttributeValue(p.config.FieldMapping.Identifier),
		DisplayName: entry.GetAttributeValue(p.config.FieldMapping.DisplayName),
	}
	// Only set phone if it's valid, matching the OAuth2/OIDC providers. This value
	// is persisted as principal.phone on first sign-in, and the user APIs reject
	// non-E.164 phones, so a raw directory value (local number, extension) must not
	// leak through.
	if phone := entry.GetAttributeValue(p.config.FieldMapping.Phone); phone != "" {
		if err := common.ValidatePhone(phone); err == nil {
			userInfo.Phone = phone
		}
	}
	return userInfo
}

// entryAttributes flattens an LDAP entry into a display map: multi-valued
// attributes are comma-joined and non-UTF-8 values are replaced with a
// placeholder.
func entryAttributes(entry *ldap.Entry) map[string]string {
	attributes := map[string]string{"dn": entry.DN}
	for _, attribute := range entry.Attributes {
		values := make([]string, 0, len(attribute.Values))
		for _, value := range attribute.Values {
			if utf8.ValidString(value) {
				values = append(values, value)
			} else {
				values = append(values, "<binary>")
			}
		}
		attributes[attribute.Name] = strings.Join(values, ", ")
	}
	return attributes
}
