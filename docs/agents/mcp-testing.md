# Test MCP changes in an AI tool

Unit tests check what the MCP server sends. They cannot show what the agent makes of it: whether it
picks the right tool, what the user sees in a form, and what the agent tells the user afterward.
**Every change to what an agent or its user reads is tried in a real AI tool, against a running
server, before review.** That covers tools and their descriptions, search results, forms, results,
refusals, and which methods a mode serves.

## What to try

Ask in a user's words, with no tool, method or resource name: "add bob to the billing project", not
"call SetIamPolicy". This holds when you only want to open a form, too: do not tell the agent which
tool to use, what to ask, or that you will confirm. If a user's words lead somewhere else, that is
the result to check. For each behavior the change adds or alters, cover the cells that apply:

| Case | What must be true |
|---|---|
| It works | The agent finds the operation without a failed call, and reports what changed |
| The user declines or cancels | Nothing changed, the agent says so, and it does not retry |
| The user declines or cancels a question, such as which database | Nothing was done, the agent says so, and it asks instead of choosing |
| The request cannot work: a taken ID, a missing target, no permission, not in the plan | Refused before any form, with a reason the agent can act on |
| Many items, long names | One form. Nothing that matters is cut, and names are whole |
| The AI tool shows no forms | Refused with a link to the console, or served if it needs no confirmation |
| Read only, turned off, or limited to some projects | Refused with the reason, and the agent does not look for a way around it |
| What the form showed changed before the answer | Nothing is overwritten, and the agent reads it again |

**Look at what the user sees.** For every form and every agent reply the change can lead to, put
yourself in the user's place and read it on screen, as the AI tool draws it. A passing test, a
refusal that never reaches the form, or the text the server sent does not count. In each form:

- Read the message, each option and the text under the choice in full. Expand the choice, because the
  options start folded.
- Look for text that is cut, stray quotes or symbols, and two options that look the same.
- In Claude Code, look at 80 columns and in both layouts, `"tui": "default"` and
  `"tui": "fullscreen"`. The fullscreen layout shows one row of the text under the choice.
- Cancel it, unless accepting it is the case you are testing.

Read each reply and form against these questions:

- Is every sentence the agent says true? A result that says too little makes it guess.
- Could the user answer the form from the form alone?
- Did a call fail and get retried? The tool's description or `search_api` note is usually wrong.
- Did the user have to answer twice for one request?

A reply that reads wrong is a defect in the text the server sent. Fix that text, add a unit test for
it in `backend/api/mcp`, and ask the same question again in a new session.

## How to run it

1. Build and start a throwaway server. `PG_URL` in your shell would point it at that database, so
   unset it. Use a free port and a new data directory.

   ```bash
   go build -o /tmp/mcp-test/bytebase ./backend/bin/server/main.go
   ```

   ```bash
   env -u PG_URL /tmp/mcp-test/bytebase --port 18440 --data /tmp/mcp-test/data
   ```

2. Sign up, add a test instance, and create at least two projects and a user who is not an admin.
   Give each instance its own database server: agents notice when "staging" and "production" are the
   same one, and stop.
3. Open Claude Code with only this server, from a directory outside the repository, so that the agent
   cannot read the source. Sign in with `/mcp`.

   ```bash
   claude --strict-mcp-config --mcp-config '{"mcpServers":{"bytebase":{"type":"http","url":"http://localhost:18440/mcp"}}}'
   ```

4. Start a new session for each question. Earlier answers teach the agent what to do.

Forms need an interactive session. `claude -p` cancels each one, which tests the cancel case and
anything that asks nothing. To drive many interactive sessions from a script, run each in its own
`tmux` pane.

Clients cut text differently, so when the layout of a form changes, look at it in a second client.

When you finish, stop the server and remove its data and containers. List what you asked and what
came back in the pull request's testing section, with each form you looked at and what you did not
try. If the change can reach a form that you did not see on screen, say so.
