import { useTranslation } from "react-i18next";
import { Button } from "@/components/ui/button";
import { RadioGroup, RadioGroupItem } from "@/components/ui/radio-group";
import { isSetupGoal, type SetupGoal } from "./draft";
import { SetupScreenFrame } from "./SetupScreenFrame";

export function GoalScreen({
  goal,
  onGoalChange,
  onBack,
  onContinue,
}: {
  readonly goal: SetupGoal | undefined;
  readonly onGoalChange: (goal: SetupGoal) => void;
  // Absent when there is no step before this one to go back to.
  readonly onBack: (() => void) | undefined;
  readonly onContinue: () => void;
}) {
  const { t } = useTranslation();

  return (
    <SetupScreenFrame
      screen="goal"
      title={t("workspace-setup.goal.title")}
      description={t("workspace-setup.goal.description")}
      onSubmit={() => {
        if (goal) onContinue();
      }}
      footer={
        <>
          {onBack && (
            <Button type="button" appearance="secondary" onClick={onBack}>
              {t("common.back")}
            </Button>
          )}
          <Button type="submit" className="ml-auto" disabled={!goal}>
            {t("workspace-setup.continue")}
          </Button>
        </>
      }
    >
      <div className="flex flex-col gap-y-2">
        <RadioGroup
          aria-label={t("workspace-setup.goal.title")}
          value={goal ?? ""}
          onValueChange={(value) => {
            if (isSetupGoal(value)) onGoalChange(value);
          }}
          className="flex-col items-stretch gap-y-2"
        >
          <RadioGroupItem
            value="create-database-change"
            card
            description={t("workspace-setup.goal.change.description")}
          >
            {t("workspace-setup.goal.change.title")}
          </RadioGroupItem>
          <RadioGroupItem
            value="query-data"
            card
            description={t("workspace-setup.goal.query.description")}
          >
            {t("workspace-setup.goal.query.title")}
          </RadioGroupItem>
          <RadioGroupItem
            value="just-exploring"
            className="px-3 py-2"
            description={t("workspace-setup.goal.explore.description")}
          >
            {t("workspace-setup.goal.explore.title")}
          </RadioGroupItem>
        </RadioGroup>
      </div>
    </SetupScreenFrame>
  );
}
