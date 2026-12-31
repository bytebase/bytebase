// What `@bytebase/bytebase-mcp` registers for Claude Desktop: 0.1.1, then 0.1.0.
const CLAUDE_DESKTOP_NAMES = new Set([
  "Claude via Bytebase MCP",
  "claude-ai via Bytebase MCP",
]);

/**
 * The name the consent page shows for a registered client. The name is what the
 * client says about itself, so this gives none it could not have registered.
 */
export function consentClientName(registered: string): string {
  if (CLAUDE_DESKTOP_NAMES.has(registered)) {
    return "Claude Desktop";
  }
  // Claude Code appends the name its user gave the server.
  return /^Claude Code \(.+\)$/.test(registered) ? "Claude Code" : registered;
}

// D10 of docs/design/mcp-consent-layout.md. A site the server accepts and this
// list lacks only keeps the name line, so the two need not match.
const COMPANY_SITES = new Map([
  ["https://claude.ai", "Claude"],
  ["https://chatgpt.com", "ChatGPT"],
  ["https://www.cursor.com", "Cursor"],
  ["https://antigravity.google", "Google Antigravity"],
  ["https://vscode.dev", "VS Code"],
  ["https://insiders.vscode.dev", "VS Code"],
]);

/**
 * The AI tool a sign-in is known to be for, because the approval goes to its
 * company's own site. Undefined where the server cannot tell who receives it.
 */
export function confirmedClientName(redirectUri: string): string | undefined {
  try {
    return COMPANY_SITES.get(new URL(redirectUri).origin);
  } catch {
    return undefined;
  }
}
