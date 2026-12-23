import { create } from "@bufbuild/protobuf";
import { FieldMaskSchema } from "@bufbuild/protobuf/wkt";
import {
  forwardRef,
  useCallback,
  useEffect,
  useImperativeHandle,
  useState,
} from "react";
import { useTranslation } from "react-i18next";
import { FormField, FormFieldGroup, FormSection } from "@/components/ui/form";
import { NumberInput } from "@/components/ui/number-input";
import { Switch } from "@/components/ui/switch";
import { useAppStore } from "@/stores/app";
import type { SectionHandle } from "./useSettingSection";

const SUGGESTED_RETENTION_DAYS = 90;
const MAX_RETENTION_DAYS = 36500;

interface TaskRunLogSectionProps {
  allowEdit: boolean;
  onDirtyChange: () => void;
}

interface Draft {
  keepForever: boolean;
  // null while the input is empty.
  days: number | null;
}

export const TaskRunLogSection = forwardRef<
  SectionHandle,
  TaskRunLogSectionProps
>(function TaskRunLogSection({ allowEdit, onDirtyChange }, ref) {
  const { t } = useTranslation();
  const savedDays = useAppStore(
    (s) => s.getWorkspaceProfile().taskRunLogRetentionDays
  );
  // Undefined until the member edits, so the section follows the saved value.
  const [draft, setDraft] = useState<Draft>();

  const { keepForever, days } = draft ?? {
    keepForever: savedDays === 0,
    days: savedDays || SUGGESTED_RETENTION_DAYS,
  };
  // An empty input saves nothing: a guessed period would delete logs.
  const retentionDays = keepForever ? 0 : (days ?? savedDays);

  const isDirty = useCallback(
    () => retentionDays !== savedDays,
    [retentionDays, savedDays]
  );

  const revert = useCallback(() => setDraft(undefined), []);

  const update = useCallback(async () => {
    await useAppStore.getState().updateWorkspaceProfile({
      payload: { taskRunLogRetentionDays: retentionDays },
      updateMask: create(FieldMaskSchema, {
        paths: ["value.workspace_profile.task_run_log_retention_days"],
      }),
    });
    setDraft(undefined);
  }, [retentionDays]);

  useImperativeHandle(ref, () => ({ isDirty, revert, update }));

  useEffect(() => {
    onDirtyChange();
  }, [draft, savedDays, onDirtyChange]);

  return (
    <FormSection
      id="task-run-log"
      title={t("settings.general.workspace.task-run-log.self")}
    >
      <FormFieldGroup>
        <FormField
          title={t("settings.general.workspace.task-run-log.retention")}
          description={t(
            "settings.general.workspace.task-run-log.retention-description"
          )}
        >
          <div className="flex flex-wrap items-center gap-4">
            <NumberInput
              className="w-60"
              aria-label={t(
                "settings.general.workspace.task-run-log.retention"
              )}
              value={days}
              min={1}
              max={MAX_RETENTION_DAYS}
              disabled={!allowEdit || keepForever}
              onValueChange={(value) => setDraft({ keepForever, days: value })}
              inputClassName="pr-14"
              suffix={t("settings.general.workspace.maximum-expiration.days")}
            />
            <label className="flex items-center gap-x-2">
              <Switch
                checked={keepForever}
                disabled={!allowEdit}
                onCheckedChange={(checked) =>
                  setDraft({ keepForever: checked, days })
                }
              />
              <span>
                {t("settings.general.workspace.task-run-log.keep-forever")}
              </span>
            </label>
          </div>
        </FormField>
      </FormFieldGroup>
    </FormSection>
  );
});
