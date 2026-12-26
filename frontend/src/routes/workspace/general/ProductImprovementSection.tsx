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
import { FormFieldGroup, FormSection } from "@/components/ui/form";
import { SwitchField } from "@/components/ui/switch-field";
import { useAppStore } from "@/stores/app";
import type { SectionHandle } from "./useSettingSection";

interface ProductImprovementSectionProps {
  allowEdit: boolean;
  onDirtyChange: () => void;
}

interface State {
  enableMetricCollection: boolean;
}

export const ProductImprovementSection = forwardRef<
  SectionHandle,
  ProductImprovementSectionProps
>(function ProductImprovementSection({ allowEdit, onDirtyChange }, ref) {
  const { t } = useTranslation();

  const getInitialState = useCallback(
    (): State => ({
      enableMetricCollection: useAppStore.getState().getWorkspaceProfile()
        .enableMetricCollection,
    }),
    []
  );

  const [state, setState] = useState<State>(getInitialState);

  const isDirty = useCallback(
    () =>
      state.enableMetricCollection !== getInitialState().enableMetricCollection,
    [state, getInitialState]
  );

  const revert = useCallback(() => {
    setState(getInitialState());
  }, [getInitialState]);

  const update = useCallback(async () => {
    await useAppStore.getState().updateWorkspaceProfile({
      report: { byCaller: true },
      payload: {
        enableMetricCollection: state.enableMetricCollection,
      },
      updateMask: create(FieldMaskSchema, {
        paths: ["value.workspace_profile.enable_metric_collection"],
      }),
    });
  }, [state]);

  const title = t("settings.general.workspace.product-improvement.self");

  useImperativeHandle(ref, () => ({ isDirty, revert, update }));

  useEffect(() => {
    onDirtyChange();
  }, [state, onDirtyChange]);

  return (
    <FormSection id="product-improvement" title={title}>
      <FormFieldGroup>
        <SwitchField
          label={t(
            "settings.general.workspace.product-improvement.participate"
          )}
          checked={state.enableMetricCollection}
          disabled={!allowEdit}
          onCheckedChange={(checked) =>
            setState((s) => ({
              ...s,
              enableMetricCollection: checked,
            }))
          }
          description={t(
            "settings.general.workspace.product-improvement.description"
          )}
        />
      </FormFieldGroup>
    </FormSection>
  );
});
