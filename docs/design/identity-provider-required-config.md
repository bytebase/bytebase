# Identity providers: refuse a request that lacks a required part

Status: implemented · 2026-12-25 · BYT-10850, and BYT-10853 for D8 and D9

An identity provider request carries its settings in nested messages: a config for its type (OAuth2,
OIDC or LDAP), and inside it a field mapping that says which provider field holds the user's email,
name, phone and groups. The server reads both, but does not always check that they are there. The
rule this doc lands on: **a request that saves or tests a provider config must carry every nested
message the server reads, and the server refuses it by name before reading any of them.**

## Problem

Protobuf does not enforce that a message is present, so a missing one reaches the handler as nil.
`IdentityProviderService` checks for one of the two messages, in two of its three methods.

| Method | Config matches the provider type | Field mapping is present |
|---|---|---|
| `CreateIdentityProvider` | Checked | Not checked |
| `UpdateIdentityProvider`, when the update mask names `config` | Checked | Not checked |
| `TestIdentityProvider` | Not checked | Not checked |

A request that lacks an unchecked part fails with `INTERNAL` and "internal error". The caller cannot
tell what to correct. The console always sends both parts, so this affects callers that use the API
directly.

## Principle

> What a request must carry is checked once, where the request arrives. What the database holds is
> read as it is, and a part it lacks reads as empty.

## Decisions

**D1 · Two parts are required, for every provider type.** The config whose kind matches the
provider's type, and the field mapping inside it. The type is the stored provider's for an update,
and the request's otherwise.

**D2 · One check serves every method.** `validIdentityProviderConfig` already checks the config for
create and update. It also checks the field mapping, and `TestIdentityProvider` calls it too. It runs
before anything else reads the config, and after the checks on permission, license and external URL,
so those answer as they do today. An update with `allow_missing` whose provider does not exist is a
create, and gets the check there.

A `buf.validate` rule on the proto fields was rejected. That validation runs on every request, so it
would also refuse an update that sends an incomplete config but leaves `config` out of its mask, which
works today. It also cannot match the config to a stored provider's type, so the handler would still
need its own check.

**D3 · The answer is `INVALID_ARGUMENT` and names the missing part.** It uses the field's path in
the provider, such as `config.oauth2_config` or `config.oauth2_config.field_mapping`.

The API definition marks the field mapping as `REQUIRED`, so the generated API docs say it too. This
is documentation, and nothing enforces it. `config` is not marked, because an update that leaves it
out of the mask does not need it.

**D4 · The check is about presence, not content.** An empty field mapping, or an empty identifier in
it, is saved as today and refused when the provider is used. The provider packages in
`backend/plugin/idp` already refuse every empty value they need. Moving those checks to the save would
refuse configs that the API accepts now, which is a separate change.

**D5 · A missing field mapping is not read as an empty one.** That would also avoid the failure, but
it would save a provider that nobody can sign in with and tell the caller that all is well.

**D6 · A stored provider that lacks a part stays readable.** The API has never saved one, but a row
written by hand can lack a part. One such row must not stop an administrator from listing the
workspace's providers or from repairing it. So code that reads a stored config treats a missing part
as empty, and the check in D4 then refuses to sign anyone in with it.

**D7 · An update never replaces a stored secret it could not read.** An update that leaves out the
client secret or bind password keeps the stored one. If the stored config cannot be decoded, the
secret in it cannot be kept, so the update is refused with `INVALID_ARGUMENT` and asks for the secret.

**D8 · A saved secret goes only where it was saved to go (BYT-10853).** The API never returns a client
secret or bind password, so a caller who can change a provider may not know it. A test or an update
that leaves the secret out uses the saved one only when the settings that decide where it goes are the
saved ones. Otherwise the request is refused with `INVALID_ARGUMENT` and asks for the secret. The
update needs the rule as much as the test does, because the next test or sign-in uses what it saved.
The provider page asks for the secret as soon as one of these settings changes. Settings are compared
as the server uses them, so leaving out the LDAP port is the same as naming the protocol's default.

| Type | Settings that decide where the secret goes |
|---|---|
| OAuth2 | Token URL, skip TLS verification |
| OIDC | Issuer, skip TLS verification |
| LDAP | Host, port, security protocol, skip TLS verification |

The SMTP password follows the same rule in `fillStoredSMTPPassword`.

**D9 · An update saves every field it names, or none.** The server saves `title`, `domain` and `config`,
and `config` is replaced whole. An update that names anything else, a field inside `config` included,
is refused with `INVALID_ARGUMENT`, which names the path. A skipped path would be reported as saved,
and D8 would not see the change. An update that names no field is refused too.

## What the server answers

The first table covers a request that would be accepted today, apart from the part it lacks. It holds
for all three provider types.

| The request | Create, or update of `config` | Test |
|---|---|---|
| Has no config, or a config for another provider type | `INVALID_ARGUMENT`, as today; the message now names the config it needs | `INVALID_ARGUMENT`; the message names the config it needs |
| Has the config without a field mapping | `INVALID_ARGUMENT`; the message names the field mapping | `INVALID_ARGUMENT`; the message names the field mapping |
| Has both | As today | As today |

A test that leaves out the client secret or bind password takes it from the stored provider that the
request names. When that gives no secret, the answer says what is missing, and it is the same for all
three provider types.

| The request leaves out the secret and names | Answer |
|---|---|
| No provider, or something that is not a provider name | `INVALID_ARGUMENT`; the message names the secret |
| A provider that does not exist | `NOT_FOUND`; the message names the provider |
| A provider of another type, or one whose config cannot be decoded | The one for an empty secret; the message says that the secret is required |
| A provider saved with another address or other TLS settings | `INVALID_ARGUMENT`; the message names the secret (D8) |

| The stored provider lacks its field mapping | Answer |
|---|---|
| Get or list it | Returned with an empty field mapping |
| Update its title or domain | Saved, and returned with an empty field mapping |
| Update its `config` with a complete one | Saved, which repairs it |
| Sign in with it | Refused; the message says that the mapping's identifier is required |

A stored provider whose config is empty, or cannot be decoded, gets the same answers, with three
differences. The sign-in message may name another required value. An empty config is returned as an
empty config of the provider's type, and one that cannot be decoded is not returned. An update of a
config that cannot be decoded must include the secret (D7).

## Compatibility

D8 refuses requests that work today: a test or an update that changes where the secret goes and leaves
the secret out. D9 refuses an update that names a field the server cannot save next to one it can; it
used to save only the second. Every other refused request already failed, with a less useful error.

## Scope

The check and its use in `backend/api/v1/idp_service.go`, and nil-safe reads of the stored
config there, in `auth_service_idp.go`, and in the three packages under `backend/plugin/idp`. The
error of an OAuth2 test includes its cause, as the errors of OIDC and LDAP tests do. The tests sit
beside the code and have one case per provider type for each cell of the tables above, and for a
stored config that is empty or cannot be decoded. D8 also covers the provider page.

## Out of scope

- Checking values at save time (D4).
- The `INTERNAL` code that a test returns when a required value is empty.
