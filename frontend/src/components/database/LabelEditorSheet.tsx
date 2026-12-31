import { LoaderCircle, Plus, X } from "lucide-react";
import { useEffect, useRef, useState } from "react";
import { useTranslation } from "react-i18next";
import { Alert } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { IconButton } from "@/components/ui/icon-button";
import { Input } from "@/components/ui/input";
import {
  Sheet,
  SheetBody,
  SheetContent,
  SheetFooter,
  SheetHeader,
  SheetTitle,
} from "@/components/ui/sheet";
import type { Database } from "@/types/proto-es/v1/database_service_pb";

export function LabelEditorSheet({
  open,
  databases,
  onClose,
  onApply,
}: {
  open: boolean;
  databases: Database[];
  onClose: () => void;
  onApply: (labelsList: { [key: string]: string }[]) => Promise<void>;
}) {
  const { t } = useTranslation();
  const [labelsList, setLabelsList] = useState<{ [key: string]: string }[]>([]);
  const editing = useRef<Database[] | null>(null);
  const [failed, setFailed] = useState(false);
  const [applying, setApplying] = useState(false);
  const [newKey, setNewKey] = useState("");
  const [newValue, setNewValue] = useState("");

  useEffect(() => {
    if (!open) {
      editing.current = null;
      return;
    }
    // Store refreshes replace the database array, but not the draft's targets.
    const previous = editing.current;
    if (
      previous?.length === databases.length &&
      databases.every(
        (database, index) => database.name === previous[index].name
      )
    )
      return;
    editing.current = databases;
    setLabelsList(databases.map((db) => ({ ...db.labels })));
    setFailed(false);
    setNewKey("");
    setNewValue("");
  }, [open, databases]);

  const addLabelToAll = () => {
    if (!newKey.trim()) return;
    setLabelsList((prev) =>
      prev.map((labels) => ({ ...labels, [newKey.trim()]: newValue.trim() }))
    );
    setNewKey("");
    setNewValue("");
  };

  const removeLabel = (key: string) => {
    setLabelsList((prev) =>
      prev.map((labels) => {
        const next = { ...labels };
        delete next[key];
        return next;
      })
    );
  };

  const allKeys = Array.from(
    new Set(labelsList.flatMap((labels) => Object.keys(labels)))
  ).sort((a, b) => a.localeCompare(b));

  const getDisplayValue = (key: string): { value: string; mixed: boolean } => {
    const values = new Set(
      labelsList.map((labels) => labels[key] ?? "").filter(Boolean)
    );
    if (values.size === 0) return { value: "", mixed: false };
    if (values.size === 1) return { value: [...values][0], mixed: false };
    return { value: t("database.mixed-label-values"), mixed: true };
  };

  const hasMixedValues = allKeys.some((key) => getDisplayValue(key).mixed);

  return (
    <Sheet open={open} onOpenChange={(next) => !next && !applying && onClose()}>
      <SheetContent width="narrow">
        <SheetHeader closeDisabled={applying}>
          <SheetTitle>{t("database.edit-labels")}</SheetTitle>
        </SheetHeader>
        <SheetBody>
          {failed && (
            <Alert
              variant="error"
              className="mb-4"
              description={t("label.update-failed")}
            />
          )}
          {hasMixedValues && (
            <Alert
              variant="warning"
              className="mb-4"
              description={t("database.mixed-label-values-warning")}
            />
          )}
          <div className="flex items-center gap-x-2 mb-4">
            <Input
              disabled={applying}
              placeholder={t("common.key")}
              value={newKey}
              onChange={(e) => setNewKey(e.target.value)}
              className="flex-1"
            />
            <span className="text-control-placeholder">:</span>
            <Input
              disabled={applying}
              placeholder={t("common.value")}
              value={newValue}
              onChange={(e) => setNewValue(e.target.value)}
              className="flex-1"
              onKeyDown={(e) => {
                if (e.key === "Enter") addLabelToAll();
              }}
            />
            <IconButton
              tooltip
              icon={Plus}
              aria-label={t("label.add-label")}
              size="md"
              appearance="outline"
              onClick={addLabelToAll}
              disabled={applying || !newKey.trim()}
            />
          </div>
          {allKeys.length > 0 ? (
            <div className="flex flex-col gap-y-2">
              {allKeys.map((key) => {
                const { value, mixed } = getDisplayValue(key);
                return (
                  <div
                    key={key}
                    className="flex items-center justify-between rounded-xs bg-control-bg px-3 py-2"
                  >
                    <span className="min-w-0 wrap-anywhere text-sm">
                      {key}:
                      {mixed ? (
                        <span className="italic text-control-placeholder ml-1">
                          {value}
                        </span>
                      ) : (
                        value
                      )}
                    </span>
                    <IconButton
                      tooltip
                      icon={X}
                      disabled={applying}
                      aria-label={t("label.remove-label", { key })}
                      onClick={() => removeLabel(key)}
                    />
                  </div>
                );
              })}
            </div>
          ) : (
            <p className="text-sm text-control-placeholder">
              {t("common.no-data")}
            </p>
          )}
          <span className="sr-only" role="status">
            {applying ? t("common.updating") : null}
          </span>
        </SheetBody>
        <SheetFooter>
          <Button appearance="secondary" disabled={applying} onClick={onClose}>
            {t("common.cancel")}
          </Button>
          <Button
            className="inline-grid"
            disabled={applying}
            aria-busy={applying}
            onClick={async () => {
              setFailed(false);
              setApplying(true);
              try {
                await onApply(labelsList);
              } catch {
                setFailed(true);
                return;
              } finally {
                setApplying(false);
              }
              onClose();
            }}
          >
            <span
              className="col-start-1 row-start-1 aria-hidden:invisible"
              aria-hidden={applying}
            >
              {t("common.update")}
            </span>
            <span
              className="col-start-1 row-start-1 inline-flex items-center gap-1.5 aria-hidden:invisible"
              aria-hidden={!applying}
            >
              <LoaderCircle
                className="size-4 animate-spin"
                aria-hidden="true"
              />
              {t("common.updating")}
            </span>
          </Button>
        </SheetFooter>
      </SheetContent>
    </Sheet>
  );
}
