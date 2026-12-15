import { isEqual } from "lodash-es";
import {
  type ReactNode,
  type SyntheticEvent,
  useCallback,
  useRef,
  useState,
} from "react";
import { useTranslation } from "react-i18next";
import {
  createDefaultFullMaskAlgorithm,
  type MaskingAlgorithmChange,
  MaskingAlgorithmFields,
} from "@/components/MaskingAlgorithmFields";
import { Button } from "@/components/ui/button";
import {
  Sheet,
  SheetBody,
  SheetContent,
  SheetFooter,
  SheetHeader,
  SheetTitle,
} from "@/components/ui/sheet";
import type { Algorithm } from "@/types/proto-es/v1/setting_service_pb";

export interface MaskingAlgorithmDrawerProps {
  open: boolean;
  algorithm?: Algorithm;
  /**
   * Offer MD5 only when editing an existing legacy MD5 algorithm.
   * Defaults to true iff `algorithm` is already an `md5Mask`.
   */
  allowMd5?: boolean;
  /**
   * Allow submitting an unchanged `algorithm` (e.g. confirming a pre-populated
   * legacy rule migration). Otherwise Update stays disabled until dirty.
   */
  allowUnchangedSubmit?: boolean;
  title?: string;
  submitLabel?: string;
  submitting?: boolean;
  topContent?: ReactNode;
  onApply: (algorithm: Algorithm) => void;
  onDismiss: () => void;
}

export function MaskingAlgorithmDrawer({
  open,
  algorithm,
  allowMd5,
  allowUnchangedSubmit,
  title,
  submitLabel,
  submitting = false,
  topContent,
  onApply,
  onDismiss,
}: MaskingAlgorithmDrawerProps) {
  // Freeze last-open props so the inner form stays visually stable while the
  // Sheet plays its close transition, and bump the key on each fresh open.
  const openPropsRef = useRef({
    algorithm,
    allowMd5,
    allowUnchangedSubmit,
    title,
    submitLabel,
  });
  const prevOpenRef = useRef(false);
  const sessionRef = useRef(0);
  if (open) {
    openPropsRef.current = {
      algorithm,
      allowMd5,
      allowUnchangedSubmit,
      title,
      submitLabel,
    };
    if (!prevOpenRef.current) {
      sessionRef.current += 1;
    }
  }
  prevOpenRef.current = open;
  const stableProps = openPropsRef.current;

  return (
    <Sheet open={open} onOpenChange={(nextOpen) => !nextOpen && onDismiss()}>
      <SheetContent width="standard">
        <MaskingAlgorithmForm
          key={sessionRef.current}
          algorithm={stableProps.algorithm}
          allowMd5={stableProps.allowMd5}
          allowUnchangedSubmit={stableProps.allowUnchangedSubmit}
          title={stableProps.title}
          submitLabel={stableProps.submitLabel}
          submitting={submitting}
          topContent={topContent}
          onApply={onApply}
          onDismiss={onDismiss}
        />
      </SheetContent>
    </Sheet>
  );
}

interface MaskingAlgorithmFormProps {
  algorithm?: Algorithm;
  allowMd5?: boolean;
  allowUnchangedSubmit?: boolean;
  title?: string;
  submitLabel?: string;
  submitting: boolean;
  topContent?: ReactNode;
  onApply: (algorithm: Algorithm) => void;
  onDismiss: () => void;
}

function MaskingAlgorithmForm({
  algorithm,
  allowMd5,
  allowUnchangedSubmit = false,
  title,
  submitLabel,
  submitting,
  topContent,
  onApply,
  onDismiss,
}: MaskingAlgorithmFormProps) {
  const { t } = useTranslation();
  const [submitted, setSubmitted] = useState(false);
  const [current, setCurrent] = useState<{
    algorithm: Algorithm;
    errorMessage: string;
  }>(() => ({
    algorithm: algorithm ?? createDefaultFullMaskAlgorithm(),
    errorMessage: "",
  }));

  const handleFieldsChange = useCallback((next: MaskingAlgorithmChange) => {
    setCurrent({
      algorithm: next.algorithm,
      errorMessage: next.errorMessage,
    });
  }, []);

  const handleMaskingTypeChange = useCallback(() => {
    setSubmitted(false);
  }, []);

  const isUnchanged = Boolean(
    algorithm && !allowUnchangedSubmit && isEqual(current.algorithm, algorithm)
  );

  const handleSubmit = (event: SyntheticEvent<HTMLFormElement>) => {
    event.preventDefault();
    setSubmitted(true);
    if (submitting || isUnchanged || current.errorMessage) return;
    onApply(current.algorithm);
  };

  return (
    <form className="flex min-h-0 flex-1 flex-col" onSubmit={handleSubmit}>
      <SheetHeader>
        <SheetTitle>
          {title ??
            t("settings.sensitive-data.semantic-types.table.masking-algorithm")}
        </SheetTitle>
      </SheetHeader>

      <SheetBody className={topContent ? "gap-4" : undefined}>
        {topContent}
        <MaskingAlgorithmFields
          initialAlgorithm={algorithm}
          allowMd5={allowMd5}
          disabled={submitting}
          submitted={submitted}
          onMaskingTypeChange={handleMaskingTypeChange}
          onChange={handleFieldsChange}
        />
      </SheetBody>

      <SheetFooter>
        <Button
          type="button"
          appearance="secondary"
          disabled={submitting}
          onClick={onDismiss}
        >
          {t("common.cancel")}
        </Button>
        <Button
          type="submit"
          disabled={
            submitting || isUnchanged || (submitted && !!current.errorMessage)
          }
        >
          {submitLabel ?? (algorithm ? t("common.update") : t("common.create"))}
        </Button>
      </SheetFooter>
    </form>
  );
}
