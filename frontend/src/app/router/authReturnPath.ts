// Only carry application paths through authentication, never a challenge or
// setup URL (which can contain a temporary credential or start a redirect loop).
export function authReturnPath(value: unknown): string | undefined {
  if (
    typeof value !== "string" ||
    !value.startsWith("/") ||
    value.startsWith("//") ||
    value.includes("\\") ||
    value.trim() !== value ||
    /[\r\n\t]/.test(value)
  )
    return;
  const path = new URL(value, "https://example.com").pathname;
  if (
    /^\/(auth|2fa\/setup|oauth\/callback|oidc\/callback)(\/|$)/i.test(path) ||
    path.startsWith("//")
  )
    return;
  return value;
}
