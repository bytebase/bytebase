import { create } from "@bufbuild/protobuf";
import { FieldMaskSchema } from "@bufbuild/protobuf/wkt";
import type { ConnectError } from "@connectrpc/connect";
import { Ellipsis } from "lucide-react";
import { useCallback, useEffect, useMemo, useState } from "react";
import { useTranslation } from "react-i18next";
import { userServiceClientConnect } from "@/api";
import { router } from "@/app/router";
import { ACCOUNT_ROUTE_TWO_FACTOR } from "@/app/router/handles";
import {
  buildCredentialProof,
  CredentialProofInput,
  credentialProofCallOptions,
  isCredentialProofReady,
  useCredentialProofMode,
} from "@/components/CredentialProofInput";
import { FeatureBadge } from "@/components/FeatureBadge";
import { LearnMoreLink } from "@/components/LearnMoreLink";
import { SettingsSaveFooter } from "@/components/SettingsSaveFooter";
import { getAvatarColor, getInitials } from "@/components/UserAvatar";
import { Alert } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogTitle,
} from "@/components/ui/dialog";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import { FeatureModal } from "@/components/ui/feature-modal";
import {
  FormField,
  FormFieldGroup,
  FormLabel,
  FormSection,
} from "@/components/ui/form";
import { Input } from "@/components/ui/input";
import { WorkspacePageLayout } from "@/components/WorkspacePageLayout";
import { useCurrentUser } from "@/hooks/useAppState";
import { useUnsavedChangesGuard } from "@/hooks/useUnsavedChangesGuard";
import { RegenerateRecoveryCodesView } from "@/routes/workspace/two-factor/RegenerateRecoveryCodesView";
import { pushNotification } from "@/stores";
import { useAppStore } from "@/stores/app";
import { AccountType, getAccountTypeByEmail } from "@/types";
import { PlanFeature } from "@/types/proto-es/v1/subscription_service_pb";
import {
  ChangePasswordRequestSchema,
  DisableMFARequestSchema,
  UpdateUserRequestSchema,
} from "@/types/proto-es/v1/user_service_pb";
import { hasWorkspacePermissionV2, setDocumentTitle } from "@/utils";
import { getErrorDetail } from "@/utils/connect";
import { getPasswordErrors, UserPasswordSection } from "./UserPasswordSection";

/**
 * Account settings for the signed-in user.
 *
 * Everything here is something a person does to their *own* account: rename
 * themselves, change how they are reached, rotate their password, enroll a
 * second factor. Administering somebody else's account is a different job, done
 * from the Users directory's row menu.
 */
export function AccountSettingsPage() {
  const { t } = useTranslation();

  const legacyCurrentUser = useCurrentUser();
  const [currentUser, setCurrentUser] = useState(legacyCurrentUser);

  const updateUser = useAppStore((state) => state.updateUser);
  const passwordRestriction = useAppStore(
    (s) => s.getWorkspaceProfile().passwordRestriction
  );
  const requireMfa = useAppStore((s) => s.getWorkspaceProfile().requireMfa);
  // ChangePassword refuses when password sign-in is disallowed, and SaaS
  // forces that on regardless of the stored setting (getAccountRestriction),
  // so both are consulted — otherwise Cloud shows a button that always fails.
  const passwordSigninAvailable = useAppStore(
    (s) =>
      !(s.serverInfo?.saas ?? false) &&
      !s.getWorkspaceProfile().disallowPasswordSignin
  );
  const has2FAFeature = useAppStore((s) =>
    s.hasFeature(PlanFeature.FEATURE_TWO_FA)
  );

  const user = currentUser;
  const isEndUser = getAccountTypeByEmail(user.email) === AccountType.USER;
  // Email is a workspace-managed identity: the server gates UpdateEmail on
  // bb.users.updateEmail, so most people see it as a read-only fact here.
  const isMFAEnabled = user.mfaEnabled;

  // --- Profile section ---
  const [title, setTitle] = useState(user.title);
  const [phone, setPhone] = useState(user.phone);
  const [savingProfile, setSavingProfile] = useState(false);
  const [profileError, setProfileError] = useState<string>();

  // --- Password section ---
  const [password, setPassword] = useState("");
  const [passwordConfirm, setPasswordConfirm] = useState("");
  const [passwordProofValue, setPasswordProofValue] = useState("");
  const [savingPassword, setSavingPassword] = useState(false);
  const proofMode = useCredentialProofMode();

  // --- Password + 2FA dialogs ---
  const [showChangePassword, setShowChangePassword] = useState(false);
  const [showFeatureModal, setShowFeatureModal] = useState(false);
  const [showDisable2FAConfirm, setShowDisable2FAConfirm] = useState(false);
  const [showRegenerateView, setShowRegenerateView] = useState(false);
  const [disable2FAProofValue, setDisable2FAProofValue] = useState("");
  const [disabling2FA, setDisabling2FA] = useState(false);

  useEffect(() => {
    setCurrentUser(legacyCurrentUser);
  }, [legacyCurrentUser]);

  // Re-seed the editable fields only when the signed-in account changes, not
  // on every store write: any self-update reissues `legacyCurrentUser`, and
  // resetting here would discard edits typed while a save was in flight.
  useEffect(() => {
    setTitle(legacyCurrentUser.title);
    setPhone(legacyCurrentUser.phone);
  }, [legacyCurrentUser.name]);

  useEffect(() => {
    setDocumentTitle(t("settings.account.self"));
  }, [t]);

  const profileDirty = title !== user.title || phone !== user.phone;
  const passwordErrors = useMemo(
    () => getPasswordErrors(password, passwordConfirm, passwordRestriction),
    [password, passwordConfirm, passwordRestriction]
  );
  const allowSavePassword =
    password.length > 0 &&
    isCredentialProofReady(proofMode, passwordProofValue) &&
    !passwordErrors.hasHint &&
    !passwordErrors.hasMismatch;

  useUnsavedChangesGuard(profileDirty);

  const notifyError = useCallback((error: unknown) => {
    pushNotification({
      module: "bytebase",
      style: "CRITICAL",
      title: (error as ConnectError).message,
    });
  }, []);

  const notifyUpdated = useCallback(() => {
    pushNotification({
      module: "bytebase",
      style: "SUCCESS",
      title: t("common.updated"),
    });
  }, [t]);

  const handleRevertProfile = useCallback(() => {
    setTitle(user.title);
    setPhone(user.phone);
    setProfileError(undefined);
  }, [user.title, user.phone]);

  const handleSaveProfile = useCallback(async () => {
    if (!profileDirty || savingProfile) return;
    const paths: string[] = [];
    if (title !== user.title) paths.push("title");
    if (phone !== user.phone) paths.push("phone");
    setSavingProfile(true);
    setProfileError(undefined);
    try {
      const updated = await updateUser(
        create(UpdateUserRequestSchema, {
          user: { ...user, title, phone },
          updateMask: create(FieldMaskSchema, { paths }),
        }),
        { byCaller: true }
      );
      setCurrentUser(updated);
      notifyUpdated();
    } catch (error) {
      setProfileError(getErrorDetail(error) || t("common.failed"));
    } finally {
      setSavingProfile(false);
    }
  }, [
    profileDirty,
    savingProfile,
    title,
    phone,
    user,
    updateUser,
    notifyUpdated,
    t,
  ]);

  const handleUpdatePassword = useCallback(async () => {
    if (!allowSavePassword) return;
    setSavingPassword(true);
    try {
      const updated = await userServiceClientConnect.changePassword(
        create(ChangePasswordRequestSchema, {
          name: user.name,
          newPassword: password,
          credential: buildCredentialProof(proofMode, passwordProofValue),
        }),
        credentialProofCallOptions()
      );
      setCurrentUser(updated);
      setPassword("");
      setPasswordConfirm("");
      setPasswordProofValue("");
      setShowChangePassword(false);
      notifyUpdated();
    } catch (error) {
      notifyError(error);
    } finally {
      setSavingPassword(false);
    }
  }, [
    allowSavePassword,
    password,
    passwordProofValue,
    proofMode,
    user.name,
    notifyUpdated,
    notifyError,
  ]);

  const handleEnable2FA = useCallback(() => {
    if (!has2FAFeature) {
      setShowFeatureModal(true);
      return;
    }
    router.push({ name: ACCOUNT_ROUTE_TWO_FACTOR });
  }, [has2FAFeature]);

  const handleRequestDisable2FA = useCallback(() => {
    // A workspace-wide 2FA requirement outranks the individual preference;
    // only an admin who can relax the policy may turn their own factor off.
    if (requireMfa && !hasWorkspacePermissionV2("bb.policies.update")) {
      pushNotification({
        module: "bytebase",
        style: "WARN",
        title: t("two-factor.messages.cannot-disable"),
      });
      return;
    }
    setShowDisable2FAConfirm(true);
  }, [requireMfa, t]);

  const handleDisable2FA = useCallback(async () => {
    if (disabling2FA) return;
    setDisabling2FA(true);
    try {
      // Turning the factor off is proven with the factor itself — an OTP or
      // a recovery code — never the password, which a mailbox reset could
      // have minted (docs/design/reauthenticate-credential-changes.md).
      const updated = await userServiceClientConnect.disableMFA(
        create(DisableMFARequestSchema, {
          name: user.name,
          credential: buildCredentialProof("factor", disable2FAProofValue),
        }),
        credentialProofCallOptions()
      );
      setCurrentUser(updated);
      // The router guard reads mfa_enabled off the shared store, not this
      // page's copy: a workspace admin who turns their own factor off while
      // the workspace requires MFA has to be sent back to enrollment now,
      // not whenever the session next revalidates.
      useAppStore.getState().setCurrentUser(updated);
      setShowDisable2FAConfirm(false);
      setShowRegenerateView(false);
      setDisable2FAProofValue("");
      pushNotification({
        module: "bytebase",
        style: "SUCCESS",
        title: t("two-factor.messages.2fa-disabled"),
      });
    } catch (error) {
      notifyError(error);
    } finally {
      setDisabling2FA(false);
    }
  }, [disabling2FA, user.name, disable2FAProofValue, notifyError, t]);

  return (
    <WorkspacePageLayout>
      <div className="divide-y divide-block-border">
        {/* Who you are. Email leads because it identifies the account; the two
            fields you can actually change follow it.

            Workspace role is deliberately absent. It is not actionable here,
            it is already on the members page, and rendering it made a personal
            settings page read the entire workspace IAM policy — the full
            membership graph — to draw one badge. */}
        <FormSection
          title={t("settings.account.self")}
          description={t("settings.account.description")}
        >
          <fieldset disabled={savingProfile} className="contents">
            <FormFieldGroup className="max-w-xl">
              <div className="flex items-center gap-x-3">
                <div
                  className="flex size-11 shrink-0 items-center justify-center rounded-full text-base font-semibold text-accent-text"
                  style={{ backgroundColor: getAvatarColor(user.email) }}
                >
                  {getInitials(title || user.email)}
                </div>
                <div className="min-w-0">
                  <div className="truncate text-sm font-medium text-main">
                    {title || user.email}
                  </div>
                  <div className="truncate text-xs text-control-light">
                    {user.email}
                  </div>
                </div>
              </div>

              <FormField
                title={
                  <FormLabel htmlFor="account-email">
                    {t("settings.profile.email")}
                  </FormLabel>
                }
                description={t("settings.account.email-managed")}
              >
                <Input id="account-email" value={user.email} disabled />
              </FormField>

              <FormField>
                <FormLabel htmlFor="account-display-name">
                  {t("settings.profile.display-name")}
                </FormLabel>
                <Input
                  id="account-display-name"
                  value={title}
                  autoComplete="off"
                  maxLength={200}
                  placeholder={t("settings.profile.display-name-placeholder")}
                  onChange={(e) => {
                    setTitle(e.target.value);
                    if (profileError) setProfileError(undefined);
                  }}
                />
              </FormField>

              {isEndUser && (
                <FormField
                  title={
                    <FormLabel htmlFor="account-phone">
                      {t("settings.profile.phone")}
                    </FormLabel>
                  }
                  description={t("settings.profile.phone-tips")}
                >
                  <Input
                    id="account-phone"
                    value={phone}
                    type="tel"
                    autoComplete="off"
                    onChange={(e) => {
                      setPhone(e.target.value);
                      if (profileError) setProfileError(undefined);
                    }}
                  />
                </FormField>
              )}
            </FormFieldGroup>
          </fieldset>
        </FormSection>

        {/* How you prove it is you. Password and two-factor answer the same
            question, so they share a group rather than getting a heading each. */}
        {isEndUser && (
          <FormSection title={t("settings.account.security")}>
            <div className="flex max-w-xl flex-col divide-y divide-block-border">
              {passwordSigninAvailable && (
                <div className="flex flex-col gap-3 pb-4 sm:flex-row sm:items-center sm:justify-between">
                  <div className="min-w-0">
                    <div className="text-sm font-medium text-main">
                      {t("settings.profile.password")}
                    </div>
                    <p className="mt-0.5 text-sm text-control-light">
                      {t("settings.account.password-notice")}
                    </p>
                  </div>
                  <div className="shrink-0">
                    <Button
                      appearance="outline"
                      onClick={() => setShowChangePassword(true)}
                    >
                      {t("settings.account.update-password")}
                    </Button>
                  </div>
                </div>
              )}

              <div className="flex flex-col gap-3 py-4 first:pt-0 sm:flex-row sm:items-start sm:justify-between">
                <div className="min-w-0">
                  <div className="flex flex-wrap items-center gap-2 text-sm font-medium text-main">
                    <span>{t("two-factor.self")}</span>
                    {isMFAEnabled && (
                      <Badge variant="success">{t("common.enabled")}</Badge>
                    )}
                    <FeatureBadge
                      feature={PlanFeature.FEATURE_TWO_FA}
                      className="inline-flex text-accent"
                    />
                  </div>
                  <p className="mt-0.5 text-sm text-control-light">
                    {t("two-factor.description")}{" "}
                    <LearnMoreLink href="https://docs.bytebase.com/administration/2fa?source=console" />
                  </p>
                </div>
                <div className="flex shrink-0 items-center gap-2">
                  {isMFAEnabled && (
                    <Button
                      variant="destructive"
                      onClick={handleRequestDisable2FA}
                    >
                      {t("common.disable")}
                    </Button>
                  )}
                  <Button appearance="outline" onClick={handleEnable2FA}>
                    {isMFAEnabled ? t("common.edit") : t("common.enable")}
                  </Button>
                </div>
              </div>

              {isMFAEnabled && (
                <div className="flex flex-col gap-3 pt-4">
                  <div className="flex flex-col gap-3 sm:flex-row sm:items-start sm:justify-between">
                    <div className="min-w-0">
                      <div className="text-sm font-medium text-main">
                        {t("two-factor.recovery-codes.self")}
                      </div>
                      <p className="mt-0.5 text-sm text-control-light">
                        {t("two-factor.recovery-codes.description")}
                      </p>
                    </div>
                    {!showRegenerateView && (
                      <div className="shrink-0">
                        <DropdownMenu>
                          <DropdownMenuTrigger
                            aria-label={t("common.more")}
                            className="cursor-pointer rounded-xs p-1 outline-hidden hover:bg-control-bg focus-visible:ring-2 focus-visible:ring-accent"
                          >
                            <Ellipsis className="size-4" />
                          </DropdownMenuTrigger>
                          <DropdownMenuContent className="min-w-36">
                            <DropdownMenuItem
                              className="py-1.5"
                              onClick={() => setShowRegenerateView(true)}
                            >
                              {t("common.regenerate")}
                            </DropdownMenuItem>
                          </DropdownMenuContent>
                        </DropdownMenu>
                      </div>
                    )}
                  </div>

                  {/* Gated on MFA too: disabling the second factor while this panel
                      is open would otherwise leave it stranded on screen, offering
                      to regenerate recovery codes the account no longer has. */}
                  {showRegenerateView && (
                    <RegenerateRecoveryCodesView
                      onClose={() => setShowRegenerateView(false)}
                    />
                  )}
                </div>
              )}
            </div>
          </FormSection>
        )}
      </div>

      {(profileDirty || savingProfile || profileError) && (
        <SettingsSaveFooter
          saving={savingProfile}
          updateDisabled={!profileDirty}
          onCancel={handleRevertProfile}
          onUpdate={handleSaveProfile}
        >
          {profileError && <Alert variant="error" description={profileError} />}
        </SettingsSaveFooter>
      )}

      <FeatureModal
        open={showFeatureModal}
        feature={PlanFeature.FEATURE_TWO_FA}
        onOpenChange={setShowFeatureModal}
      />

      {/* Change my email */}
      <Dialog
        open={showChangePassword}
        onOpenChange={(next) => {
          setShowChangePassword(next);
          if (!next) {
            setPassword("");
            setPasswordConfirm("");
            setPasswordProofValue("");
          }
        }}
      >
        <DialogContent className="max-w-md">
          <DialogTitle>{t("settings.account.update-password")}</DialogTitle>
          <DialogDescription>
            {t("settings.account.password-notice")}
          </DialogDescription>
          <div className="mt-4 flex flex-col gap-y-4">
            <CredentialProofInput
              value={passwordProofValue}
              onChange={setPasswordProofValue}
            />
            <UserPasswordSection
              password={password}
              passwordConfirm={passwordConfirm}
              onPasswordChange={setPassword}
              onPasswordConfirmChange={setPasswordConfirm}
              passwordRestriction={passwordRestriction}
              required={false}
            />
          </div>
          <div className="mt-4 flex justify-end gap-x-2">
            <Button
              appearance="outline"
              disabled={savingPassword}
              onClick={() => setShowChangePassword(false)}
            >
              {t("common.cancel")}
            </Button>
            <Button
              disabled={!allowSavePassword || savingPassword}
              onClick={handleUpdatePassword}
            >
              {t("settings.account.update-password")}
            </Button>
          </div>
        </DialogContent>
      </Dialog>

      {/* Disable my 2FA */}
      <Dialog
        open={showDisable2FAConfirm}
        onOpenChange={setShowDisable2FAConfirm}
      >
        <DialogContent className="max-w-md">
          <DialogTitle>{t("two-factor.disable.self")}</DialogTitle>
          <DialogDescription>
            {t("two-factor.disable.description")}
          </DialogDescription>
          <div className="mt-4">
            <CredentialProofInput
              value={disable2FAProofValue}
              onChange={setDisable2FAProofValue}
            />
          </div>
          <div className="mt-4 flex justify-end gap-x-2">
            <Button
              appearance="outline"
              onClick={() => setShowDisable2FAConfirm(false)}
            >
              {t("common.cancel")}
            </Button>
            <Button
              variant="destructive"
              disabled={
                disabling2FA ||
                !isCredentialProofReady("factor", disable2FAProofValue)
              }
              onClick={handleDisable2FA}
            >
              {t("common.disable")}
            </Button>
          </div>
        </DialogContent>
      </Dialog>
    </WorkspacePageLayout>
  );
}
