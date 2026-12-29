# MCP: what an agent is told after a form

Status: implemented in this pull request · 2026-12-29

A tool shows the user a form for one of two reasons: to choose a database, or to confirm an action.
**Only the user's own answer decides. Without one, the tool does not do what the form asked about, and
its result never leaves the agent to decide in the user's place.**

## Problem

When a database name matches several databases, the tool asks which one. If the user cancelled, the
agent got the result meant for a client that cannot show a form: "Multiple databases match. Specify
instance or project to narrow", with the list. Nothing said that the user was asked and had not
chosen. In Claude Code the agent narrowed by itself: it ran a query in production, and filed a change
for production.

The cause is one result for two situations: nobody was asked, and the user was asked and did not
choose. The confirmation forms already tell them apart.

## Rules

1. **An outcome has its own result.** A result meant for a client that cannot show a form is not
   reused for a user who was asked.
2. **Only a pick of a database that still matches selects one.** Anything else does nothing.
3. **An answer that picks nothing is reported as such, whatever the lookup finds on the second pass.**
   The tool looks the name up again when the answer arrives. If that lookup fails, or now finds a
   single match, the answer still stands.
4. **A result that leaves the database open tells the agent to ask the user.** It never says to
   choose, narrow or retry. It lists the matches, if the second lookup found any, so that the agent can
   ask a useful question. If there are none after a pick, it says so. Only after a pick does a lookup
   that fails keep its own error; a lookup that finds nothing has not failed.
5. **A result gives a database by its full name, and the tools take a full name as that database only.**
   A plain name can fall back to a similar one, so if the user's choice is gone by the time the agent
   calls again, a plain name could run on another database. With a full name the call fails,
   and tells the agent not to use another database in its place. It also fails when the call names
   another instance as well.

## Choosing a database

This covers every tool that looks a database up by name, today `query_database`, `get_schema` and
`propose_database_change`. They share `resolveTarget` in `backend/api/mcp/tool_resolve.go`.

| Outcome | What the agent is told |
|---|---|
| Picked, still matches | The tool goes on with it. For a statement that may write, `query_database` tells the agent to call again with that database, which shows the confirmation form |
| Picked, no longer matches | Nothing was done: the user's pick no longer matches. Ask which one they mean, do not choose. If no other database matches, ask what to do |
| Picked, but its project is kept out of MCP by then | The same, with what keeps the project out as the reason |
| Picked, but the second lookup fails | The lookup's own error. When the call named a project that is kept out of MCP by then, that error is the refusal, which says so |
| Declined | Nothing was done: the user declined. Ask which one they mean, do not choose |
| Cancelled | The same, with "cancelled" |
| An answer that reaches the tool but picks nothing | The same, with that reason |
| No answer in time, a client error, or an answer that does not fit the form | The call fails with that error, and nothing was done. The SDK ends the call before the tool can answer |
| The client cannot show a form | The list of matches. Use the one the user named; if they named none, ask |

**When another match is in a project kept out of MCP**
([mcp-allowed-projects.md](mcp-allowed-projects.md)), the form asks whether to use one of the listed
databases instead. A user who declines or cancels has not agreed to any of them. The result is the
same, and also says that another match is not accessible and why. It does not name that database, or
say how to open the project: the refusal the agent gets when it names the database says that.

A result describes the matches as the second lookup found them, and never which form the user saw:
the matches, or the projects MCP may reach, can change while the form is open.

A declined, cancelled or unreadable answer is a plain result, not an error, as for the confirmation
forms: the tool did what the user asked. A pick that no longer matches, and the list for a client
without forms, stay errors with their codes, `STALE_TARGET` and `AMBIGUOUS_TARGET`.

## Confirming an action

These forms keep their results. A decline or a cancel says what was not done and "Do not retry unless
the user asks". "Change it in chat" tells the agent to ask what to change. An answer that came too
late, or no longer fits, tells it to call again, which shows the form again.

## Limits

The server cannot tell an agent that narrowed by itself from one that passes on the user's reply in
the chat: both send the same call. So the result's words are what stops the agent, and they are tried
in a real AI tool ([mcp-testing.md](../agents/mcp-testing.md)). Where the client shows forms, a write
through `query_database` still shows its own form, which names the database.

When the SDK ends the call, the tool has no result, so nothing tells the agent to ask. A new call with
the same name shows the form again if several databases still match.

## Scope

One pull request: the results in `backend/api/mcp/tool_resolve.go`, a test for each row of the table
above, and a line in [mcp-testing.md](../agents/mcp-testing.md). The question the form asks does not
change.
