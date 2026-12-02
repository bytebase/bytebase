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
  withPendingValue,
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
  const [saving, setSaving] = useState(false);
  return (
    <Sheet open={open} onOpenChange={(next) => !next && !saving && onClose()}>
      <SheetContent width="standard">
        <CustomTagForm
          key={stable.customTag?.key ?? "new"}
          customTag={stable.customTag}
          otherKeys={stable.otherKeys}
          saving={saving}
          setSaving={setSaving}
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
  saving,
  setSaving,
  onClose,
  onSave,
}: Omit<Props, "open"> & {
  saving: boolean;
  setSaving: (saving: boolean) => void;
}) {
  const { t } = useTranslation();
  const isCreate = customTag === undefined;
  const [initial] = useState(() => customTag ?? emptyCustomTag());
  const [draft, setDraft] = useState(initial);
  const [pendingValue, setPendingValue] = useState("");
  const [touched, setTouched] = useState({ key: false, allowedValues: false });
  const [saveError, setSaveError] = useState<string>();

  const submitted = {
    ...draft,
    allowedValues: withPendingValue(draft.allowedValues, pendingValue),
  };
  const errors = validateCustomTag(submitted, otherKeys);
  const dirty = !isEqual(submitted, initial);
  const keyError = isCreate && touched.key ? errors.key : undefined;
  const valuesError = touched.allowedValues ? errors.allowedValues : undefined;
  const update = (patch: Partial<CustomTagDraft>) =>
    setDraft((current) => ({ ...current, ...patch }));

  const save = async () => {
    if (saving) return;
    if (hasErrors(errors)) {
      setTouched({ key: true, allowedValues: true });
      return;
    }
    setSaving(true);
    setSaveError(undefined);
    try {
      await onSave(submitted);
      onClose();
    } catch (error) {
      setSaveError(String(error instanceof Error ? error.message : error));
    } finally {
      setSaving(false);
    }
  };

  return (
    <form
      className="flex min-h-0 flex-1 flex-col"
      noValidate
      onSubmit={(event) => {
        event.preventDefault();
        void save();
      }}
    >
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
              placeholder={t(
                "settings.catalog-tags.custom-tags.key-placeholder"
              )}
              spellCheck={false}
              autoComplete="off"
              aria-invalid={!!keyError}
              aria-describedby={keyError ? "custom-tag-key-error" : undefined}
              onChange={(event) => update({ key: event.target.value })}
              onBlur={() =>
                setTouched((current) => ({ ...current, key: true }))
              }
            />
            {keyError && (
              <FormError id="custom-tag-key-error">{t(keyError)}</FormError>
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
              inputValue={pendingValue}
              onInputValueChange={setPendingValue}
              disabled={saving}
              aria-invalid={!!valuesError}
              aria-describedby={
                valuesError ? "custom-tag-values-error" : undefined
              }
              removeLabel={(value) =>
                t("settings.catalog-tags.custom-tags.remove-value", { value })
              }
              onChange={(allowedValues) => update({ allowedValues })}
              onBlur={() =>
                setTouched((current) => ({ ...current, allowedValues: true }))
              }
            />
            {valuesError && (
              <FormError id="custom-tag-values-error">
                {t(valuesError)}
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
          type="submit"
          aria-busy={saving}
          disabled={saving || hasErrors(errors) || !dirty}
        >
          {saving
            ? t(isCreate ? "common.creating" : "common.updating")
            : t(isCreate ? "common.create" : "common.update")}
        </Button>
      </SheetFooter>
    </form>
  );
}
