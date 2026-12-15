import { Code, ConnectError } from "@connectrpc/connect";

export const getErrorCode = (error: unknown) => {
  if (error instanceof ConnectError) {
    return error.code;
  }
  return Code.Unknown;
};

// Inline errors should not include Connect's machine-readable status prefix.
export const getErrorDetail = (error: unknown): string => {
  if (error instanceof ConnectError) return error.rawMessage.trim();
  if (error instanceof Error) return error.message.trim();
  return typeof error === "string" ? error.trim() : "";
};

export const extractGrpcErrorMessage = (err: unknown) => {
  if (err instanceof ConnectError) {
    return err.message;
  }
  return String(err);
};
