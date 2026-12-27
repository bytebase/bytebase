import { create } from "@bufbuild/protobuf";
import { DurationSchema, FieldMaskSchema } from "@bufbuild/protobuf/wkt";
import { cloneDeep, isEqual } from "lodash-es";
import { TriangleAlert } from "lucide-react";
import {
  forwardRef,
  useCallback,
  useEffect,
  useId,
  useImperativeHandle,
  useMemo,
  useRef,
  useState,
} from "react";
import { useTranslation } from "react-i18next";
import { FeatureBadge } from "@/components/FeatureBadge";
import {
  PermissionGuard,
  usePermissionCheck,
} from "@/components/PermissionGuard";
import { CheckboxLabel } from "@/components/ui/checkbox";
import { FormField, FormFieldGroup, FormSection } from "@/components/ui/form";
import { Input } from "@/components/ui/input";
import { NumberInput } from "@/components/ui/number-input";
import { RadioGroup, RadioGroupItem } from "@/components/ui/radio-group";
import { SwitchField, SwitchList } from "@/components/ui/switch-field";
import { usePlanFeature, useServerState } from "@/hooks/useAppState";
import { useAppStore } from "@/stores/app";
import { defaultRefreshTokenDurationInHours } from "@/types";
import type {
  WorkspaceProfileSetting,
  WorkspaceProfileSetting_PasswordRestriction,
} from "@/types/proto-es/v1/setting_service_pb";
import {
  Setting_SettingName,
  WorkspaceProfileSetting_PasswordRestrictionSchema,
} from "@/types/proto-es/v1/setting_service_pb";
import { PlanFeature } from "@/types/proto-es/v1/subscription_service_pb";
import { isDev } from "@/utils";
import type { SectionHandle } from "./useSettingSection";

const DEFAULT_MIN_LENGTH = 8;

interface ToggleState {
  disallowSignup: boolean;
  requireMfa: boolean;
  disallowPasswordSignin: boolean;
  allowEmailCodeSignin: boolean;
}

interface TokenState {
  // `null` represents an empty input while the user is typing; coerced to the
  // minimum on save and dirty comparison.
  refreshTokenDuration: number | null;
  refreshTokenTimeFormat: "HOURS" | "DAYS";
  inactiveTimeoutEnabled: boolean;
  inactiveTimeout: number | null;
  inactiveTimeoutUnit: InactiveTimeoutUnit;
}

type InactiveTimeoutUnit = "MINUTES" | "HOURS";
const INACTIVE_TIMEOUT_UNIT_SECONDS = { MINUTES: 60, HOURS: 60 * 60 };
const INACTIVE_TIMEOUT_MIN = { MINUTES: 15, HOURS: 1 };

// Default used when the user leaves the refresh token duration empty.
const EMPTY_TOKEN_DURATION_DEFAULT = 1;

// What the token fields save, for both isDirty comparison and save: transient
// `null` inputs become defaults and a fractional refresh token duration (paste
// of "1.5" etc.) is floored, so the two paths agree on what counts as a change.
function normalizeTokenState(state: TokenState) {
  const unit = state.inactiveTimeoutUnit;
  return {
    refreshTokenDuration: Math.floor(
      state.refreshTokenDuration ?? EMPTY_TOKEN_DURATION_DEFAULT
    ),
    refreshTokenTimeFormat: state.refreshTokenTimeFormat,
    // 0 means off.
    inactiveTimeoutSeconds: state.inactiveTimeoutEnabled
      ? Math.round(
          (state.inactiveTimeout ?? INACTIVE_TIMEOUT_MIN[unit]) *
            INACTIVE_TIMEOUT_UNIT_SECONDS[unit]
        )
      : 0,
  };
}

interface AccountSectionProps {
  title: string;
  onDirtyChange: () => void;
}

export const AccountSection = forwardRef<SectionHandle, AccountSectionProps>(
  function AccountSection({ title, onDirtyChange }, ref) {
    const { t } = useTranslation();
    const inactiveTimeoutId = useId();

    const { isSaaSMode } = useServerState();
    const hasDisallowSignupFeature = usePlanFeature(
      PlanFeature.FEATURE_DISALLOW_SELF_SERVICE_SIGNUP
    );
    const has2FAFeature = usePlanFeature(PlanFeature.FEATURE_TWO_FA);
    const hasDisallowPasswordSigninFeature = usePlanFeature(
      PlanFeature.FEATURE_DISALLOW_PASSWORD_SIGNIN
    );
    const hasPasswordFeature = usePlanFeature(
      PlanFeature.FEATURE_PASSWORD_RESTRICTIONS
    );
    const hasSecureTokenFeature = usePlanFeature(
      PlanFeature.FEATURE_TOKEN_DURATION_CONTROL
    );

    const [allowEdit] = usePermissionCheck(["bb.settings.setWorkspaceProfile"]);

    const existActiveIdentityProvider = useAppStore(
      (state) => (state.authenticationInfo?.identityProviders.length ?? 0) > 0
    );

    // Track whether the EMAIL setting is configured (required to enable email-code signin).
    // Reactively reads from the app store so the value updates when EMAIL is (un)configured.
    const hasEmailSetting = useAppStore(
      (s) => !!s.getSettingByName(Setting_SettingName.EMAIL)
    );

    // Refresh the login providers that gate the disallow-password-signin
    // toggle, which is self-hosted only.
    useEffect(() => {
      if (isSaaSMode) return;
      useAppStore.getState().fetchAuthenticationInfo();
    }, [isSaaSMode]);

    // Fetch EMAIL setting on mount.
    useEffect(() => {
      // Populate the EMAIL setting into the store cache; the selector above
      // picks up the change reactively.
      useAppStore
        .getState()
        .getOrFetchSettingByName(Setting_SettingName.EMAIL, true);
    }, []);

    // --- Toggle state ---
    const getInitialToggleState = useCallback((): ToggleState => {
      const profile = useAppStore.getState().getWorkspaceProfile();
      return {
        disallowSignup: profile.disallowSignup,
        requireMfa: profile.requireMfa,
        disallowPasswordSignin: profile.disallowPasswordSignin,
        allowEmailCodeSignin: profile.allowEmailCodeSignin,
      };
    }, []);

    const [toggleState, setToggleState] = useState<ToggleState>(
      getInitialToggleState
    );

    // --- Password restriction state ---
    const getInitialPasswordRestriction =
      useCallback((): WorkspaceProfileSetting_PasswordRestriction => {
        return cloneDeep(
          useAppStore.getState().getWorkspaceProfile().passwordRestriction ??
            create(WorkspaceProfileSetting_PasswordRestrictionSchema, {})
        );
      }, []);

    const [passwordState, setPasswordState] =
      useState<WorkspaceProfileSetting_PasswordRestriction>(
        getInitialPasswordRestriction
      );

    // --- Token duration state ---
    const getInitialTokenState = useCallback((): TokenState => {
      const profile = useAppStore.getState().getWorkspaceProfile();
      const state: TokenState = {
        refreshTokenDuration: defaultRefreshTokenDurationInHours / 24,
        refreshTokenTimeFormat: "DAYS",
        inactiveTimeoutEnabled: false,
        inactiveTimeout: INACTIVE_TIMEOUT_MIN.MINUTES,
        inactiveTimeoutUnit: "MINUTES",
      };

      const refreshTokenSeconds = profile.refreshTokenDuration?.seconds
        ? Number(profile.refreshTokenDuration.seconds)
        : undefined;
      if (refreshTokenSeconds && refreshTokenSeconds > 0) {
        if (refreshTokenSeconds < 60 * 60 * 24) {
          state.refreshTokenDuration =
            Math.floor(refreshTokenSeconds / (60 * 60)) || 1;
          state.refreshTokenTimeFormat = "HOURS";
        } else {
          state.refreshTokenDuration =
            Math.floor(refreshTokenSeconds / (60 * 60 * 24)) || 1;
          state.refreshTokenTimeFormat = "DAYS";
        }
      }

      const inactiveTimeoutSeconds = Number(
        profile.inactiveSessionTimeout?.seconds ?? 0
      );
      if (inactiveTimeoutSeconds > 0) {
        const unit =
          inactiveTimeoutSeconds % INACTIVE_TIMEOUT_UNIT_SECONDS.HOURS === 0
            ? "HOURS"
            : "MINUTES";
        state.inactiveTimeoutEnabled = true;
        state.inactiveTimeout =
          inactiveTimeoutSeconds / INACTIVE_TIMEOUT_UNIT_SECONDS[unit];
        state.inactiveTimeoutUnit = unit;
      }

      return state;
    }, []);

    const [tokenState, setTokenState] =
      useState<TokenState>(getInitialTokenState);

    // Clamp refresh token when switching to HOURS
    const prevRefreshFormat = useRef(tokenState.refreshTokenTimeFormat);
    useEffect(() => {
      if (
        prevRefreshFormat.current !== tokenState.refreshTokenTimeFormat &&
        tokenState.refreshTokenTimeFormat === "HOURS" &&
        tokenState.refreshTokenDuration !== null &&
        tokenState.refreshTokenDuration > 23
      ) {
        setTokenState((s) => ({ ...s, refreshTokenDuration: 23 }));
      }
      prevRefreshFormat.current = tokenState.refreshTokenTimeFormat;
    }, [tokenState.refreshTokenTimeFormat, tokenState.refreshTokenDuration]);

    // --- Dirty checks ---
    const isToggleDirty = !isEqual(toggleState, getInitialToggleState());
    const isPasswordDirty = !isEqual(
      passwordState,
      getInitialPasswordRestriction()
    );
    // Normalize transient empty inputs (`null`) before comparing so a
    // cleared-then-saved field doesn't leave the section permanently dirty.
    const isTokenDirty = !isEqual(
      normalizeTokenState(tokenState),
      normalizeTokenState(getInitialTokenState())
    );
    const isDirty = isToggleDirty || isPasswordDirty || isTokenDirty;

    // --- Update ---
    const handleUpdate = useCallback(async () => {
      const updateMaskPaths: string[] = [];
      const payload: Partial<WorkspaceProfileSetting> = {};

      // Password restriction
      if (!isEqual(passwordState, getInitialPasswordRestriction())) {
        payload.passwordRestriction = create(
          WorkspaceProfileSetting_PasswordRestrictionSchema,
          { ...passwordState }
        );
        updateMaskPaths.push("value.workspace_profile.password_restriction");
      }

      // Token durations — `normalizeTokenState` coerces transient `null`
      // inputs to defaults and floors fractional values, so the resolved
      // shape matches what isDirty compared against.
      const initToken = normalizeTokenState(getInitialTokenState());
      const { refreshTokenDuration, inactiveTimeoutSeconds } =
        normalizeTokenState(tokenState);

      if (
        initToken.refreshTokenDuration !== refreshTokenDuration ||
        initToken.refreshTokenTimeFormat !== tokenState.refreshTokenTimeFormat
      ) {
        const seconds =
          tokenState.refreshTokenTimeFormat === "HOURS"
            ? refreshTokenDuration * 60 * 60
            : refreshTokenDuration * 24 * 60 * 60;
        payload.refreshTokenDuration = create(DurationSchema, {
          seconds: BigInt(seconds),
          nanos: 0,
        });
        updateMaskPaths.push("value.workspace_profile.refresh_token_duration");
      }

      if (initToken.inactiveTimeoutSeconds !== inactiveTimeoutSeconds) {
        payload.inactiveSessionTimeout = create(DurationSchema, {
          seconds: BigInt(inactiveTimeoutSeconds),
          nanos: 0,
        });
        updateMaskPaths.push(
          "value.workspace_profile.inactive_session_timeout"
        );
      }

      // Toggle fields
      const initToggle = getInitialToggleState();
      if (toggleState.disallowSignup !== initToggle.disallowSignup) {
        payload.disallowSignup = toggleState.disallowSignup;
        updateMaskPaths.push("value.workspace_profile.disallow_signup");
      }
      if (toggleState.requireMfa !== initToggle.requireMfa) {
        payload.requireMfa = toggleState.requireMfa;
        updateMaskPaths.push("value.workspace_profile.require_mfa");
      }
      if (
        toggleState.disallowPasswordSignin !== initToggle.disallowPasswordSignin
      ) {
        payload.disallowPasswordSignin = toggleState.disallowPasswordSignin;
        updateMaskPaths.push(
          "value.workspace_profile.disallow_password_signin"
        );
      }
      if (
        toggleState.allowEmailCodeSignin !== initToggle.allowEmailCodeSignin
      ) {
        payload.allowEmailCodeSignin = toggleState.allowEmailCodeSignin;
        updateMaskPaths.push("value.workspace_profile.allow_email_code_signin");
      }

      if (updateMaskPaths.length === 0) return;

      await useAppStore.getState().updateWorkspaceProfile({
        report: { byCaller: true },
        payload,
        updateMask: create(FieldMaskSchema, { paths: updateMaskPaths }),
      });

      // Reset local state from the (now-updated) app store so isDirty clears
      // and the parent's bottom bar disappears.
      setToggleState(getInitialToggleState());
      setPasswordState(getInitialPasswordRestriction());
      setTokenState(getInitialTokenState());
    }, [
      toggleState,
      passwordState,
      tokenState,
      getInitialToggleState,
      getInitialPasswordRestriction,
      getInitialTokenState,
    ]);

    // --- Revert ---
    const handleRevert = useCallback(() => {
      setToggleState(getInitialToggleState());
      setPasswordState(getInitialPasswordRestriction());
      setTokenState(getInitialTokenState());
    }, [
      getInitialToggleState,
      getInitialPasswordRestriction,
      getInitialTokenState,
    ]);

    useImperativeHandle(ref, () => ({
      isDirty: () => isDirty,
      update: handleUpdate,
      revert: handleRevert,
    }));

    useEffect(() => {
      onDirtyChange();
    }, [toggleState, passwordState, tokenState, onDirtyChange]);

    // --- Password restriction helpers ---
    const passwordRotationDays = useMemo(() => {
      if (!passwordState.passwordRotation) return 0;
      return Number(passwordState.passwordRotation.seconds) / (24 * 60 * 60);
    }, [passwordState.passwordRotation]);

    const updatePasswordField = useCallback(
      (update: Partial<WorkspaceProfileSetting_PasswordRestriction>) => {
        if (!hasPasswordFeature) return;
        setPasswordState((prev) => ({ ...prev, ...update }));
      },
      [hasPasswordFeature]
    );

    const disabled = !allowEdit;

    return (
      <FormSection id="account" title={title}>
        <PermissionGuard
          permissions={["bb.settings.setWorkspaceProfile"]}
          display="block"
        >
          <FormFieldGroup>
            {/* Sub-section 1: Disallow signup (non-SaaS only) */}
            {!isSaaSMode && (
              <>
                <SwitchField
                  label={t("settings.general.workspace.disallow-signup.enable")}
                  checked={toggleState.disallowSignup}
                  disabled={disabled || !hasDisallowSignupFeature}
                  onCheckedChange={(checked) =>
                    setToggleState((s) => ({
                      ...s,
                      disallowSignup: checked,
                    }))
                  }
                  description={t(
                    "settings.general.workspace.disallow-signup.description"
                  )}
                  extra={
                    <FeatureBadge
                      feature={PlanFeature.FEATURE_DISALLOW_SELF_SERVICE_SIGNUP}
                    />
                  }
                />
                <hr className="my-1" />
              </>
            )}

            {/* Sub-section 2: Password Restriction (non-SaaS only) */}
            {!isSaaSMode && (
              <>
                <FormField
                  title={
                    <span className="flex flex-row justify-start items-center gap-x-2">
                      {t(
                        "settings.general.workspace.password-restriction.self"
                      )}
                      <FeatureBadge
                        feature={PlanFeature.FEATURE_PASSWORD_RESTRICTIONS}
                      />
                    </span>
                  }
                >
                  <div
                    role="group"
                    aria-label={t(
                      "settings.general.workspace.password-restriction.self"
                    )}
                    className="flex flex-col gap-y-2 wrap-anywhere"
                  >
                    <label className="flex flex-wrap items-center gap-y-2">
                      <Input
                        type="number"
                        className="w-24 mr-2"
                        value={passwordState.minLength || DEFAULT_MIN_LENGTH}
                        min={DEFAULT_MIN_LENGTH}
                        disabled={disabled || !hasPasswordFeature}
                        onChange={(e) => {
                          const val = parseInt(e.target.value, 10);
                          updatePasswordField({
                            minLength: Math.max(
                              Number.isNaN(val) ? DEFAULT_MIN_LENGTH : val,
                              DEFAULT_MIN_LENGTH
                            ),
                          });
                        }}
                      />
                      <span>
                        {t(
                          "settings.general.workspace.password-restriction.min-length",
                          {
                            min: passwordState.minLength || DEFAULT_MIN_LENGTH,
                          }
                        )}
                      </span>
                    </label>
                    <CheckboxLabel
                      checked={passwordState.requireNumber}
                      disabled={disabled || !hasPasswordFeature}
                      onCheckedChange={(checked) =>
                        updatePasswordField({
                          requireNumber: checked,
                        })
                      }
                    >
                      {t(
                        "settings.general.workspace.password-restriction.require-number"
                      )}
                    </CheckboxLabel>
                    <CheckboxLabel
                      checked={passwordState.requireLetter}
                      disabled={disabled || !hasPasswordFeature}
                      onCheckedChange={(checked) =>
                        updatePasswordField({
                          requireLetter: checked,
                        })
                      }
                    >
                      {t(
                        "settings.general.workspace.password-restriction.require-letter"
                      )}
                    </CheckboxLabel>
                    <CheckboxLabel
                      checked={passwordState.requireUppercaseLetter}
                      disabled={disabled || !hasPasswordFeature}
                      onCheckedChange={(checked) =>
                        updatePasswordField({
                          requireUppercaseLetter: checked,
                        })
                      }
                    >
                      {t(
                        "settings.general.workspace.password-restriction.require-uppercase-letter"
                      )}
                    </CheckboxLabel>
                    <CheckboxLabel
                      checked={passwordState.requireSpecialCharacter}
                      disabled={disabled || !hasPasswordFeature}
                      onCheckedChange={(checked) =>
                        updatePasswordField({
                          requireSpecialCharacter: checked,
                        })
                      }
                    >
                      {t(
                        "settings.general.workspace.password-restriction.require-special-character"
                      )}
                    </CheckboxLabel>
                    <CheckboxLabel
                      checked={passwordState.requireResetPasswordForFirstLogin}
                      disabled={disabled || !hasPasswordFeature}
                      onCheckedChange={(checked) =>
                        updatePasswordField({
                          requireResetPasswordForFirstLogin: checked,
                        })
                      }
                    >
                      {t(
                        "settings.general.workspace.password-restriction.require-reset-password-for-first-login"
                      )}
                    </CheckboxLabel>
                    <CheckboxLabel
                      checked={!!passwordState.passwordRotation}
                      disabled={disabled || !hasPasswordFeature}
                      onCheckedChange={(checked) => {
                        if (checked) {
                          updatePasswordField({
                            passwordRotation: create(DurationSchema, {
                              seconds: BigInt(7 * 24 * 60 * 60),
                              nanos: 0,
                            }),
                          });
                        } else {
                          setPasswordState((prev) => ({
                            ...prev,
                            passwordRotation: undefined,
                          }));
                        }
                      }}
                    >
                      {t(
                        "settings.general.workspace.password-restriction.rotate"
                      )}
                    </CheckboxLabel>
                    {passwordState.passwordRotation && (
                      <label className="ml-6 flex flex-wrap items-center gap-2">
                        {
                          t(
                            "settings.general.workspace.password-restriction.password-rotation"
                          ).split("{{day}}")[0]
                        }
                        <Input
                          type="number"
                          className="w-24"
                          value={passwordRotationDays}
                          min={1}
                          disabled={disabled || !hasPasswordFeature}
                          onChange={(e) => {
                            const val = parseInt(e.target.value, 10);
                            updatePasswordField({
                              passwordRotation: create(DurationSchema, {
                                seconds: BigInt(
                                  (Number.isNaN(val) || val < 1 ? 1 : val) *
                                    24 *
                                    60 *
                                    60
                                ),
                                nanos: 0,
                              }),
                            });
                          }}
                        />
                        {
                          t(
                            "settings.general.workspace.password-restriction.password-rotation"
                          ).split("{{day}}")[1]
                        }
                      </label>
                    )}
                  </div>
                </FormField>

                <hr className="my-1" />
              </>
            )}

            {/* Sub-section 3: Require 2FA */}
            <SwitchList>
              <SwitchField
                label={t("settings.general.workspace.require-2fa.enable")}
                checked={toggleState.requireMfa}
                disabled={disabled || !has2FAFeature}
                onCheckedChange={(checked) =>
                  setToggleState((s) => ({
                    ...s,
                    requireMfa: checked,
                  }))
                }
                description={t(
                  "settings.general.workspace.require-2fa.description"
                )}
                extra={<FeatureBadge feature={PlanFeature.FEATURE_TWO_FA} />}
              />

              {/* Sub-section 4: Disallow password signin (non-SaaS only) */}
              {!isSaaSMode && (
                <SwitchField
                  label={t(
                    "settings.general.workspace.disallow-password-signin.enable"
                  )}
                  checked={toggleState.disallowPasswordSignin}
                  disabled={
                    disabled ||
                    !hasDisallowPasswordSigninFeature ||
                    (!toggleState.disallowPasswordSignin &&
                      !existActiveIdentityProvider)
                  }
                  onCheckedChange={(checked) =>
                    setToggleState((s) => ({
                      ...s,
                      disallowPasswordSignin: checked,
                    }))
                  }
                  description={t(
                    "settings.general.workspace.disallow-password-signin.description"
                  )}
                  extra={
                    <>
                      <FeatureBadge
                        feature={PlanFeature.FEATURE_DISALLOW_PASSWORD_SIGNIN}
                      />
                      {hasDisallowPasswordSigninFeature &&
                        !toggleState.disallowPasswordSignin &&
                        !existActiveIdentityProvider && (
                          <span
                            title={t(
                              "settings.general.workspace.disallow-password-signin.require-sso-setup"
                            )}
                          >
                            <TriangleAlert className="w-4 text-warning" />
                          </span>
                        )}
                    </>
                  }
                />
              )}

              {/* Sub-section 5: Allow email-code signin (non-SaaS only; requires EMAIL setting).
                  Hidden in production until the email configuration UI is built. */}
              {!isSaaSMode && isDev() && (
                <SwitchField
                  label={t(
                    "settings.general.workspace.allow-email-code-signin.enable"
                  )}
                  checked={toggleState.allowEmailCodeSignin}
                  disabled={
                    disabled ||
                    (!toggleState.allowEmailCodeSignin && !hasEmailSetting)
                  }
                  onCheckedChange={(checked) =>
                    setToggleState((s) => ({
                      ...s,
                      allowEmailCodeSignin: checked,
                    }))
                  }
                  description={t(
                    "settings.general.workspace.allow-email-code-signin.description"
                  )}
                  extra={
                    !toggleState.allowEmailCodeSignin &&
                    !hasEmailSetting && (
                      <span
                        title={t(
                          "settings.general.workspace.allow-email-code-signin.require-email-setting"
                        )}
                      >
                        <TriangleAlert className="w-4 text-warning" />
                      </span>
                    )
                  }
                />
              )}
            </SwitchList>

            <hr className="my-1" />

            {/* Sub-section 5: Token Duration */}
            {/* Refresh Token Duration */}
            <FormField
              title={
                <span className="flex flex-row justify-start items-center gap-x-2">
                  {t("settings.general.workspace.refresh-token-duration.self")}
                  <FeatureBadge
                    feature={PlanFeature.FEATURE_TOKEN_DURATION_CONTROL}
                  />
                </span>
              }
              description={t(
                "settings.general.workspace.refresh-token-duration.description"
              )}
            >
              <div className="flex flex-row justify-start items-center gap-x-4">
                <NumberInput
                  className="w-24"
                  value={tokenState.refreshTokenDuration}
                  min={1}
                  max={
                    tokenState.refreshTokenTimeFormat === "HOURS"
                      ? 23
                      : undefined
                  }
                  step={1}
                  disabled={disabled || !hasSecureTokenFeature}
                  onValueChange={(v) =>
                    setTokenState((s) => ({ ...s, refreshTokenDuration: v }))
                  }
                />
                <RadioGroup
                  aria-label={t(
                    "settings.general.workspace.refresh-token-duration.self"
                  )}
                  className="gap-x-4"
                  value={tokenState.refreshTokenTimeFormat}
                  onValueChange={(value) =>
                    setTokenState((s) => ({
                      ...s,
                      refreshTokenTimeFormat:
                        value as TokenState["refreshTokenTimeFormat"],
                    }))
                  }
                >
                  <RadioGroupItem
                    value="HOURS"
                    disabled={disabled || !hasSecureTokenFeature}
                  >
                    {t(
                      "settings.general.workspace.refresh-token-duration.hours"
                    )}
                  </RadioGroupItem>
                  <RadioGroupItem
                    value="DAYS"
                    disabled={disabled || !hasSecureTokenFeature}
                  >
                    {t(
                      "settings.general.workspace.refresh-token-duration.days"
                    )}
                  </RadioGroupItem>
                </RadioGroup>
              </div>
            </FormField>

            {/* Inactive Session Timeout */}
            <div className="flex flex-col gap-y-2">
              <SwitchField
                label={t(
                  "settings.general.workspace.inactive-session-timeout.self"
                )}
                checked={tokenState.inactiveTimeoutEnabled}
                // Turning the timeout off never needs the plan.
                disabled={
                  disabled ||
                  (!hasSecureTokenFeature && !tokenState.inactiveTimeoutEnabled)
                }
                onCheckedChange={(checked) =>
                  setTokenState((s) => ({
                    ...s,
                    inactiveTimeoutEnabled: checked,
                  }))
                }
                description={t(
                  "settings.general.workspace.inactive-session-timeout.description"
                )}
                extra={
                  <FeatureBadge
                    feature={PlanFeature.FEATURE_TOKEN_DURATION_CONTROL}
                  />
                }
              />
              {tokenState.inactiveTimeoutEnabled && (
                <div className="ml-11 flex flex-row flex-wrap justify-start items-center gap-x-4 gap-y-2">
                  <label htmlFor={inactiveTimeoutId} className="sr-only">
                    {t(
                      "settings.general.workspace.inactive-session-timeout.timeout"
                    )}
                  </label>
                  <NumberInput
                    id={inactiveTimeoutId}
                    className="w-24"
                    value={tokenState.inactiveTimeout}
                    min={INACTIVE_TIMEOUT_MIN[tokenState.inactiveTimeoutUnit]}
                    step={1}
                    disabled={disabled || !hasSecureTokenFeature}
                    onValueChange={(v) =>
                      setTokenState((s) => ({ ...s, inactiveTimeout: v }))
                    }
                  />
                  <RadioGroup
                    aria-label={t(
                      "settings.general.workspace.inactive-session-timeout.unit"
                    )}
                    className="gap-x-4"
                    value={tokenState.inactiveTimeoutUnit}
                    onValueChange={(value) => {
                      const unit = value as InactiveTimeoutUnit;
                      setTokenState((s) => ({
                        ...s,
                        inactiveTimeout: Math.max(
                          Math.round(
                            ((s.inactiveTimeout ?? 0) *
                              INACTIVE_TIMEOUT_UNIT_SECONDS[
                                s.inactiveTimeoutUnit
                              ]) /
                              INACTIVE_TIMEOUT_UNIT_SECONDS[unit]
                          ),
                          INACTIVE_TIMEOUT_MIN[unit]
                        ),
                        inactiveTimeoutUnit: unit,
                      }));
                    }}
                  >
                    <RadioGroupItem
                      value="MINUTES"
                      disabled={disabled || !hasSecureTokenFeature}
                    >
                      {t(
                        "settings.general.workspace.inactive-session-timeout.minutes"
                      )}
                    </RadioGroupItem>
                    <RadioGroupItem
                      value="HOURS"
                      disabled={disabled || !hasSecureTokenFeature}
                    >
                      {t(
                        "settings.general.workspace.inactive-session-timeout.hours"
                      )}
                    </RadioGroupItem>
                  </RadioGroup>
                </div>
              )}
            </div>
          </FormFieldGroup>
        </PermissionGuard>
      </FormSection>
    );
  }
);
