import { create } from "@bufbuild/protobuf";
import { FieldMaskSchema } from "@bufbuild/protobuf/wkt";
import { Code, ConnectError } from "@connectrpc/connect";
import { isEqual } from "lodash-es";
import {
  forwardRef,
  useCallback,
  useImperativeHandle,
  useLayoutEffect,
  useState,
} from "react";
import { useTranslation } from "react-i18next";
import { LearnMoreLink } from "@/components/LearnMoreLink";
import {
  PermissionGuard,
  usePermissionCheck,
} from "@/components/PermissionGuard";
import { SQLEditorButton } from "@/components/SQLEditorButton";
import { Alert } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogTitle } from "@/components/ui/dialog";
import {
  FormError,
  FormField,
  FormFieldGroup,
  FormSection,
} from "@/components/ui/form";
import { Input } from "@/components/ui/input";
import { RadioGroup, RadioGroupItem } from "@/components/ui/radio-group";
import { useServerState } from "@/hooks/useAppState";
import {
  EXTERNAL_URL_PRODUCT_INTRO,
  useProductIntro,
} from "@/lib/productIntro";
import { useAppStore } from "@/stores/app";
import { DatabaseChangeMode } from "@/types/proto-es/v1/setting_service_pb";
import {
  FieldError,
  type SavedField,
  type SectionHandle,
  saveProfile,
} from "./useSettingSection";

function validExternalUrl(value: string) {
  if (!value) return true;
  if (
    !/^https?:\/\/[^/?#]/i.test(value) ||
    /[?#\\]|%(?![0-9a-f]{2})/i.test(value)
  )
    return false;
  try {
    const url = new URL(value);
    return !!url.hostname && !url.username && !url.password;
  } catch {
    return false;
  }
}

interface GeneralSectionProps {
  title: string;
  onDirtyChange: () => void;
}

interface LocalState {
  databaseChangeMode: DatabaseChangeMode;
  externalUrl: string;
}

export const GeneralSection = forwardRef<SectionHandle, GeneralSectionProps>(
  function GeneralSection({ title, onDirtyChange }, ref) {
    const { t } = useTranslation();

    const { isSaaSMode, externalUrl, serverInfo } = useServerState();
    const externalUrlFromFlag = serverInfo?.externalUrlFromFlag ?? false;

    const [canEdit] = usePermissionCheck(["bb.settings.setWorkspaceProfile"]);

    const savedUrl = useCallback(
      () =>
        externalUrlFromFlag
          ? externalUrl
          : (useAppStore.getState().getWorkspaceProfile().externalUrl ??
            externalUrl),
      [externalUrlFromFlag, externalUrl]
    );
    const getInitialState = useCallback((): LocalState => {
      const mode = useAppStore
        .getState()
        .getWorkspaceProfile().databaseChangeMode;
      return {
        databaseChangeMode:
          mode === DatabaseChangeMode.PIPELINE ||
          mode === DatabaseChangeMode.EDITOR
            ? mode
            : DatabaseChangeMode.PIPELINE,
        externalUrl: savedUrl(),
      };
    }, [savedUrl]);

    const [state, setState] = useState<LocalState>(getInitialState);
    const [showModal, setShowModal] = useState(false);

    const [touched, setTouched] = useState(false);
    const [serverError, setServerError] = useState(false);
    const url = state.externalUrl.trim();
    const invalid =
      !isSaaSMode &&
      canEdit &&
      !externalUrlFromFlag &&
      url !== savedUrl() &&
      (serverError || !validExternalUrl(url));
    const isDirty = useCallback(
      () => !isEqual({ ...state, externalUrl: url }, getInitialState()),
      [state, url, getInitialState]
    );

    const revert = useCallback(() => {
      setTouched(false);
      setServerError(false);
      setState(getInitialState());
    }, [getInitialState]);

    const update = useCallback(
      async (onSaved?: SavedField) => {
        const initState = getInitialState();
        if (invalid) return;
        if (url !== initState.externalUrl) {
          try {
            await saveProfile({
              report: { byCaller: true },
              payload: {
                externalUrl: url,
              },
              updateMask: create(FieldMaskSchema, {
                paths: ["value.workspace_profile.external_url"],
              }),
            });
          } catch (error) {
            if (
              error instanceof ConnectError &&
              error.code === Code.InvalidArgument &&
              error.rawMessage.startsWith("invalid external url:")
            ) {
              setServerError(true);
              setTouched(true);
              throw new FieldError(
                t("settings.general.workspace.external-url.self"),
                "workspace-external-url"
              );
            }
            throw error;
          }
          onSaved?.(t("settings.general.workspace.external-url.self"));
          const saved = savedUrl();
          setState((prev) => ({ ...prev, externalUrl: saved }));
        }
        if (state.databaseChangeMode !== initState.databaseChangeMode) {
          await saveProfile({
            report: { byCaller: true },
            payload: {
              databaseChangeMode: state.databaseChangeMode,
            },
            updateMask: create(FieldMaskSchema, {
              paths: ["value.workspace_profile.database_change_mode"],
            }),
          });
          if (state.databaseChangeMode === DatabaseChangeMode.EDITOR) {
            setShowModal(true);
          }
        }
      },
      [state, getInitialState, url, invalid, savedUrl, t]
    );

    useImperativeHandle(
      ref,
      () => ({
        isDirty,
        isInvalid: () => invalid,
        revealErrors: () => setTouched(true),
        revert,
        update,
      }),
      [isDirty, revert, update, invalid]
    );

    // Notify parent when state changes.
    useLayoutEffect(() => {
      onDirtyChange();
    }, [state, invalid, onDirtyChange]);

    useProductIntro({
      id: EXTERNAL_URL_PRODUCT_INTRO,
      title: t("settings.general.workspace.external-url.self"),
      description: t("settings.general.workspace.external-url.description"),
      disabled: isSaaSMode,
    });

    return (
      <>
        <FormSection title={title}>
          <PermissionGuard
            permissions={["bb.settings.setWorkspaceProfile"]}
            display="block"
          >
            <FormFieldGroup>
              {/* Database change mode */}
              <FormField
                title={t(
                  "settings.general.workspace.default-landing-page.self"
                )}
                spacing="section"
              >
                <RadioGroup
                  aria-label={t(
                    "settings.general.workspace.default-landing-page.self"
                  )}
                  className="flex-col items-stretch gap-3"
                  value={String(state.databaseChangeMode)}
                  onValueChange={(value) =>
                    setState((s) => ({
                      ...s,
                      databaseChangeMode: Number(value),
                    }))
                  }
                >
                  <RadioGroupItem
                    value={String(DatabaseChangeMode.PIPELINE)}
                    disabled={!canEdit}
                    description={t(
                      "settings.general.workspace.default-landing-page.workspace.description"
                    )}
                  >
                    {t(
                      "settings.general.workspace.default-landing-page.workspace.self"
                    )}
                  </RadioGroupItem>
                  <RadioGroupItem
                    value={String(DatabaseChangeMode.EDITOR)}
                    disabled={!canEdit}
                    description={t(
                      "settings.general.workspace.default-landing-page.sql-editor.description"
                    )}
                  >
                    {t(
                      "settings.general.workspace.default-landing-page.sql-editor.self"
                    )}
                  </RadioGroupItem>
                </RadioGroup>
              </FormField>

              {/* External URL — hidden in SaaS/cloud mode */}
              {!isSaaSMode && (
                <FormField
                  id={EXTERNAL_URL_PRODUCT_INTRO}
                  title={
                    <label htmlFor="workspace-external-url">
                      {t("settings.general.workspace.external-url.self")}
                    </label>
                  }
                  description={
                    <>
                      {t("settings.general.workspace.external-url.description")}{" "}
                      <LearnMoreLink href="https://docs.bytebase.com/get-started/self-host/external-url?source=console" />
                    </>
                  }
                >
                  {externalUrlFromFlag && (
                    <Alert
                      variant="info"
                      description={t(
                        "settings.general.workspace.external-url.cannot-edit-flag"
                      )}
                    />
                  )}
                  <Input
                    data-product-intro-target={EXTERNAL_URL_PRODUCT_INTRO}
                    id="workspace-external-url"
                    aria-invalid={invalid && touched}
                    aria-describedby={
                      invalid && touched ? "external-url-error" : undefined
                    }
                    onBlur={() => setTouched(true)}
                    value={state.externalUrl}
                    className="w-full"
                    disabled={!canEdit || externalUrlFromFlag}
                    onChange={(e) => {
                      const value = e.target.value;
                      if (validExternalUrl(value.trim())) setTouched(false);
                      setServerError(false);
                      setState((s) => ({ ...s, externalUrl: value }));
                    }}
                  />
                  {invalid && touched && (
                    <FormError id="external-url-error">
                      {t("settings.general.workspace.external-url.invalid")}
                    </FormError>
                  )}
                </FormField>
              )}
            </FormFieldGroup>
          </PermissionGuard>
        </FormSection>

        {/* Modal after switching to Editor mode */}
        {showModal && (
          <Dialog
            open
            onOpenChange={(nextOpen) => !nextOpen && setShowModal(false)}
          >
            <DialogContent className="w-[32rem] max-w-[calc(100vw-2rem)] p-6">
              <DialogTitle>
                {t("settings.general.workspace.config-updated")}
              </DialogTitle>
              <div className="mt-4 flex flex-col gap-y-4">
                <div>
                  {t(
                    "settings.general.workspace.default-landing-page.default-view-changed-to-sql-editor"
                  )}
                </div>
              </div>
              <div className="mt-4 flex items-center justify-end gap-x-2">
                <Button
                  appearance="outline"
                  onClick={() => setShowModal(false)}
                >
                  {t("common.ok")}
                </Button>
                <SQLEditorButton
                  openInNewTab
                  label={t(
                    "settings.general.workspace.default-landing-page.go-to-sql-editor"
                  )}
                />
              </div>
            </DialogContent>
          </Dialog>
        )}
      </>
    );
  }
);
