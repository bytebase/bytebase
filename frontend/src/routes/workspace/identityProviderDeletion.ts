import type { AuthenticationInfo } from "@/types/proto-es/v1/auth_service_pb";

export function wouldRemoveLastSignInPath(
  info: AuthenticationInfo,
  providerName: string,
  isSaaSMode: boolean
) {
  if (
    isSaaSMode ||
    !info.restriction?.disallowPasswordSignin ||
    info.restriction.allowEmailCodeSignin
  ) {
    return false;
  }
  return (
    info.identityProviders.some((provider) => provider.name === providerName) &&
    !info.identityProviders.some((provider) => provider.name !== providerName)
  );
}
