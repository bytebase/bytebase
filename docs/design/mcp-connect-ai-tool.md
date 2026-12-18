# MCP settings page: connect your AI tool

Status: implemented; D4 revised 2026-11-30; D11 and D12 added 2026-12-16; D12 revised 2026-12-18 · [BYT-10594](https://linear.app/bytebase/issue/BYT-10594), [BYT-10613](https://linear.app/bytebase/issue/BYT-10613)

The workspace MCP settings page tells a user how to connect one AI tool to this Bytebase instance.
**The section becomes three numbered steps: add Bytebase to your AI tool, sign in, try a prompt.
Step 1 shows one way per tool, the easiest one that works for that tool. Every other way lives in
the setup guide in the docs.**
No proto, store or migration change. The one backend change tightens the rule for hosted sign-in
callbacks (see "Sign-in callbacks").

The mock-ups and the four prototype variants are kept outside the repo.

## Problem

The reader is someone who wants an AI tool to work with their Bytebase. They have the tool open and
they want the shortest path from this page to a first answer.

| # | Problem | What it causes |
|---|---|---|
| 1 | The Claude Desktop tab says to add `<url>/mcp` as a custom connector on claude.ai. Claude reaches a connector from Anthropic's servers, not from the user's computer. | A self-hosted instance behind a firewall cannot be connected at all ([BYT-10594](https://linear.app/bytebase/issue/BYT-10594)). |
| 2 | Each command sits in a one-line field. | A command with a long External URL is cut off. |
| 3 | The page stops at the command. It does not say where sign-in happens or what to click. | The user runs the command and then does not know why the tool shows no Bytebase tools. |
| 4 | The page calls the tool a "client" and an "AI assistant". | "AI assistant" is the name of the AI features built into Bytebase, so the page reads as if it were about those. |

## Principle

> One way per tool on the page. The page says what to do, then what happens next. Anything a user
> could copy must be usable as copied.

## What each tool allows

The page can only offer what the tool supports. How each fact was checked is in the last column.

| Tool | How a remote MCP server is added | How sign-in starts | Checked by |
|---|---|---|---|
| Claude Code | `claude mcp add --transport http <name> <url>` | Run `/mcp`, select the server, choose Authenticate | `claude mcp add --help`, Claude Code 2.1.330 |
| Claude Desktop | The config file `claude_desktop_config.json` takes only servers that Claude starts with a command. An entry with a URL and no command is skipped, and the app says so in a dialog. A connector takes a URL but connects from Anthropic's servers. An MCP Bundle (`.mcpb`) installs with a double-click. | The package opens the browser when Claude Desktop starts it | Read in the app's code, build of 2026-11-21. The dialog was not triggered. |
| Codex | `codex mcp add <name> --url <url>`. The CLI, the IDE extension and the desktop app share one config file. | The add command signs in at once (its `--oauth-client-registration` option is "for the immediate login only"); `codex mcp login <name>` if no browser window opened | `codex mcp add --help` and `codex mcp login --help`, CLI 0.171.0; OpenAI's Codex MCP docs |
| Copilot CLI | `copilot mcp add --transport http <name> <url>` | Before 1.0.116, starting the CLI opens the browser. From 1.0.116 it waits for `/mcp auth <name>`. | Copilot CLI release notes, 1.0.116-0; its MCP docs |
| Antigravity | No command in the app. The app, the CLI and the IDE read one global file, `~/.gemini/config/mcp_config.json`, and an entry takes the URL in `serverUrl`. The app has no field for a custom server. | The server shows an error until the user clicks Authenticate. The browser sign-in ends on Google's page with a code, which the user pastes back into the app. | The app, 2.41.1 on macOS, against a local Bytebase; [Antigravity MCP docs](https://antigravity.google/docs/mcp) |
| VS Code | A link that starts with `vscode:mcp/install?` and carries the server as URL-encoded JSON opens VS Code on that server's page, with an Install button. `code --add-mcp '<json>'` does the same from a terminal. | VS Code asks to sign in the first time it uses the server | `code --help`, VS Code 1.145.2, for the command. The link handler was read in the installed app's code; the link was not clicked through. |

For Claude Desktop this leaves one path that works against a private instance today: a command
entry in the config file that starts the npm package
[`@bytebase/bytebase-mcp`](https://www.npmjs.com/package/@bytebase/bytebase-mcp). The package runs
on the user's computer and forwards to this instance's `/mcp`.

## Claude Desktop and its config file

Read in the app's code and seen in its logs, version 6.28899.6 on macOS.

| What is in the file, or what the user does | What Claude Desktop does |
|---|---|
| `mcpServers` at the top level | Starts the servers at the next launch. Its own saves keep an entry added while it was running. |
| `mcpServers` inside another setting, such as `preferences` | Ignores it, reports nothing, and drops it at its next save |
| A second top-level `mcpServers` | Reads only the last one, as JSON parsers do |
| A mistake in the JSON, saved while the app runs | Overwrites the file from memory at its next save, so the edit is lost with no message |
| A mistake in the JSON at launch | Shows a dialog that the settings could not be loaded, and does not save over the file |
| The window is closed | Keeps running |
| The user quits while a session is working | Asks: Quit anyway, Wait for Claude, or Cancel. Only the first quits at once. |
| `npx` from a version manager such as nvm | Found. The app searches the version managers' folders. |

### What the file holds

| Before the paste | After pasting right after the first `{` | What the page does |
|---|---|---|
| Other settings, no `mcpServers` (usual) | Works | The four steps |
| Nothing at all | No `{` to paste after | Sends the user to the example |
| Only `{}`, which Edit config can create when there is no file | Invalid: nothing follows the comma | Sends the user to the example |
| `mcpServers` with servers | Two `mcpServers` keys, and the pasted one is not read | Sends the user to the example |
| `mcpServers` holding only `{}`, which deleting the last server in Claude Desktop leaves | As above | Sends the user to the example |

The example has to give a valid file from each state it is sent. For both `mcpServers` states it is one
rule: put `bytebase` right after the `{` of `mcpServers`, with a comma only if a server follows.

## Antigravity and its config file

Seen in the app, version 2.41.1 on macOS.

| What the user does | What Antigravity does |
|---|---|
| Opens **Plugins > Installed** | Lists **MCP Servers**, with two icon buttons: copy (tooltip **Copy Config File Path**) and **+**. **+** offers only Google's catalog and does not open the file. |
| Edits the file while the app runs | Nothing. It reads the file when it starts. |
| Quits and opens the app again | Lists the new server. Quitting does not write the file. |
| Leaves the file empty | Treats it as no servers |
| Starts the app with a Bytebase entry | Registers a client at once, before anyone clicks Authenticate, and shows the server as unauthorized |

Google's docs call the page "Customizations". The app calls it Plugins, and the page says what the app
shows.

## Sign-in callbacks

A tool signs in through dynamic client registration, and registration names the callback that
receives the code. Bytebase accepts a callback on localhost, a native-app scheme, or a hosted
callback on its list: an exact `https` host, the default port, and an exact path or a fixed path
prefix, with no `.` or `..` segments and no percent-encoding, so the path checked is the path the
browser requests.

Antigravity documents two callbacks: `https://antigravity.google/oauth-callback` for the app, CLI and
IDE, and `https://antigravity.google.com/oauth/callback` for Remote Agents. The first is on the list;
the second is not (D12).

## Decisions

**D1 · Three numbered steps.** Add Bytebase to your AI tool, sign in, try a prompt. The tool picked
in step 1 decides what step 2 says, because how sign-in starts differs by tool. Every tool whose sign-in does not
start on its own gets its own step 2 line, from the "How sign-in starts" column above; the default
line is only for a tool that asks by itself. A line never tells the user to start a sign-in the tool
already started: a command that only sometimes applies is the fallback, after "if no window opened". The former "Your
first prompt" section becomes step 3. Rejected: tabs with one action each and nothing after, since
sign-in is where users get lost and it had no place; and a list of all tools down the page, which is
long and mostly about tools the reader does not use.

**D2 · The page says "AI tool".** Not "client", which is the protocol's word and not the user's, and
not "AI assistant", which names Bytebase's own AI features. This covers the page description too.

**D3 · One way per tool on the page.** The page shows the easiest way that works. Other ways (a
config file edited by hand, a tool's settings screen) go in the setup guide. Rejected: a tab that
shows how to run the npm package on its own. Bytebase is already running, so every tab here is about
connecting a tool, and the package is only the means for a tool that cannot take a URL.

**D4 · Claude Desktop: an entry in its config file.** The tab gives four steps: open the config
folder from the app's settings, quit the app, open `claude_desktop_config.json` in a text editor,
paste the entry right after the first `{` and save. The entry starts `npx -y @bytebase/bytebase-mcp`
with `BYTEBASE_URL` set to the External URL. Step 2 of the section then opens the app again.

Each part of that follows from what Claude Desktop does with the file ("Claude Desktop and its
config file"):

- *The page says where to paste.* Only a top-level `mcpServers` counts, and the app reports nothing
  when the entry is anywhere else. Right after the first `{` is always the top level. The copied text
  ends with a comma, which makes it valid there whenever other settings follow, the usual case. No one
  text fits every file, so the tab names the others and links to the guide's example ("What the
  file holds"). It does so in the step that opens the file, before the paste: an exception comes
  before the step it overrides, or the reader has already pasted.
- *Quit comes before the edit.* While the app runs, a save with a mistake in it is overwritten at the
  app's next save, with no message. Quitting first also means one quit and one start in all.
- *The page says closing the window is not quitting.* The app stays running and does not read the
  file again.
- *The package has no version in the entry.* `npx` asks the registry for the newest version of a
  package given by name alone, so a fix reaches users at the next start. This holds for the npm
  versions that come with Node.js 20 and later. `@latest` would do the same with more to read, and a
  fixed version would keep a user on it until they edit the file again.

Rejected, each for now:

- *A connector.* It cannot reach a private instance, which is the bug this change fixes. It stays a
  valid way for an instance reachable from the internet, and moves to the setup guide.
- *A command that edits the file for the user.* The npm package has no such command.
- *The bundle.* It is the easiest way, one double-click and one field, but it is not released.
  When it is, it replaces the entry on this tab.

*Leaving the place to the guide* was the first version of this decision. A user following the page
pasted the entry inside `preferences`, twice. The file stayed valid, so nothing reported it.

**D5 · VS Code: an install link, with its setup guide beside it.** The tab shows an "Install in VS
Code" button and a "VS Code setup guide" link. Rejected: the `code --add-mcp` command alone, because
the `code` command is not on the path by default on macOS; the button and the command together,
because that is two ways on one tab; and choosing between them by whether VS Code is installed,
because a web page cannot know that. The command moves to the guide.

**D6 · The last tab is "Other".** It was "JSON". It holds the config for a tool that has no tab,
which is a normal path and not a fallback, so it is named for who uses it and not for its format.

**D7 · The setup guide is linked from the section heading.** One "Setup guide" link sits in the
heading row, where the access policy section above puts "Edit policy". Tabs whose way has a known
other way link to their own part of the guide.

| Link on the page | Where it goes |
|---|---|
| Setup guide | `https://docs.bytebase.com/integrations/mcp/setup` |
| See an example, on Claude Desktop | `https://docs.bytebase.com/integrations/mcp/setup#claude-desktop` |
| VS Code setup guide, on VS Code | `https://docs.bytebase.com/integrations/mcp/setup#vs-code` |
| Antigravity setup guide, on Antigravity | `https://docs.bytebase.com/integrations/mcp/setup#antigravity` |

**D8 · A control that carries the External URL is off until the URL is set.** See "States". A tool
set up with the placeholder address cannot reach Bytebase, and the failure shows later, in the tool,
with no pointer back to this page. Rejected: leaving copy on and trusting the reader to replace the
placeholder, which is what the page did.

**D9 · Step 2 takes the button name from the consent page.** The sentence ends "click Allow access",
and the two words come from the consent page's own string, so the two cannot drift apart.

**D10 · A code block says where its text goes.** Each block has a heading strip: "Run in your
terminal", the file name, "Add to your AI tool's MCP config", "Ask your AI tool". The copy button
sits in the strip, so it never covers the text, and a long command wraps instead of being cut off.

**D11 · Antigravity replaces Gemini CLI.** Google presents Antigravity CLI as the successor to Gemini
CLI, and one Antigravity entry covers its app, CLI and IDE. The tab gives four steps: copy the config
file path from **Plugins > Installed**, open the file, paste the entry and save, quit and open the app
again. Step 2 says where Authenticate is and that the code from the browser goes back into the app.

- *The entry is a whole file.* An empty file is the common case and the app accepts it. When
  `mcpServers` already lists servers, the step says where the `bytebase` entry goes, before the
  paste it overrides (D4's rule). Unlike Claude Desktop's file, this one holds nothing else.
- *The app is the surface the tab describes.* The CLI and the IDE read the same file, so step 1 should
  work for them; neither was tested. The tab links to the guide's Antigravity part (D7), which gives `agy mcp add` and sign-in
  from the CLI's `/mcp`.
- *Reopening is a step.* The app reads the file only when it starts.

Rejected: keeping Gemini CLI beside Antigravity, which is two tabs for one vendor's tool; and
`agy mcp add`, which needs the CLI, while the app does not put `agy` on the path.

**D12 · A callback goes on the list when a tab's steps lead to it and it has been tested.** A tab
promises that what it walks through works, so the callback its steps reach must be accepted. Any
other callback a vendor documents for the same tool stays off the list until a change tests it,
since each one widens where a code can be sent. The Antigravity tab walks through the app, whose
callback is accepted. Remote Agents' callback stays off: no Remote Agent has been run, and they run
on Google's servers, so they reach only a Bytebase on the public internet.

## Copy

A step that points at a control with no visible label draws its icon and names its tooltip.

| Place | Text |
|---|---|
| Page description | Connect AI tools to Bytebase using the Model Context Protocol. |
| Section title | Connect your AI tool |
| Step 1 | Add Bytebase to your AI tool |
| Step 2 | Sign in |
| Step 2, default | The first time your AI tool uses Bytebase, a browser window opens. Sign in to Bytebase and click Allow access. |
| Step 2, Claude Code | In Claude Code, run /mcp, select bytebase, and choose Authenticate. In the browser window that opens, sign in to Bytebase and click Allow access. |
| Step 2, Claude Desktop | Open Claude Desktop again. In the browser window that opens, sign in to Bytebase and click Allow access. |
| Step 2, Codex | The command opens a browser window. Sign in to Bytebase and click Allow access. If no window opened, run codex mcp login bytebase. |
| Step 2, Copilot CLI | Start Copilot CLI. In the browser window that opens, sign in to Bytebase and click Allow access. If no window opens, run /mcp auth bytebase in Copilot CLI. |
| Step 2, Antigravity | In Antigravity, open **Plugins > Installed** and click **Authenticate** next to bytebase. In the browser window that opens, sign in to Bytebase and click Allow access. Paste the code it shows into Antigravity and click **Submit**. |
| Step 3 | Try a prompt |
| Claude Desktop, 1 | In Claude Desktop, click your name in the lower-left corner, then **Settings > Desktop app > Extensions**. Under **Local MCP servers**, click **Edit config**. A folder opens. |
| Claude Desktop, 2 | Quit Claude Desktop completely. Closing its window leaves it running. |
| Claude Desktop, 3 | From that folder, open `claude_desktop_config.json` in a text editor. |
| Claude Desktop, inside 3 | If it is empty, holds only `{}`, or already has `mcpServers`, follow the example instead of step 4. (See an example) |
| Claude Desktop, 4 | Paste this right after the first `{` and save the file. |
| Claude Desktop, below | Requires Node.js 20 or later. |
| Antigravity, 1 | In Antigravity, click **Plugins**, then **Installed**. Next to **MCP Servers**, click the copy icon (**Copy Config File Path**). |
| Antigravity, 2 | Open the file at that path in a text editor. |
| Antigravity, 3 | If it already lists servers under `mcpServers`, put the `bytebase` entry right after the `{` of `mcpServers`, followed by a comma. Otherwise paste this as the whole file. Save it. |
| Antigravity, 4 | Quit Antigravity and open it again. |

Claude Desktop's and Antigravity's menu paths, section titles, buttons and file names are the apps'
own words. The Claude Desktop section is named because Edit config is a button inside it and not one
more menu item. They are constants in the component and are not translated.

## States

Every value in step 1 carries the instance's External URL. When it is not set, values show the
placeholder `{https://your-bytebase-url.com}`.

| What the control does | External URL set | External URL not set |
|---|---|---|
| Copies text that holds the URL: a command or a config entry | Copy works | The text shows the placeholder. Copy is off, and a line below says "Copy is off until the External URL is set." |
| Opens a link that holds the URL: Install in VS Code | A link | A disabled button, and a line below says "Install is off until the External URL is set." No link holding the placeholder is in the page. |
| Holds no URL: the first prompt, the guide links | Enabled | Enabled |

The reason is always visible text. It is never only a tooltip, because it is the one thing that
tells the user why the control is off. The page's existing External URL alert, with its "Configure
now" link, stays the way to fix it.

## Known limits

- **The paste place does not fit every file.** "What the file holds" lists the cases. The tab names
  each one that fails and links to the example. The bundle removes the problem.
- **This needs `@bytebase/bytebase-mcp` 0.1.1.** Version 0.1.0 does not give Bytebase tools to Code and
  Cowork sessions ([BYT-10611](https://linear.app/bytebase/issue/BYT-10611)).
- **Windows is not tested.** Quitting there goes through the system tray icon.
- **Antigravity's CLI and IDE are not tested.** The app was tested end to end; the CLI and IDE use
  the same callback.
- **Antigravity Remote Agents cannot sign in.** Their callback is not accepted (D12), so their
  registration fails with `invalid_redirect_uri`.
- **A pasted code can be phished.** Antigravity's app callback shows the code to the user, so
  someone who sends a user a consent link for a client they registered can ask for that code. No
  callback rule prevents it; a warning on the consent page for such callbacks is a follow-up.
- **The links into the setup guide lead nowhere until the guide is published.** The page and its
  Claude Desktop and VS Code parts were checked on the docs preview; its Antigravity part is not
  written yet. See "Scope".

## Scope

1. **This PR.** The section, its copy in all five locales, and its tests.
   - `frontend/src/routes/workspace/mcp/MCPConnectSection.tsx` holds the section;
     `frontend/src/routes/workspace/MCPPage.tsx` only composes the page.
   - `MCPConnectSection.test.tsx`: no command uses a flag its CLI does not have; the Claude Desktop
     entry starts the npm package with this instance's address; the Antigravity entry is a valid file
     with this instance's endpoint in `serverUrl`; the VS Code link carries the endpoint; step 2
     follows the selected tool; one test per row of "States".
   - `backend/api/oauth2/oauth2.go`, `isAllowedHostedRedirectURI`: rejects percent-encoding in a
     hosted callback's path, with tests on several hosts; the Remote Agents callback stays rejected
     (D12).
   - `frontend/tests/e2e/workspace/workspace-mcp-policy.spec.ts`: the assertion that read the
     removed description now reads the "Sign in" step.
2. **The setup guide**, in the docs repository ([bytebase/bytebase.com#307](https://github.com/bytebase/bytebase.com/pull/307)),
   at `/integrations/mcp/setup`. A part per tool with the other ways to connect, a before-and-after
   example of the Claude Desktop file, the `code --add-mcp` command, and troubleshooting. For D11 it
   gains an Antigravity part, with `agy mcp add` and sign-in from the CLI's `/mcp`, and keeps the
   Gemini CLI command that leaves the page. It has to
   be published before this change ships, so the links in D7 land on a page that exists.
3. **An npm release** of `@bytebase/bytebase-mcp` with the Claude Desktop fixes.

## Not in this PR

- The bundle and its release.
- A Cursor tab.
- Showing the connector on Bytebase Cloud, where it works and needs no Node.js. It is in the guide.
