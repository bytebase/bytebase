# Session lifetime: sessions the server can end, and a 15-minute inactivity timeout

Status: in progress · 2026-12-26

Admins keep two settings: how long a login lasts, and how long it can sit idle. The inactivity timeout
stays optional and off by default, and can be as short as 15 minutes. To enforce it, every web access
token belongs to a session that the server checks on each request.

The fixed 1-hour access token already shipped in
[#22529](https://github.com/bytebase/bytebase/pull/22529). This version replaces the earlier plan to
check idle time only when a session renews. That plan ended a closed session up to 1 hour late, which is
too loose for a 15-minute timeout.

## Problem

1. **The server cannot end a session.** An access token does not say which session it belongs to, so it
   works for up to 1 hour after logout, a password change or an idle timeout.
2. **Only the browser enforces the inactivity timeout.** The server stores `inactive_session_timeout`
   but never reads it when it checks a request.
3. **The browser measures the wrong thing.** Every API response except `GetCurrentUser` counts as
   activity. The permission check that `AuthGate` makes every 5 minutes therefore keeps an idle tab
   logged in, and opening a page resets the timer before it can act.
4. **Logout can fail silently.** If the request fails, for example when a laptop wakes without a network,
   the page shows sign-in but the session is still valid.
5. **A session can grow.** Switching workspace replaced any access token with a fresh 1-hour one, without
   a refresh token, so one stolen token could be renewed forever.
6. **WebSockets accept any origin.** Session cookies are `SameSite=Strict`, which stops other sites but
   not another subdomain of the same site.

## Goals

- Logout, a password change and the inactivity timeout stop every token of the session at once.
- An idle session ends on time, whether the tab is open or closed.
- Admins can choose 15 minutes, and can tell when the timeout is off.
- Nothing changes for service accounts, workload identities and running GitOps jobs.

Not in scope: MCP sessions after they are approved, and the 7-day default login length.

## Product research

Comparable admin products let admins control login length, idle time or both.

| Product | Login length | Idle timeout |
| --- | --- | --- |
| [Google Cloud](https://docs.cloud.google.com/docs/security/bps-for-protecting-developer-credentials) | 16 hours for newer customers; 1–24 hours | Not documented there |
| [Okta Admin Console](https://help.okta.com/en-us/content/topics/security/policies/configure-admin-session.htm) | 12 hours recommended; up to 24 hours | 15 minutes recommended; up to 2 hours |
| [Teleport](https://goteleport.com/docs/reference/deployment/config/) | 12 hours | 10 minutes (web) |
| [Tailscale admin console](https://tailscale.com/docs/account/admin-console-session-timeout) | 30 days | Off; 5 minutes to 30 days |
| [Cloudflare Access](https://developers.cloudflare.com/cloudflare-one/access-controls/access-settings/session-management/) | 24 hours; up to 1 month | Not documented there |
| [Snowflake](https://docs.snowflake.com/en/user-guide/session-policies) | No limit by default | 4 or 18 hours by account; 5 minutes to 24 hours |
| [Atlassian](https://support.atlassian.com/security-and-access-policies/docs/update-idle-session-duration/) | Separate setting | 30 days; 15 minutes to 30 days, or off |
| Bytebase today | 7 days; 1 hour or more | Off; whole hours on the settings page |

The standards point the same way:

- PCI DSS 8.2.8 requires [logging in again after 15 idle minutes](https://www.pcisecuritystandards.org/faqs/1147/).
  A locked workstation can satisfy it, so not every customer needs it from Bytebase.
- NIST requires a session to end when
  [either the overall or the inactivity limit is reached](https://pages.nist.gov/800-63-4/sp800-63b/session).
- OWASP requires the timeout to be
  [enforced on the server](https://owasp.org/www-project-web-security-testing-guide/stable/4-Web_Application_Security_Testing/06-Session_Management_Testing/07-Testing_Session_Timeout).
- Refresh tokens should
  [expire when unused, and reuse should be detected](https://www.rfc-editor.org/rfc/rfc9700#section-4.14).
  This design refuses a reused token but does not [detect theft](#detect-a-stolen-refresh-token).

## Design

### 1. Switching workspace never extends a session

- With a refresh token, the session keeps its end, and an ended session is refused.
- Without one, the new access token expires when the presented one does and stays in the same session.

### 2. Every web access token belongs to a session

One row in the existing `web_refresh_token` table is one session. Add one column, `session_id`. It is
unique, has a generated default, and stays the same when the refresh token is replaced.

- All of this state is in PostgreSQL, with no cache in the server. A deployment can have one replica or
  many, and a session ended on one replica is refused by every other on its next request.
- The access token carries the session ID. On each request, the server looks up the session and refuses it
  if it is gone, past its end or idle. The server already looks up the user on each request, so this adds
  one indexed read. The admin terminal checks each message. The SQL editor's language server checks once a
  minute, as it does for the user today, because it gets a request on nearly every keystroke.
- Renewing updates the row in place. The session keeps its ID, and a password change on one replica cannot
  miss a session that another replica is renewing.
- Logout deletes the row, so it now takes effect on the next request. It finds the row by session ID, so it
  also works when another tab has just renewed. If the row cannot be deleted, logout returns an error and
  keeps the cookies.
- A password change ends every other session and gives the browser that made it a new one with the same end.
  Today it deletes the caller's session too, which goes unnoticed while the access token lasts. With session
  checks, a user forced to change a password at login would have to log in twice.
- The password and the sessions, the new one included, change in one transaction. Today a failed deletion is
  only logged, so old sessions could outlive the change. `bytebase recovery reset-password` ends sessions too.
- `/mcp` accepts browser access tokens and checks their session as well.
- Approving an MCP connection needs a live session. Otherwise a stolen access token could be turned into a
  grant that renews itself.

Tokens without a session keep working until they expire, at most 1 hour. These are service accounts,
workload identities, scripts that log in as a person, and browser tokens issued before the upgrade.

### 3. The server ends idle sessions

Add a `last_active_at` column in the PR that starts reporting activity. Added earlier, it would hold only
the login time, and turning the timeout on would log out people who are working.

A session is idle when `now - last_active_at` is greater than the timeout of the workspace the access token
is for. Any request on an idle session is refused, including a renewal, which also deletes it. The timeout
is read in the same query as the session, so it costs no extra round trip.

- **The browser reports activity.** While someone is clicking, typing or changing pages, it sends one small
  request, `AuthService.ReportActivity`, at most once a minute. Like any request, it is refused on an
  idle session, so it cannot revive one.
- **Other requests do not count.** The server cannot tell a person from a background request.
- **It reports even when the timeout is off,** so turning it on does not log out people who are working.
- **The plan is checked only when an admin sets the timeout.** Turning it off never needs the plan.

### 4. The browser logs out on time

- Count clicks, typing, going back or forward, opening a page and login. Stop counting API requests.
- When the computer wakes, check the last activity time before recording anything new. If the session is past
  its limit, go to the sign-in page at once. When a page opens, the server has already made that check.
- Keep the warning 3 minutes before the end. Activity in any tab clears it in all of them.
- If logout fails or cannot reach the server, say so, instead of showing the sign-in page as if it had
  worked. An idle logout always shows the sign-in page, because the server ends that session by itself.

### 5. The settings page

- A switch, **Sign out inactive users**, off by default.
- When on, a number of minutes. It starts at 15, which is also the minimum.
- Off is saved as `0`. The page never shows or saves `-1`; an existing `-1` reads as off.
- The page shows any stored value exactly, such as 90 minutes. Today it rounds down to whole hours, so
  30 minutes shows as `0`.

The API, Terraform and MCP use the same 15-minute minimum. A shorter value saved before this change stays
in effect until someone changes it.

### 6. WebSocket checks

Accept a WebSocket only from the server's own host or the configured external URL. The server's own
host includes `X-Forwarded-Host`, which a page cannot set on a WebSocket.

## What users see with the inactivity timeout

With a 15-minute timeout and the default 7-day login length:

| Situation | Today | After this change |
| --- | --- | --- |
| Keeps working | Logs in again after 7 days | Same |
| Walks away with the tab open | Usually stays logged in | Warning at 12 minutes, sign-in page at 15 |
| Closes the browser, back within 15 minutes | Still logged in | Same |
| Closes the browser, back later | Usually still logged in | Sign-in page right away |
| Uses several tabs | Tabs share one timer | Same |

- **After logging in again,** the user returns to the page they were on. Unsaved work can be lost.
- **Watching without clicking or typing counts as idle.** A rollout keeps running on the server, but a query
  in the SQL editor, or the AI assistant working in the page, may stop.

`SessionExpiredSurface` would keep unsaved work by showing a login dialog over the page. But query results
would stay visible behind it on an unattended screen, which is what the timeout is meant to prevent.

## Compatibility and rollout

| Who | What happens | Action needed |
| --- | --- | --- |
| Service accounts and workload identities | Nothing changes | None |
| Connected AI tools (MCP) | Nothing changes after approval | None |
| Scripts that log in as a person | Switching workspace no longer extends their token past 1 hour | Use a service account |
| Approving an MCP connection with an API token | Refused, because it needs a browser session | Approve it in the browser |
| Browsers logged in before the upgrade | Approving an MCP connection is refused for up to 1 hour | Sign out and in again |
| A proxy that changes `Host`, with no external URL set | The SQL editor's WebSockets are refused | Set the external URL |
| Workspaces with an inactivity timeout set | Idle users are really logged out. Someone logged in before the upgrade may have to log in once more, because older pages and tokens cannot report activity | Mention it in the release notes |
| Browser users in every workspace | Logout and password changes end the affected sessions at once | None |

Three PRs:

1. **Switching workspace never extends a session** (section 1).
2. **Session checks** (sections 2 and 6), with one migration.
3. **Inactivity timeout** (sections 3 to 5), with one migration, and the server, browser and settings page
   together.

The generated column default keeps a rolling upgrade safe: an old replica can still insert a row, and its
tokens work until they expire.

Tests cover a token used after logout, a password change and an idle timeout; the session that made the
password change; background requests leaving the timer alone; a report on an idle session; a reused refresh
token; a WebSocket from another origin; and stored values of `-1`, `0`, 30 minutes and 90 minutes. Measure
the cost of the session read before merging the second PR.

## Alternatives considered

### Check idle time only when a session renews

- **Better:** no migration, and no extra read on each request.
- **Worse:** a closed session ends up to one access token late. With a 15-minute timeout and a 1-hour token,
  that is 1 hour 15 minutes. Logout and password changes still leave a token working for up to 1 hour.

### Shorten the access token instead

- **Better:** no per-request session check. A 5-minute token would bring the limit close to the timeout.
- **Worse:** it only narrows each gap. It also interrupts the admin terminal every 5 minutes and multiplies
  renewals.

### Count every request as activity on the server

- **Better:** the browser has nothing to report.
- **Worse:** background requests would keep an idle tab logged in, which is the problem today.

### Keep a list of revoked access tokens

- **Better:** requests without a session need no lookup.
- **Worse:** it also costs a check per request, needs cleaning up, and does not help with idle time.

### Detect a stolen refresh token

- **Better:** using a replaced refresh token would end the session, so a thief who renewed first is logged
  out when the user comes back.
- **Worse:** two more columns, a session ID inside the refresh token, and a grace period so that a renewal
  whose response was lost does not look like theft. It can be added later without changing this design.

## Accepted limits

- A refresh token works once. If a thief uses a stolen one first, the user has to log in again, but the
  thief's session continues until it ends or the password changes.
- Someone using a stolen session can look active until the login length ends, 7 days by default.
  Security-conscious customers should set it to 24 hours or less.
- A session can end up to 1 minute late, because activity is reported at most once a minute, or up to 1 minute
  early if the browser closes before its last report. An open SQL editor's language server can take another
  minute to notice.
- A script holding a person's non-browser access token can use it for up to 1 hour. Only deactivating the
  user stops it sooner.
