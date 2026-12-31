import { Code, ConnectError } from "@connectrpc/connect";
import { useCallback, useEffect, useRef, useState } from "react";
import { useTranslation } from "react-i18next";
import { PermissionGuard } from "@/components/PermissionGuard";
import {
  SettingsSaveFooter,
  useSettingsValidation,
} from "@/components/SettingsSaveFooter";
import { Alert, AlertActions, AlertRetryButton } from "@/components/ui/alert";
import { WorkspacePageLayout } from "@/components/WorkspacePageLayout";
import { useServerState } from "@/hooks/useAppState";
import { useUnsavedChangesGuard } from "@/hooks/useUnsavedChangesGuard";
import { pushNotification } from "@/stores";
import { useAppStore } from "@/stores/app";
import { hasWorkspacePermissionV2 } from "@/utils";
import { isUnconfirmed } from "@/utils/settingsSave";
import { AccountSection } from "./AccountSection";
import { AIAugmentationSection } from "./AIAugmentationSection";
import { AnnouncementSection } from "./AnnouncementSection";
import { AuditLogSection } from "./AuditLogSection";
import { BrandingSection } from "./BrandingSection";
import { DangerZoneSection } from "./DangerZoneSection";
import { GeneralSection } from "./GeneralSection";
import { ProductImprovementSection } from "./ProductImprovementSection";
import { SecuritySection } from "./SecuritySection";
import { SQLEditorSection } from "./SQLEditorSection";
import { TaskRunLogSection } from "./TaskRunLogSection";
import { FieldError, type SectionHandle } from "./useSettingSection";

interface SavedSection {
  name: string;
  handle: SectionHandle;
  isLog?: boolean;
}

interface SaveFeedback {
  failed: { name: string; detail?: string }[];
  uncertain: string[];
  saved: string[];
  restart: boolean;
}

export function GeneralPage() {
  const { t } = useTranslation();
  const ready = useAppStore((s) => !!s.workspaceProfile);
  const loading = useAppStore((s) => !!s.workspaceProfileRequest);

  // Sections capture initial values on mount. An unloaded profile must not
  // seed drafts with defaults that could overwrite unrelated settings.
  if (ready) return <GeneralSettingsForm />;
  return (
    <WorkspacePageLayout>
      <Alert
        variant="error"
        description={t("settings.general.workspace.profile-load-failed")}
        actions={
          <AlertActions>
            <AlertRetryButton
              disabled={loading}
              aria-busy={loading}
              onClick={() =>
                void useAppStore
                  .getState()
                  .loadWorkspaceProfile(false, { byCaller: true })
              }
            >
              {t("common.retry")}
            </AlertRetryButton>
          </AlertActions>
        }
      />
    </WorkspacePageLayout>
  );
}

function GeneralSettingsForm() {
  const { t } = useTranslation();
  const { isSaaSMode } = useServerState();
  const canEditProfile = hasWorkspacePermissionV2(
    "bb.settings.setWorkspaceProfile"
  );

  const generalRef = useRef<SectionHandle>(null);
  const brandingRef = useRef<SectionHandle>(null);
  const accountRef = useRef<SectionHandle>(null);
  const securityRef = useRef<SectionHandle>(null);
  const sqlEditorRef = useRef<SectionHandle>(null);
  const aiRef = useRef<SectionHandle>(null);
  const announcementRef = useRef<SectionHandle>(null);
  const productImprovementRef = useRef<SectionHandle>(null);
  const auditLogRef = useRef<SectionHandle>(null);
  const taskRunLogRef = useRef<SectionHandle>(null);

  // Sections notify in a layout effect after updating their handles so an
  // immediate Back or reload sees the edit before the next paint.
  const [, setDirtyKey] = useState(0);
  const onDirtyChange = useCallback(() => setDirtyKey((k) => k + 1), []);

  const allRefs = [
    generalRef,
    brandingRef,
    accountRef,
    securityRef,
    sqlEditorRef,
    aiRef,
    announcementRef,
    taskRunLogRef,
    productImprovementRef,
    auditLogRef,
  ];

  const isDirty = allRefs.some((ref) => ref.current?.isDirty());
  const [saving, setSaving] = useState(false);
  const [feedback, setFeedback] = useState<SaveFeedback>();
  const failedInput = useRef<string>(undefined);
  useEffect(() => {
    if (!saving && failedInput.current) {
      document.getElementById(failedInput.current)?.focus();
      failedInput.current = undefined;
    }
  }, [saving]);
  const { formRef, focusFirstError } = useSettingsValidation();
  const updateDisabled =
    !isDirty || allRefs.some((ref) => ref.current?.isPending?.());
  const clearFeedback = useCallback(() => {
    if (feedback?.restart) {
      pushNotification({
        module: "bytebase",
        style: "INFO",
        title: t("settings.general.workspace.log-replica-restart"),
        manualHide: true,
      });
    }
    setFeedback(undefined);
  }, [feedback, t]);

  useEffect(() => {
    // The user can also restore the original field values without clicking Cancel.
    if (!saving && !isDirty && feedback && !feedback.uncertain.length) {
      clearFeedback();
    }
  }, [saving, isDirty, feedback, clearFeedback]);

  const handleRevert = useCallback(() => {
    clearFeedback();
    for (const ref of allRefs) {
      ref.current?.revert();
    }
    setDirtyKey((k) => k + 1);
  }, [clearFeedback]);

  const handleUpdate = useCallback(async () => {
    if (saving || updateDisabled) return;
    const sections: SavedSection[] = [
      { name: t("common.general"), handle: generalRef.current! },
      {
        name: t("settings.general.workspace.branding"),
        handle: brandingRef.current!,
      },
      {
        name: t("settings.general.workspace.account"),
        handle: accountRef.current!,
      },
      {
        name: t("settings.general.workspace.security"),
        handle: securityRef.current!,
      },
      { name: t("sql-editor.self"), handle: sqlEditorRef.current! },
      {
        name: t("settings.general.workspace.ai-assistant.self"),
        handle: aiRef.current!,
      },
      {
        name: t("settings.general.workspace.announcement.self"),
        handle: announcementRef.current!,
      },
    ];
    if (taskRunLogRef.current) {
      sections.push({
        name: t("settings.general.workspace.task-run-log.self"),
        handle: taskRunLogRef.current,
      });
    }
    if (productImprovementRef.current) {
      sections.push({
        name: t("settings.general.workspace.product-improvement.self"),
        handle: productImprovementRef.current,
      });
    }
    if (auditLogRef.current) {
      sections.push({
        name: t("settings.general.workspace.log"),
        handle: auditLogRef.current,
        isLog: true,
      });
    }

    const invalidSections = sections.filter(({ handle }) =>
      handle.isInvalid?.()
    );
    if (invalidSections.length) {
      for (const { handle } of invalidSections) handle.revealErrors?.();
      focusFirstError();
      return;
    }
    setSaving(true);
    setFeedback(undefined);
    const failed: SaveFeedback["failed"] = [];
    const uncertain: string[] = [];
    const saved: string[] = [];
    const fieldFailures: string[] = [];
    let totalCount = 0;
    let logSaved = false;
    for (const { name, handle, isLog } of sections.filter(({ handle }) =>
      handle.isDirty()
    )) {
      const fields: string[] = [];
      totalCount++;
      try {
        await handle.update((field) => fields.push(field));
        saved.push(name);
        logSaved ||= !!isLog;
      } catch (error) {
        saved.push(...fields);
        if (error instanceof FieldError) {
          fieldFailures.push(error.message);
          failedInput.current ??= error.inputId;
        } else if (isUnconfirmed(error)) {
          uncertain.push(name);
        } else {
          const validation =
            error instanceof ConnectError && error.code === Code.InvalidArgument
              ? error.rawMessage.trim()
              : undefined;
          // NormalizeExternalURL echoes the full rejected URL, including any credentials.
          const detail = validation?.startsWith("invalid external url:")
            ? t("settings.general.workspace.external-url.invalid")
            : validation;
          failed.push({ name, detail });
        }
      }
    }
    if (!generalRef.current) return;
    // Log settings apply only on the replica that served the update.
    const needRestart =
      feedback?.restart ||
      (logSaved && !!useAppStore.getState().subscription?.ha);
    const failures = failed.length + uncertain.length;
    if (failures || saved.length || needRestart)
      failed.push(...fieldFailures.map((name) => ({ name })));
    if (failed.length || uncertain.length) {
      setFeedback({
        failed,
        uncertain,
        saved,
        restart: needRestart,
      });
    } else if (!fieldFailures.length && totalCount > 0) {
      pushNotification({
        module: "bytebase",
        style: "SUCCESS",
        title: t("settings.general.workspace.config-updated"),
        description: needRestart
          ? t("settings.general.workspace.log-replica-restart")
          : undefined,
        manualHide: needRestart,
      });
    }
    setSaving(false);
    setDirtyKey((k) => k + 1);
  }, [t, saving, updateDisabled, focusFirstError, feedback?.restart]);

  // Route change guard — both browser close and in-app navigation
  useUnsavedChangesGuard(isDirty || saving);

  // Hash scroll on mount
  useEffect(() => {
    if (location.hash) {
      document.body.querySelector(location.hash)?.scrollIntoView();
    }
  }, []);

  return (
    <WorkspacePageLayout
      paddedSections
      className="[&_[data-slot=form-section-content]]:pe-0! [&_section_:focus]:scroll-mb-(--settings-clearance)"
    >
      <fieldset
        ref={formRef}
        inert={saving}
        disabled={saving}
        className="contents divide-y divide-block-border"
      >
        <GeneralSection
          ref={generalRef}
          title={t("common.general")}
          onDirtyChange={onDirtyChange}
        />
        <BrandingSection
          ref={brandingRef}
          title={t("settings.general.workspace.branding")}
          onDirtyChange={onDirtyChange}
        />
        <AccountSection
          ref={accountRef}
          title={t("settings.general.workspace.account")}
          onDirtyChange={onDirtyChange}
        />
        <SecuritySection
          ref={securityRef}
          title={t("settings.general.workspace.security")}
          onDirtyChange={onDirtyChange}
        />
        <SQLEditorSection
          ref={sqlEditorRef}
          title={t("sql-editor.self")}
          onDirtyChange={onDirtyChange}
        />
        <AIAugmentationSection
          ref={aiRef}
          title={t("settings.general.workspace.ai-assistant.self")}
          onDirtyChange={onDirtyChange}
        />
        <AnnouncementSection
          ref={announcementRef}
          title={t("settings.general.workspace.announcement.self")}
          onDirtyChange={onDirtyChange}
        />
        {!isSaaSMode && (
          <PermissionGuard
            permissions={["bb.settings.setWorkspaceProfile"]}
            display="block"
          >
            <TaskRunLogSection
              ref={taskRunLogRef}
              allowEdit={canEditProfile}
              onDirtyChange={onDirtyChange}
            />
          </PermissionGuard>
        )}
        {!isSaaSMode && (
          <PermissionGuard
            permissions={["bb.settings.setWorkspaceProfile"]}
            display="block"
          >
            <ProductImprovementSection
              ref={productImprovementRef}
              allowEdit={canEditProfile}
              onDirtyChange={onDirtyChange}
            />
          </PermissionGuard>
        )}
        {!isSaaSMode && (
          <PermissionGuard
            permissions={["bb.settings.setWorkspaceProfile"]}
            display="block"
          >
            <AuditLogSection
              ref={auditLogRef}
              allowEdit={canEditProfile}
              onDirtyChange={onDirtyChange}
            />
          </PermissionGuard>
        )}

        {isSaaSMode && <DangerZoneSection />}
      </fieldset>
      {(isDirty || saving || feedback) && (
        <SettingsSaveFooter
          saving={saving}
          updateDisabled={updateDisabled}
          onCancel={handleRevert}
          onUpdate={handleUpdate}
        >
          {feedback && (
            <Alert variant={feedback.failed.length ? "error" : "warning"}>
              {feedback.saved.length > 0 && (
                <p>
                  {t("settings.general.workspace.config-partly-updated", {
                    title: feedback.saved.join(", "),
                  })}
                </p>
              )}
              {feedback.failed.map(({ name, detail }) => (
                <p key={name} className="wrap-anywhere">
                  {t("settings.general.workspace.failed-to-update-setting", {
                    title: name,
                  })}
                  {detail && `: ${detail}`}
                </p>
              ))}
              {feedback.uncertain.length > 0 && (
                <p>
                  {t("settings.general.workspace.save-unconfirmed", {
                    title: feedback.uncertain.join(", "),
                  })}
                </p>
              )}
              {feedback.restart && (
                <p>{t("settings.general.workspace.log-replica-restart")}</p>
              )}
            </Alert>
          )}
        </SettingsSaveFooter>
      )}
    </WorkspacePageLayout>
  );
}
