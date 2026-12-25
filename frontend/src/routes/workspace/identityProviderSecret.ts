import type { IdentityProviderConfig } from "@/types/proto-es/v1/idp_service_pb";

// The settings that decide where the server sends the saved secret. It refuses
// to use the secret when they differ from the saved ones (savedSecretFor in
// backend/api/v1/idp_service.go).
function secretDestination(config: IdentityProviderConfig | undefined) {
  switch (config?.config.case) {
    case "oauth2Config": {
      const { tokenUrl, skipTlsVerify } = config.config.value;
      return [tokenUrl, skipTlsVerify];
    }
    case "oidcConfig": {
      const { issuer, skipTlsVerify } = config.config.value;
      return [issuer, skipTlsVerify];
    }
    case "ldapConfig": {
      const { host, port, securityProtocol, skipTlsVerify } =
        config.config.value;
      return [host, port, securityProtocol, skipTlsVerify];
    }
    default:
      return [];
  }
}

export function needsSecretAgain(
  saved: IdentityProviderConfig | undefined,
  edited: IdentityProviderConfig | undefined
) {
  const before = secretDestination(saved);
  return secretDestination(edited).some((value, i) => value !== before[i]);
}
