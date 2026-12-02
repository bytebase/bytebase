import { isEqual } from "lodash-es";
import { type ChangeEvent, useRef, useState } from "react";
import { useTranslation } from "react-i18next";
import { Alert } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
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
  SheetDescription,
  SheetFooter,
  SheetHeader,
  SheetTitle,
} from "@/components/ui/sheet";
import {
  hasErrors,
  type SemanticTypeDraft,
  validateSemanticType,
} from "./catalogTagsDraft";
import { SemanticTypeIcon } from "./SemanticTypeIcon";

const MAX_ICON_BYTES = 2 * 1024 * 1024;
const ICON_FILE_TYPES = ".jpg,.jpeg,.png,.webp,.svg";

const emptySemanticType = (): SemanticTypeDraft => ({
  id: "",
  title: "",
  description: "",
  icon: "",
});

interface Props {
  open: boolean;
  // Undefined creates a new type.
  semanticType: SemanticTypeDraft | undefined;
  // Prefills a new type, e.g. from an Agent draft. Its ID is kept.
  proposal?: SemanticTypeDraft;
  // Every ID in use except the edited type's, built-ins included.
  otherIds: string[];
  onClose: () => void;
  // Resolves when saved; rejects with the message to show.
  onSave: (semanticType: SemanticTypeDraft) => Promise<void>;
}

export function SemanticTypeSheet({
  open,
  semanticType,
  proposal,
  otherIds,
  onClose,
  onSave,
}: Props) {
  // Freeze the edited type so the form stays stable while the sheet closes.
  const openRef = useRef({ semanticType, proposal, otherIds });
  if (open) openRef.current = { semanticType, proposal, otherIds };
  const stable = openRef.current;
  return (
    <Sheet open={open} onOpenChange={(next) => !next && onClose()}>
      <SheetContent width="standard">
        <SemanticTypeForm
          key={
            stable.semanticType?.id ??
            (stable.proposal ? `proposal-${stable.proposal.id}` : "new")
          }
          semanticType={stable.semanticType}
          proposal={stable.proposal}
          otherIds={stable.otherIds}
          onClose={onClose}
          onSave={onSave}
        />
      </SheetContent>
    </Sheet>
  );
}

function SemanticTypeForm({
  semanticType,
  proposal,
  otherIds,
  onClose,
  onSave,
}: Omit<Props, "open">) {
  const { t } = useTranslation();
  const isCreate = semanticType === undefined;
  const [initial] = useState(
    () => semanticType ?? proposal ?? emptySemanticType()
  );
  const [draft, setDraft] = useState(initial);
  const [saving, setSaving] = useState(false);
  const [saveError, setSaveError] = useState<string>();
  const [iconError, setIconError] = useState(false);
  const fileInputRef = useRef<HTMLInputElement>(null);

  const errors = validateSemanticType(draft, otherIds);
  const dirty = !isEqual(draft, initial) || !!proposal;
  const update = (patch: Partial<SemanticTypeDraft>) =>
    setDraft((current) => ({ ...current, ...patch }));

  const onFileSelect = (event: ChangeEvent<HTMLInputElement>) => {
    const file = event.target.files?.[0];
    event.target.value = "";
    if (!file) return;
    if (file.size > MAX_ICON_BYTES) {
      setIconError(true);
      return;
    }
    setIconError(false);
    const reader = new FileReader();
    reader.onload = () => update({ icon: String(reader.result) });
    reader.readAsDataURL(file);
  };

  const save = async () => {
    if (hasErrors(errors)) return;
    setSaving(true);
    setSaveError(undefined);
    try {
      await onSave(draft);
      onClose();
    } catch (error) {
      setSaveError(String(error instanceof Error ? error.message : error));
      setSaving(false);
    }
  };

  const showError = (message?: string) =>
    dirty && message && <FormError>{t(message)}</FormError>;
  const isImageIcon = draft.icon.startsWith("data:");

  return (
    <>
      <SheetHeader>
        <SheetTitle>
          {isCreate
            ? t("settings.catalog-tags.semantic-types.add")
            : t("settings.catalog-tags.semantic-types.edit")}
        </SheetTitle>
        <SheetDescription>
          {t("settings.catalog-tags.semantic-types.description")}
        </SheetDescription>
      </SheetHeader>
      <SheetBody className="gap-y-6">
        {saveError && <Alert variant="error" description={saveError} />}
        <FormFieldGroup>
          <FormField
            title={
              <FormLabel htmlFor="semantic-type-id">{t("common.id")}</FormLabel>
            }
            description={t(
              "settings.catalog-tags.semantic-types.id-description"
            )}
          >
            <Input
              id="semantic-type-id"
              value={draft.id}
              disabled={!isCreate || !!proposal || saving}
              placeholder="employee_id"
              aria-invalid={dirty && !!errors.id}
              onChange={(event) => update({ id: event.target.value })}
            />
            {isCreate && showError(errors.id)}
          </FormField>
          <FormField
            title={
              <FormLabel htmlFor="semantic-type-title">
                {t("settings.sensitive-data.semantic-types.table.title")}
              </FormLabel>
            }
          >
            <Input
              id="semantic-type-title"
              value={draft.title}
              disabled={saving}
              aria-invalid={dirty && !!errors.title}
              onChange={(event) => update({ title: event.target.value })}
            />
            {showError(errors.title)}
          </FormField>
          <FormField
            title={
              <FormLabel htmlFor="semantic-type-description">
                {t("settings.sensitive-data.semantic-types.table.description")}
              </FormLabel>
            }
          >
            <Input
              id="semantic-type-description"
              value={draft.description}
              disabled={saving}
              onChange={(event) => update({ description: event.target.value })}
            />
          </FormField>
          <FormField
            title={
              <FormLabel htmlFor="semantic-type-icon">
                {t("settings.sensitive-data.semantic-types.table.icon")}
              </FormLabel>
            }
            description={t(
              "settings.catalog-tags.semantic-types.icon-description"
            )}
          >
            <div className="flex flex-wrap items-center gap-2">
              <SemanticTypeIcon icon={draft.icon} />
              <Input
                id="semantic-type-icon"
                className="w-40"
                value={isImageIcon ? "" : draft.icon}
                disabled={saving || isImageIcon}
                onChange={(event) => update({ icon: event.target.value })}
              />
              <Button
                appearance="outline"
                disabled={saving}
                onClick={() => fileInputRef.current?.click()}
              >
                {t("settings.catalog-tags.upload-image")}
              </Button>
              {draft.icon && (
                <Button
                  appearance="outline"
                  disabled={saving}
                  onClick={() => update({ icon: "" })}
                >
                  {t("common.clear")}
                </Button>
              )}
              <Input
                ref={fileInputRef}
                type="file"
                className="hidden"
                accept={ICON_FILE_TYPES}
                aria-label={t("settings.catalog-tags.upload-image")}
                onChange={onFileSelect}
              />
            </div>
            {iconError && (
              <FormError>
                {t("settings.catalog-tags.error.image-too-large")}
              </FormError>
            )}
          </FormField>
        </FormFieldGroup>
      </SheetBody>
      <SheetFooter>
        <Button appearance="outline" disabled={saving} onClick={onClose}>
          {t("common.cancel")}
        </Button>
        <Button
          disabled={saving || hasErrors(errors) || (!isCreate && !dirty)}
          onClick={() => void save()}
        >
          {isCreate ? t("common.create") : t("common.update")}
        </Button>
      </SheetFooter>
    </>
  );
}
