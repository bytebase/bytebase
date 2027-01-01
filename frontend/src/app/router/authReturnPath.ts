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
  // Re-resolve after decoding so percent-encoded characters or dot segments
  // (e.g. `/%61uth/mfa`, `/%2f/example.com`) cannot smuggle a blocked route.
  const normalizedPath = new URL(decodedPath, "https://example.com").pathname;
  if (
    rawPath.startsWith("//") ||
    decodedPath.startsWith("//") ||
    decodedPath.includes("\\") ||
    normalizedPath.startsWith("//") ||
    BLOCKED_AUTH_PATH.test(rawPath) ||
    BLOCKED_AUTH_PATH.test(decodedPath) ||
    BLOCKED_AUTH_PATH.test(normalizedPath)
  )
    return;
  return value;
}
