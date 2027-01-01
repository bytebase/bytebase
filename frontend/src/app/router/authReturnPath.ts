// Only carry application paths through authentication, never a challenge or
// setup URL (which can contain a temporary credential or start a redirect loop).
const BLOCKED_AUTH_PATH =
  /^\/(auth|2fa\/setup|oauth\/callback|oidc\/callback)(\/|$)/i;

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
  const rawPath = new URL(value, "https://example.com").pathname;
  let decodedPath: string;
  try {
    decodedPath = decodeURIComponent(rawPath);
  } catch {
    return;
  }
  // Reject authority-like paths before parsing again: even an empty host
  // (e.g. `/%2f`) would make the URL constructor throw during sign-in.
  if (
    decodedPath.startsWith("//") ||
    decodedPath.includes("\\") ||
    /[\r\n\t]/.test(decodedPath) ||
    BLOCKED_AUTH_PATH.test(decodedPath)
  )
    return;
  const normalizedPath = new URL(decodedPath, "https://example.com").pathname;
  if (normalizedPath.startsWith("//") || BLOCKED_AUTH_PATH.test(normalizedPath))
    return;
  return value;
}
