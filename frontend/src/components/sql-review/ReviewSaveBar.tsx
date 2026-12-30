import { useRef, useState } from "react";
import { useTranslation } from "react-i18next";
import { Alert } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { StickyActionFooter } from "@/components/ui/sticky-action-footer";
import { pushNotification } from "@/stores";
import { isUnconfirmed } from "@/utils/settingsSave";

type Section = {
  title: string;
  draft: {
    isDirty: boolean;
    saving: boolean;
    revert: () => void;
    save: (onError?: (error: unknown) => void) => Promise<boolean>;
  };
  hidden?: boolean;
};

export function ReviewSaveBar({
  sections,
  invalid,
  contentClassName,
}: {
  sections: Section[];
  invalid: boolean;
  contentClassName?: string;
}) {
  const { t } = useTranslation();
  const [feedback, setFeedback] = useState<{
    variant: "warning" | "error";
    messages: string[];
  } | null>(null);
  const pending = useRef(false);
  const saving = sections.some(({ draft }) => draft.saving);
  const changed = sections.filter(
    ({ draft, hidden }) => draft.isDirty && !hidden
  );

  const update = async () => {
    if (pending.current || !changed.length || invalid) return;
    pending.current = true;
    setFeedback(null);
    try {
      const results = await Promise.all(
        changed.map(async ({ title, draft }) => {
          let uncertain = false;
          const saved = await draft.save((error) => {
            uncertain = isUnconfirmed(error);
          });
          return { title, saved, uncertain };
        })
      );
      const failed = results.filter((result) => !result.saved);
      if (!failed.length) {
        pushNotification({
          module: "bytebase",
          style: "SUCCESS",
          title: t("common.updated"),
        });
        return;
      }
      const saved = results
        .filter((result) => result.saved)
        .map((result) => result.title);
      setFeedback({
        variant: failed.every((result) => result.uncertain)
          ? "warning"
          : "error",
        messages: [
          ...(saved.length
            ? [
                t("settings.general.workspace.config-partly-updated", {
                  title: saved.join(", "),
                }),
              ]
            : []),
          ...failed.map(({ title, uncertain }) =>
            uncertain
              ? t("settings.general.workspace.save-unconfirmed", { title })
              : t("settings.general.workspace.failed-to-update-setting", {
                  title,
                })
          ),
        ],
      });
    } finally {
      pending.current = false;
    }
  };
  return (
    <div className="sticky bottom-0 z-10 mt-auto -mb-4 bg-background">
      {feedback && (
        <Alert className="mb-2" variant={feedback.variant}>
          {feedback.messages.map((text) => (
            <p key={text}>{text}</p>
          ))}
        </Alert>
      )}
      <StickyActionFooter
        contentClassName={contentClassName}
        contentPadding={false}
        left={
          <Button
            appearance="outline"
            disabled={saving}
            onClick={() => {
              setFeedback(null);
              for (const { draft } of sections) draft.revert();
            }}
          >
            {t("common.cancel")}
          </Button>
        }
        right={
          <Button
            disabled={saving || invalid || !changed.length}
            onClick={update}
          >
            {t("common.update")}
          </Button>
        }
      />
    </div>
  );
}
