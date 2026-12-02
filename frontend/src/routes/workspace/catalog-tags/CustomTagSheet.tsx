import { isEqual } from "lodash-es";
import { useRef, useState } from "react";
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
import { TagInput } from "@/components/ui/tag-input";
import {
  type CustomTagDraft,
  hasErrors,
  validateCustomTag,
} from "./catalogTagsDraft";

const emptyCustomTag = (): CustomTagDraft => ({
  key: "",
  title: "",
  allowedValues: [],
});

interface Props {
  open: boolean;
  // Undefined creates a new tag.
  customTag: CustomTagDraft | undefined;
  // Every key in use except the edited tag's.
  otherKeys: string[];
  onClose: () => void;
  // Resolves when saved; rejects with the message to show.
  onSave: (customTag: CustomTagDraft) => Promise<void>;
}

export function CustomTagSheet({
  open,
  customTag,
  otherKeys,
  onClose,
  onSave,
}: Props) {
  // Freeze the edited tag so the form stays stable while the sheet closes.
  const openRef = useRef({ customTag, otherKeys });
  if (open) openRef.current = { customTag, otherKeys };
  const stable = openRef.current;
  return (
    <Sheet open={open} onOpenChange={(next) => !next && onClose()}>
      <SheetContent width="standard">
        <CustomTagForm
          key={stable.customTag?.key ?? "new"}
          customTag={stable.customTag}
          otherKeys={stable.otherKeys}
          onClose={onClose}
          onSave={onSave}
        />
      </SheetContent>
    </Sheet>
  );
}

function CustomTagForm({
  customTag,
  otherKeys,
  onClose,
  onSave,
}: Omit<Props, "open">) {
  const { t } = useTranslation();
  const isCreate = customTag === undefined;
  const [initial] = useState(() => customTag ?? emptyCustomTag());
  const [draft, setDraft] = useState(initial);
  const [saving, setSaving] = useState(false);
  const [saveError, setSaveError] = useState<string>();

  const errors = validateCustomTag(draft, otherKeys);
  const dirty = !isEqual(draft, initial);
  const update = (patch: Partial<CustomTagDraft>) =>
    setDraft((current) => ({ ...current, ...patch }));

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

  return (
    <>
      <SheetHeader>
        <SheetTitle>
          {isCreate
            ? t("settings.catalog-tags.custom-tags.add")
            : t("settings.catalog-tags.custom-tags.edit")}
        </SheetTitle>
        <SheetDescription>
          {t("settings.catalog-tags.custom-tags.description")}
        </SheetDescription>
      </SheetHeader>
      <SheetBody className="gap-y-6">
        {saveError && <Alert variant="error" description={saveError} />}
        <FormFieldGroup>
          <FormField
            title={
              <FormLabel htmlFor="custom-tag-key">{t("common.key")}</FormLabel>
            }
            description={t("settings.catalog-tags.custom-tags.key-description")}
          >
            <Input
              id="custom-tag-key"
              value={draft.key}
              disabled={!isCreate || saving}
              placeholder="classification"
              aria-invalid={dirty && !!errors.key}
              onChange={(event) => update({ key: event.target.value })}
            />
            {isCreate && dirty && errors.key && (
              <FormError>{t(errors.key)}</FormError>
            )}
          </FormField>
          <FormField
            title={
              <FormLabel htmlFor="custom-tag-title">
                {t("common.title")}
              </FormLabel>
            }
          >
            <Input
              id="custom-tag-title"
              value={draft.title}
              disabled={saving}
              onChange={(event) => update({ title: event.target.value })}
            />
          </FormField>
          <FormField
            title={
              <FormLabel htmlFor="custom-tag-values">
                {t("settings.catalog-tags.custom-tags.allowed-values")}
              </FormLabel>
            }
            description={t(
              "settings.catalog-tags.custom-tags.allowed-values-description"
            )}
          >
            <TagInput
              id="custom-tag-values"
              value={draft.allowedValues}
              disabled={saving}
              aria-invalid={dirty && !!errors.allowedValues}
              removeLabel={(value) =>
                t("settings.catalog-tags.custom-tags.remove-value", { value })
              }
              onChange={(allowedValues) => update({ allowedValues })}
            />
            {dirty && errors.allowedValues && (
              <FormError>{t(errors.allowedValues)}</FormError>
            )}
          </FormField>
        </FormFieldGroup>
      </SheetBody>
      <SheetFooter>
        <Button appearance="outline" disabled={saving} onClick={onClose}>
          {t("common.cancel")}
        </Button>
        <Button
          disabled={saving || hasErrors(errors) || !dirty}
          onClick={() => void save()}
        >
          {isCreate ? t("common.create") : t("common.update")}
        </Button>
      </SheetFooter>
    </>
  );
}
