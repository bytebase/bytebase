# Session lifetime: short access tokens and a working inactivity timeout

Status: proposal · 2026-12-17

Fix the web access token at 1 hour and remove its setting, then make the inactivity timeout work.
Admins keep two settings: how long a login lasts, and how long it can sit idle. The inactivity
timeout stays optional and is off by default.

## Problem

Two session settings give admins less protection than they suggest.

1. **Access tokens can live too long.** Access tokens are stateless by design: Bytebase keeps no record
   of them and cannot revoke one, so a token's lifetime is the only limit on a stolen one. The default
   is 1 hour, but the server sets no upper limit on `access_token_duration`, so an admin can set 7
   days, and then logging out does not stop a stolen token for a week.
2. **The inactivity timeout does not work reliably.** Only the browser enforces
   `inactive_session_timeout`, so closing the tab skips it. In an open tab, the permission check that
   `AuthGate` makes every 5 minutes counts as user activity and keeps resetting the timer. This comes
   from reading the code and still needs a test to confirm it.

Deactivated users are not part of this problem. Bytebase checks the user on every request, so they are
blocked whatever their token says.

## Goals

- A stolen access token stops working within 1 hour, in every workspace.
- An idle session ends, whether the tab is open or closed.
- Admins have only settings that change something they can observe.
- GitOps runs of any length keep working.

Not in scope: MCP sessions, the 7-day default login length, and idle timeouts under 1 hour.

## Benefits

| Change | What improves | Who logs in more often |
| --- | --- | --- |
| Fixed 1-hour access token | Logout and password changes take full effect within 1 hour. Admins cannot weaken security with a setting that saves users no logins | Nobody; the browser renews the token in the background |
| Working inactivity timeout | The setting does what it says, unattended sessions close, and customers get a true answer in security reviews | Only idle users, in workspaces that turned it on |

## Product research

Comparable admin products let admins control login length, idle time or both.

| Product | Login length | Idle timeout |
| --- | --- | --- |
| [Google Cloud](https://docs.cloud.google.com/docs/security/bps-for-protecting-developer-credentials) | 16 hours for newer customers; 1–24 hours | Not documented there |
| [Okta Admin Console](https://help.okta.com/en-us/content/topics/security/policies/configure-admin-session.htm) | 12 hours recommended; up to 24 hours | 15 minutes recommended; up to 2 hours |
| [Teleport](https://goteleport.com/docs/reference/deployment/config/) | 12 hours | 10 minutes (web) |
| [Tailscale admin console](https://tailscale.com/docs/account/admin-console-session-timeout) | 30 days | Off; 5 minutes to 30 days |
| [Cloudflare Access](https://developers.cloudflare.com/cloudflare-one/access-controls/access-settings/session-management/) | 24 hours; up to 1 month | Not documented there |
| Bytebase today | 7 days; 1 hour or more | Off; 1 hour or more |

The standards point the same way:

- Access tokens should last [one hour or less](https://www.rfc-editor.org/rfc/rfc6750#section-5.3).
  Google user tokens [expire after one hour](https://docs.cloud.google.com/docs/authentication/token-types).
- Refresh tokens should [expire when unused](https://www.rfc-editor.org/rfc/rfc9700#section-4.14) for
  some time.
- Session timeouts must be
  [enforced on the server](https://cheatsheetseries.owasp.org/cheatsheets/Session_Management_Cheat_Sheet.html).

## Design

### 1. Access tokens last 1 hour, with no setting

- Issue every web access token for 1 hour and remove the setting from the UI.
- Refuse any access token issued more than 1 hour ago. This also stops long-lived tokens issued before
  the upgrade.

**Why remove it.** Browsers renew the token silently, so a longer one saves users no logins. It only
gives a stolen token more time. Login length (`refresh_token_duration`) is the setting that controls
how often people log in.

**Why 1 hour.** It is within the standard and already the default.
[Alternatives](#use-a-15-minute-access-token) compares it with 15 minutes.

### 2. The server ends idle sessions

The inactivity timeout is optional. It is off by default, and an admin can turn it on for a workspace on
the Enterprise or new Cloud plan. While it is off, sessions end only when the login length runs out, as
today.

Refresh tokens are issued and used the same way with the timeout on or off. The timeout only adds one
check when a refresh token is used. Bytebase replaces the refresh token on each renewal, and
`web_refresh_token.created_at` records when. In `AuthService.Refresh`, if the timeout is set, refuse and
delete the session when:

```text
now - created_at > 1 hour + inactivity timeout
```

The extra hour is needed because a user can be active until the access token expires without renewing
it. No schema change is needed.

### 3. The browser counts only real activity

- Count clicks, typing, page changes and login. Stop counting API requests, so the 5-minute permission
  check no longer resets the timer.
- When a tab opens or the computer wakes, check the last activity time before recording anything new. If
  the session is already past its limit, log out at once.
- Keep the existing warning and its "Stay signed in" button. It appears only when the timeout is on and
  nobody has clicked or typed in any tab for the timeout minus 3 minutes. Tabs share one last-activity
  time, so "Stay signed in" or any activity in one tab clears the warning in all of them within a second.

**Why both checks.** The server cannot tell a person from a background request, so the browser handles
open tabs. The browser cannot act once it is closed, so the server handles the rest.

## What users see with the inactivity timeout

Active users notice nothing. Idle users get a 3-minute warning, then have to log in again. Nothing
changes in workspaces that leave the timeout off.

The admin picks the timeout: with 1 hour, users log in again each morning; with 24 hours, only after a
day away. With a 1-hour timeout and the default 7-day login length:

| Situation | Today | After this change |
| --- | --- | --- |
| Keeps working | Logs in again after 7 days | Same |
| Walks away with the tab open | Usually stays logged in, because background checks reset the timer | Warning at 57 minutes, sign-in page at 1 hour |
| Closes the browser or laptop, back within 1 hour | Still logged in | Same |
| Closes the browser or laptop, back after 1 hour | Usually still logged in | Sign-in page right away |
| Uses several tabs | Tabs share one timer | Same: activity in any tab keeps all of them logged in, and they log out together |

- **During the warning:** any click or key press, in any tab, keeps the user logged in. So does "Stay
  signed in".
- **After logging in again:** the user returns to the page they were on. Work that was not saved, such
  as a half-filled form, can be lost. The warning gives them time to save it.
- **Watching something run:** watching without clicking or typing counts as idle. A rollout keeps
  running on the server, but a query running in the SQL editor, or the AI assistant working in the page,
  may stop.

**Why the sign-in page, not a login dialog over the current page.** `SessionExpiredSurface` is such a
dialog, and it would keep unsaved work. But query results would stay visible behind it on an unattended
screen, which is what the timeout is meant to prevent.

## Compatibility and rollout

GitOps needs no change. The server runs the DDL and the CI job only polls for the result, so an expired
token never stops a DDL.

| Who | What happens | Action needed |
| --- | --- | --- |
| CI with a service account key | Signs in again when its 1-hour token expires, as today | None |
| CI with workload identity | Signs in again while the CI job can still provide an ID token, as today | None |
| CI with `--access-token` | The job fails if it runs past the token's expiry; the running DDL continues, but later stages do not start | Use workload identity or a service account |
| Connected AI tools (MCP) | Nothing changes. They have their own tokens: 1 hour for access, and 30 days without use before reconnecting | None |
| Scripts that log in as a person | Their token lasts 1 hour, whatever was configured | Use a service account |
| Terraform users | The API still accepts `access_token_duration` but ignores it | None now; remove it when the provider drops it |
| Workspaces with an inactivity timeout set | Idle users are really logged out | Mention it in the release notes |

Ship it as two PRs:

1. **Fixed access token**, labeled breaking.
2. **Inactivity timeout**, with the server and browser changes together.

Tests cover an access token older than 1 hour, an idle and an active renewal, and background requests
leaving the browser timer alone. Before release, run one CI job for longer than 1 hour with workload
identity.

## Alternatives considered

### Use a 15-minute access token

Safer in a few cases, but not in the worst one, and it interrupts people more often.

| Situation | 15 minutes | 1 hour |
| --- | --- | --- |
| Only the access token is stolen | Works for up to 15 minutes | Up to 1 hour |
| Browser closed, 1-hour inactivity timeout | Session ends after 1 to 1¼ hours | After 1 to 2 hours |
| Admin SQL terminal | A statement must be run again every 15 minutes | Every hour |
| Renewals in an 8-hour day | About 32 | About 8 |

- **Better:** a stolen access token, including after a logout or password change, stops sooner. Idle
  sessions end closer to the limit.
- **No difference:** deactivated users are blocked on their next request either way. Someone who steals
  the browser's cookies gets the refresh token too, so they can keep renewing until the login length
  ends.
- **Worse:** the terminal is interrupted four times as often. Each renewal also replaces the refresh
  token, so a dropped network at that moment forces a new login.

**Why 1 hour is better now.** The gain is small, because the worst case is limited by login length, not
token length. Move to 15 minutes once the terminal can reconnect and resend a refused statement by
itself, or when customers need inactivity timeouts under 1 hour. It is then one constant to change.

### Keep the setting, with a 24-hour maximum

- **Better:** less disruptive for workspaces that use the setting, and it rules out 7-day tokens.
- **Worse:** a stolen token can still work for a day, and the server can end an idle session up to a day
  late. Admins also keep a setting that is easy to confuse with login length.

**Why removing it is better.** A longer token has no good use. Browsers renew silently, and scripts
should use a service account, whose token is already fixed at 1 hour. One value is also simpler to test
and explain.

### Record each session's last activity on the server

- **Better:** more exact. A closed session could end within about a minute of the limit, not up to 1
  hour late.
- **Worse:** access tokens do not say which session they belong to, so that link has to be added.
  Requests then need a session check, and activity needs regular database writes.

**Why the refresh token is better.** It already records when a session last renewed, so this needs no
new data and no work on normal requests. The exact version would still need the browser change, because
the server sees background requests as activity either way.

### Keep a list of revoked access tokens

- **Better:** logout and password changes would stop a stolen access token at once.
- **Worse:** every request needs another check, every server must see new entries quickly, and old
  entries need cleaning up.

**Why a short token is better.** It closes the same gap within 1 hour with nothing to store.
Deactivation, the most urgent case, already takes effect on the next request. If password changes need
to be instant too, a lighter follow-up is to store a "sessions valid from" time on the user, which
Bytebase already loads on every request.

## Accepted limits

- After logout, a stolen access token can work for up to 1 hour.
- With the browser closed, an idle session can end up to 1 hour late.
- A script using a stolen session can look active until the login length ends, 7 days by default.
  Security-conscious customers should set it to 24 hours or less.
