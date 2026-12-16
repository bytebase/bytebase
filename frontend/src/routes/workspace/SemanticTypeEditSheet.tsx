import { create } from "@bufbuild/protobuf";
import { isEqual } from "lodash-es";
import { ImagePlus } from "lucide-react";
import {
  type ChangeEvent,
  type ReactNode,
  type SyntheticEvent,
  useCallback,
  useEffect,
  useId,
  useMemo,
  useRef,
  useState,
} from "react";
import { useTranslation } from "react-i18next";
import {
  type MaskingAlgorithmChange,
  MaskingAlgorithmFields,
} from "@/components/MaskingAlgorithmFields";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { CopyButton } from "@/components/ui/copy-button";
import {
  FormError,
  FormField,
  FormFieldGroup,
  FormLabel,
} from "@/components/ui/form";
import { Input } from "@/components/ui/input";
import {
  Sheet,
  SheetBody,
  SheetContent,
  SheetFooter,
  SheetHeader,
  SheetTitle,
} from "@/components/ui/sheet";
import { getMaskingType } from "@/lib/sensitive-data/components-utils";
import type {
  Algorithm,
  SemanticTypeSetting_SemanticType,
} from "@/types/proto-es/v1/setting_service_pb";
import { SemanticTypeSetting_SemanticTypeSchema } from "@/types/proto-es/v1/setting_service_pb";

const SUPPORTED_IMAGE_EXTENSIONS = [".jpg", ".jpeg", ".png", ".webp", ".svg"];
const MAX_FILE_SIZE_BYTES = 2 * 1024 * 1024; // 2 MiB

export interface SemanticTypeEditSheetProps {
  open: boolean;
  mode: "CREATE" | "EDIT";
  item?: SemanticTypeSetting_SemanticType;
  submitting: boolean;
  topContent?: ReactNode;
  onConfirm: (item: SemanticTypeSetting_SemanticType) => Promise<void> | void;
  onDismiss: () => void;
  onDirtyChange: (dirty: boolean) => void;
}

export function SemanticTypeEditSheet({
  open,
  mode,
  item,
  submitting,
  topContent,
  onConfirm,
  onDismiss,
  onDirtyChange,
}: SemanticTypeEditSheetProps) {
  // Freeze last-open props so the inner form stays visually stable while the
  // Sheet plays its close transition, and bump the key on each fresh open.
  const openPropsRef = useRef({ mode, item });
  const prevOpenRef = useRef(false);
  const sessionRef = useRef(0);
  if (open) {
    openPropsRef.current = { mode, item };
    if (!prevOpenRef.current) {
      sessionRef.current += 1;
    }
  }
  prevOpenRef.current = open;
  const stable = openPropsRef.current;

  return (
    <Sheet
      open={open}
      onOpenChange={(nextOpen) => {
        if (!nextOpen && !submitting) {
          onDismiss();
        }
      }}
    >
      <SheetContent width="standard">
        {stable.item && (
          <SemanticTypeEditForm
            key={`${sessionRef.current}-${stable.item.id}`}
            mode={stable.mode}
            item={stable.item}
            submitting={submitting}
            topContent={topContent}
            onConfirm={onConfirm}
            onDismiss={onDismiss}
            onDirtyChange={onDirtyChange}
          />
        )}
      </SheetContent>
    </Sheet>
  );
}

interface SemanticTypeEditFormProps {
  mode: "CREATE" | "EDIT";
  item: SemanticTypeSetting_SemanticType;
  submitting: boolean;
  topContent?: ReactNode;
  onConfirm: (item: SemanticTypeSetting_SemanticType) => Promise<void> | void;
  onDismiss: () => void;
  onDirtyChange: (dirty: boolean) => void;
}

function SemanticTypeEditForm({
  mode,
  item,
  submitting,
  topContent,
  onConfirm,
  onDismiss,
  onDirtyChange,
}: SemanticTypeEditFormProps) {
  const { t } = useTranslation();
  const titleInputId = useId();
  const titleErrorId = useId();
  const descriptionInputId = useId();
  const iconInputId = useId();
  const iconErrorId = useId();
  const titleInputRef = useRef<HTMLInputElement>(null);
  const fileInputRef = useRef<HTMLInputElement>(null);

  const [title, setTitle] = useState(item.title);
  const [description, setDescription] = useState(item.description);
  const [icon, setIcon] = useState(item.icon ?? "");
  const [fileError, setFileError] = useState("");
  const [titleTouched, setTitleTouched] = useState(false);
  const [submitted, setSubmitted] = useState(false);

  const hasInitialAlgorithm = Boolean(getMaskingType(item.algorithm));
  const [algorithmRemoved, setAlgorithmRemoved] = useState(false);
  const [algorithm, setAlgorithm] = useState<Algorithm | undefined>(
    hasInitialAlgorithm ? item.algorithm : undefined
  );
  const [algorithmErrorMessage, setAlgorithmErrorMessage] = useState("");
  const [algorithmHasUnserializedDraft, setAlgorithmHasUnserializedDraft] =
    useState(false);

  const handleAlgorithmFieldsChange = useCallback(
    (next: MaskingAlgorithmChange) => {
      setAlgorithm(next.algorithm);
      setAlgorithmErrorMessage(next.errorMessage);
      setAlgorithmHasUnserializedDraft(Boolean(next.hasUnserializedDraft));
    },
    []
  );

  const handleMaskingTypeChange = useCallback(() => {
    setSubmitted(false);
  }, []);

  const activeAlgorithm =
    hasInitialAlgorithm && !algorithmRemoved ? algorithm : undefined;
  const algorithmUnchanged =
    hasInitialAlgorithm &&
    !algorithmRemoved &&
    !algorithmHasUnserializedDraft &&
    isEqual(algorithm, item.algorithm);

  const dirty = useMemo(() => {
    if (mode === "CREATE") return true;
    return (
      title !== item.title ||
      description !== item.description ||
      icon !== (item.icon ?? "") ||
      algorithmRemoved ||
      (hasInitialAlgorithm && !algorithmUnchanged)
    );
  }, [
    mode,
    title,
    item.title,
    description,
    item.description,
    icon,
    item.icon,
    algorithmRemoved,
    hasInitialAlgorithm,
    algorithmUnchanged,
  ]);

  useEffect(() => {
    onDirtyChange(dirty);
  }, [dirty, onDirtyChange]);

  const titleEmpty = !title.trim();
  const showTitleError = (titleTouched || submitted) && titleEmpty;
  const algorithmInvalid =
    hasInitialAlgorithm &&
    !algorithmRemoved &&
    !algorithmUnchanged &&
    Boolean(algorithmErrorMessage);
  const hasBlockingError = titleEmpty || algorithmInvalid || Boolean(fileError);

  const shouldAutoFocusTitle = !(
    typeof window !== "undefined" &&
    window.matchMedia?.("(hover: none) and (pointer: coarse)")?.matches
  );

  const handleFileSelect = (event: ChangeEvent<HTMLInputElement>) => {
    const file = event.target.files?.[0];
    if (!file) return;
    if (file.size > MAX_FILE_SIZE_BYTES) {
      setFileError(
        t("settings.sensitive-data.semantic-types.error.icon-too-large")
      );
      event.target.value = "";
      return;
    }
    setFileError("");
    const reader = new FileReader();
    reader.onload = () => setIcon(reader.result as string);
    reader.readAsDataURL(file);
    // Reset input so re-selecting the same file still fires onChange.
    event.target.value = "";
  };

  const handleClearIcon = () => {
    setIcon("");
    setFileError("");
  };

  const handleSubmit = (event: SyntheticEvent<HTMLFormElement>) => {
    event.preventDefault();
    setSubmitted(true);
    if (submitting || (mode === "EDIT" && !dirty)) return;
    if (titleEmpty) {
      titleInputRef.current?.focus();
      return;
    }
    if (algorithmInvalid || fileError) return;
    void onConfirm(
      create(SemanticTypeSetting_SemanticTypeSchema, {
        id: item.id,
        title: title.trim(),
        description,
        icon,
        ...(activeAlgorithm ? { algorithm: activeAlgorithm } : {}),
      })
    );
  };

  const canSubmit =
    !submitting &&
    (mode === "CREATE" || dirty) &&
    !(submitted && hasBlockingError);

  return (
    <form className="flex min-h-0 flex-1 flex-col" onSubmit={handleSubmit}>
      <SheetHeader closeDisabled={submitting}>
        <SheetTitle>
          {mode === "CREATE"
            ? t("settings.sensitive-data.semantic-types.create-title")
            : t("settings.sensitive-data.semantic-types.edit-title")}
        </SheetTitle>
      </SheetHeader>

      <SheetBody className="gap-4">
        {topContent}
        <FormFieldGroup>
          {mode === "EDIT" && (
            <FormField
              title={
                <span className="text-sm font-medium text-control">
                  {t("common.id")}
                </span>
              }
            >
              <div className="flex min-w-0 items-center justify-between gap-2 rounded-sm border border-block-border bg-control-bg px-3 py-1.5">
                <code
                  className="min-w-0 truncate font-mono text-xs text-control"
                  title={item.id}
                >
                  {item.id}
                </code>
                <CopyButton
                  content={item.id}
                  label={t("settings.sensitive-data.semantic-types.copy-id")}
                  size="xs"
                  className="shrink-0"
                />
              </div>
            </FormField>
          )}

          <FormField
            title={
              <FormLabel htmlFor={titleInputId}>
                {t("settings.sensitive-data.semantic-types.table.title")}
              </FormLabel>
            }
          >
            <Input
              id={titleInputId}
              ref={titleInputRef}
              autoFocus={shouldAutoFocusTitle}
              value={title}
              disabled={submitting}
              aria-invalid={showTitleError || undefined}
              aria-describedby={showTitleError ? titleErrorId : undefined}
              placeholder={t(
                "settings.sensitive-data.semantic-types.title-placeholder"
              )}
              onChange={(event) => setTitle(event.target.value)}
              onBlur={() => setTitleTouched(true)}
            />
            {showTitleError && (
              <FormError id={titleErrorId}>
                {t(
                  "settings.sensitive-data.semantic-types.error.title-required"
                )}
              </FormError>
            )}
          </FormField>

          <FormField
            title={
              <FormLabel htmlFor={descriptionInputId}>
                {t("settings.sensitive-data.semantic-types.table.description")}
              </FormLabel>
            }
          >
            <Input
              id={descriptionInputId}
              value={description}
              disabled={submitting}
              placeholder={t(
                "settings.sensitive-data.semantic-types.description-placeholder"
              )}
              onChange={(event) => setDescription(event.target.value)}
            />
          </FormField>

          <FormField
            title={
              <FormLabel htmlFor={iconInputId}>
                {t("settings.sensitive-data.semantic-types.table.icon")}
              </FormLabel>
            }
            description={t("settings.sensitive-data.semantic-types.icon-hint")}
          >
            <div className="flex flex-wrap items-center gap-3">
              <label
                htmlFor={iconInputId}
                className="flex size-12 shrink-0 cursor-pointer items-center justify-center overflow-hidden rounded-sm border border-dashed border-control-border bg-control-bg focus-within:ring-2 focus-within:ring-accent"
              >
                {icon ? (
                  <img src={icon} alt="" className="size-8 object-contain" />
                ) : (
                  <ImagePlus
                    className="size-5 text-control-placeholder"
                    aria-hidden="true"
                  />
                )}
                <Input
                  id={iconInputId}
                  ref={fileInputRef}
                  type="file"
                  disabled={submitting}
                  aria-label={t("common.upload")}
                  aria-invalid={!!fileError || undefined}
                  aria-describedby={fileError ? iconErrorId : undefined}
                  className="sr-only"
                  accept={SUPPORTED_IMAGE_EXTENSIONS.join(",")}
                  onChange={handleFileSelect}
                />
              </label>
              <div className="flex flex-wrap items-center gap-2">
                <Button
                  type="button"
                  appearance="outline"
                  size="sm"
                  disabled={submitting}
                  onClick={() => fileInputRef.current?.click()}
                >
                  {t("common.upload")}
                </Button>
                {icon && (
                  <Button
                    type="button"
                    appearance="ghost"
                    size="sm"
                    disabled={submitting}
                    onClick={handleClearIcon}
                  >
                    {t("common.remove")}
                  </Button>
                )}
              </div>
            </div>
            {fileError && <FormError id={iconErrorId}>{fileError}</FormError>}
          </FormField>

          {hasInitialAlgorithm && (
            <FormField
              title={
                <div className="flex flex-wrap items-center gap-2 text-sm font-medium text-control">
                  <span>
                    {t(
                      "settings.sensitive-data.semantic-types.table.masking-algorithm"
                    )}
                  </span>
                  <Badge variant="attention">
                    {t(
                      "settings.sensitive-data.semantic-types.legacy-fallback-algorithm"
                    )}
                  </Badge>
                </div>
              }
            >
              {algorithmRemoved ? (
                <div className="flex flex-wrap items-center justify-between gap-2 rounded-sm border border-block-border px-4 py-3">
                  <span className="text-sm text-control-light">
                    {t(
                      "settings.sensitive-data.semantic-types.managed-by-rules"
                    )}
                  </span>
                  <Button
                    type="button"
                    appearance="outline"
                    size="sm"
                    disabled={submitting}
                    onClick={() => setAlgorithmRemoved(false)}
                  >
                    {t(
                      "settings.sensitive-data.semantic-types.keep-fallback-algorithm"
                    )}
                  </Button>
                </div>
              ) : (
                <div className="flex flex-col gap-3 rounded-sm border border-block-border p-4">
                  <MaskingAlgorithmFields
                    initialAlgorithm={item.algorithm}
                    disabled={submitting}
                    submitted={submitted && !algorithmUnchanged}
                    onMaskingTypeChange={handleMaskingTypeChange}
                    onChange={handleAlgorithmFieldsChange}
                  />
                  <div className="flex justify-end">
                    <Button
                      type="button"
                      appearance="outline"
                      size="sm"
                      disabled={submitting}
                      onClick={() => {
                        setAlgorithmRemoved(true);
                        setAlgorithmErrorMessage("");
                      }}
                    >
                      {t(
                        "settings.sensitive-data.semantic-types.remove-fallback-algorithm"
                      )}
                    </Button>
                  </div>
                </div>
              )}
            </FormField>
          )}
        </FormFieldGroup>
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
        <Button type="submit" disabled={!canSubmit}>
          {mode === "CREATE" ? t("common.create") : t("common.save")}
        </Button>
      </SheetFooter>
    </form>
  );
}
