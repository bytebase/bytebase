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
