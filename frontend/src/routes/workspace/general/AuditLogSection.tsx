import { create } from "@bufbuild/protobuf";
import { FieldMaskSchema } from "@bufbuild/protobuf/wkt";
import { isEqual } from "lodash-es";
import {
  forwardRef,
  useCallback,
  useEffect,
  useImperativeHandle,
  useState,
} from "react";
import { useTranslation } from "react-i18next";
import { FeatureBadge } from "@/components/FeatureBadge";
import { FormSection } from "@/components/ui/form";
import { SwitchField, SwitchList } from "@/components/ui/switch-field";
import { usePlanFeature } from "@/hooks/useAppState";
import { useAppStore } from "@/stores/app";
import { PlanFeature } from "@/types/proto-es/v1/subscription_service_pb";
import type { SectionHandle } from "./useSettingSection";

interface AuditLogSectionProps {
  allowEdit: boolean;
  onDirtyChange: () => void;
}

interface State {
  enableAuditLogStdout: boolean;
  enableDebug: boolean;
}

export const AuditLogSection = forwardRef<SectionHandle, AuditLogSectionProps>(
  function AuditLogSection({ allowEdit, onDirtyChange }, ref) {
    const { t } = useTranslation();

    const hasAuditLogFeature = usePlanFeature(PlanFeature.FEATURE_AUDIT_LOG);

    const getInitialState = useCallback((): State => {
      const profile = useAppStore.getState().getWorkspaceProfile();
      return {
        enableAuditLogStdout: profile.enableAuditLogStdout,
        enableDebug: profile.enableDebug,
      };
    }, []);

    const [state, setState] = useState<State>(getInitialState);

    const isDirty = useCallback(
      () => !isEqual(state, getInitialState()),
      [state, getInitialState]
    );

    const revert = useCallback(() => {
      setState(getInitialState());
    }, [getInitialState]);

    const update = useCallback(async () => {
      await useAppStore.getState().updateWorkspaceProfile({
        report: { byCaller: true },
        payload: {
          enableAuditLogStdout: state.enableAuditLogStdout,
          enableDebug: state.enableDebug,
        },
        updateMask: create(FieldMaskSchema, {
          paths: [
            "value.workspace_profile.enable_audit_log_stdout",
            "value.workspace_profile.enable_debug",
          ],
        }),
      });
    }, [state]);

    const title = t("settings.general.workspace.log");

    useImperativeHandle(ref, () => ({ isDirty, revert, update }));

    useEffect(() => {
      onDirtyChange();
    }, [state, onDirtyChange]);

    return (
      <FormSection
        id="audit-log-stdout"
        title={
          <span className="inline-flex items-center gap-x-2">
            {title}
            <FeatureBadge feature={PlanFeature.FEATURE_AUDIT_LOG} />
          </span>
        }
      >
        <SwitchList>
          <SwitchField
            label={t("settings.general.workspace.audit-log-stdout.enable")}
            checked={state.enableAuditLogStdout}
            disabled={!allowEdit || !hasAuditLogFeature}
            onCheckedChange={(checked) =>
              setState((s) => ({
                ...s,
                enableAuditLogStdout: checked,
              }))
            }
            description={t(
              "settings.general.workspace.audit-log-stdout.description"
            )}
          />

          <SwitchField
            label={t("settings.general.workspace.enable-debug.enable")}
            checked={state.enableDebug}
            disabled={!allowEdit}
            onCheckedChange={(checked) =>
              setState((s) => ({
                ...s,
                enableDebug: checked,
              }))
            }
          />
        </SwitchList>
      </FormSection>
    );
  }
);
