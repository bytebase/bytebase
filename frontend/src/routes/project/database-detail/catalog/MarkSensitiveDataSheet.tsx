import { ConnectError } from "@connectrpc/connect";
import { Loader2 } from "lucide-react";
import { useRef, useState } from "react";
import { useTranslation } from "react-i18next";
import { SemanticTypeSelect } from "@/components/SemanticTypeSelect";
import { Alert } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import {
  FormError,
  FormField,
  FormFieldGroup,
  FormLabel,
} from "@/components/ui/form";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import {
  Sheet,
  SheetBody,
  SheetContent,
  SheetDescription,
  SheetFooter,
  SheetHeader,
  SheetTitle,
} from "@/components/ui/sheet";
import { useAppDatabaseMetadata } from "@/hooks/useAppDatabaseMetadata";
import { updateColumnCatalog } from "@/lib/column-data-table/utils";
import {
  type CatalogTags,
  getLevelTag,
  withLevelTag,
  withSemanticTypeTag,
} from "@/lib/sensitive-data/catalogTags";
import type { Database } from "@/types/proto-es/v1/database_service_pb";
import type { CatalogTagSetting_SemanticType } from "@/types/proto-es/v1/setting_service_pb";
import { LevelTagSelect } from "./CatalogTagControls";

const DEFAULT_SEMANTIC_TYPE_ID = "bb.sensitive";

interface MarkSensitiveDataSheetProps {
  database: Database;
  open: boolean;
  semanticTypeList: CatalogTagSetting_SemanticType[];
  onOpenChange: (open: boolean) => void;
}

export function MarkSensitiveDataSheet({
  database,
  open,
  semanticTypeList,
  onOpenChange,
}: MarkSensitiveDataSheetProps) {
  const [saving, setSaving] = useState(false);
  // Counts opens so each one mounts a fresh form, while closing keeps the
  // current one on screen through the close animation.
  const openCountRef = useRef(0);
  const wasOpenRef = useRef(false);
  if (open && !wasOpenRef.current) {
    openCountRef.current += 1;
  }
  wasOpenRef.current = open;

  return (
    <Sheet
      open={open}
      onOpenChange={(next) => {
        if (!next && saving) {
          return;
        }
        onOpenChange(next);
      }}
    >
      <SheetContent width="standard">
        <MarkSensitiveDataForm
          key={`${database.name}:${openCountRef.current}`}
          database={database}
          open={open}
          saving={saving}
          semanticTypeList={semanticTypeList}
          onSavingChange={setSaving}
          onClose={() => onOpenChange(false)}
        />
      </SheetContent>
    </Sheet>
  );
}

function MarkSensitiveDataForm({
  database,
  open,
  saving,
  semanticTypeList,
  onSavingChange,
  onClose,
}: {
  database: Database;
  open: boolean;
  saving: boolean;
  semanticTypeList: CatalogTagSetting_SemanticType[];
  onSavingChange: (saving: boolean) => void;
  onClose: () => void;
}) {
  const { t } = useTranslation();
  const metadata = useAppDatabaseMetadata(database.name, { autoFetch: open });
  const [schemaIndex, setSchemaIndex] = useState("0");
  const [tableIndex, setTableIndex] = useState("");
  const [columnNames, setColumnNames] = useState<string[]>([]);
  const [semanticTypeId, setSemanticTypeId] = useState(
    DEFAULT_SEMANTIC_TYPE_ID
  );
  // Only bb.level is read from these tags.
  const [levelTags, setLevelTags] = useState<CatalogTags>({});
  const level = getLevelTag(levelTags);
  const [saveError, setSaveError] = useState("");

  const selectedSchema =
    schemaIndex === "" ? undefined : metadata.schemas[Number(schemaIndex)];
  const selectedTable =
    tableIndex === "" ? undefined : selectedSchema?.tables[Number(tableIndex)];
  const missingTag = !semanticTypeId && level === 0;
  const canSave =
    !!selectedSchema &&
    !!selectedTable &&
    columnNames.length > 0 &&
    !missingTag &&
    !saving;

  const handleSave = async () => {
    if (!canSave || !selectedSchema || !selectedTable) {
      return;
    }

    onSavingChange(true);
    setSaveError("");
    try {
      await updateColumnCatalog({
        database: database.name,
        schema: selectedSchema.name,
        table: selectedTable.name,
        column: columnNames,
        columnCatalog: (current) => {
          let tags = current.tags;
          if (semanticTypeId) tags = withSemanticTypeTag(tags, semanticTypeId);
          if (level > 0) tags = withLevelTag(tags, level);
          return { tags };
        },
        notification: t("common.updated"),
      });
      onClose();
    } catch (error) {
      setSaveError(ConnectError.from(error).rawMessage);
    } finally {
      onSavingChange(false);
    }
  };

  return (
    <>
      <SheetHeader>
        <SheetTitle>
          {t("settings.sensitive-data.mark-sensitive-data")}
        </SheetTitle>
        <SheetDescription>
          {t("settings.sensitive-data.mark-sensitive-data-description")}
        </SheetDescription>
      </SheetHeader>
      <SheetBody>
        <FormFieldGroup>
          <FormField>
            <FormLabel htmlFor="mark-sensitive-data-schema">
              {t("common.schema")}
            </FormLabel>
            <Select
              value={schemaIndex}
              onValueChange={(value) => {
                setSchemaIndex(value ?? "");
                setTableIndex("");
                setColumnNames([]);
              }}
            >
              <SelectTrigger id="mark-sensitive-data-schema" className="w-full">
                <SelectValue>
                  {selectedSchema
                    ? selectedSchema.name || t("database.schema.unspecified")
                    : t("common.select")}
                </SelectValue>
              </SelectTrigger>
              <SelectContent>
                {metadata.schemas.map((schema, index) => (
                  <SelectItem
                    key={`${schema.name}-${index}`}
                    value={`${index}`}
                  >
                    {schema.name || t("database.schema.unspecified")}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </FormField>

          <FormField>
            <FormLabel htmlFor="mark-sensitive-data-table">
              {t("common.table")}
            </FormLabel>
            <Select
              value={tableIndex}
              disabled={!selectedSchema}
              onValueChange={(value) => {
                setTableIndex(value ?? "");
                setColumnNames([]);
              }}
            >
              <SelectTrigger id="mark-sensitive-data-table" className="w-full">
                <SelectValue>
                  {selectedTable?.name || t("common.select")}
                </SelectValue>
              </SelectTrigger>
              <SelectContent>
                {selectedSchema?.tables.map((table, index) => (
                  <SelectItem key={`${table.name}-${index}`} value={`${index}`}>
                    {table.name}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </FormField>

          <FormField>
            <FormLabel
              id="mark-sensitive-data-column-label"
              htmlFor="mark-sensitive-data-column"
            >
              {t("settings.sensitive-data.columns-to-mask")}
            </FormLabel>
            <Select
              multiple
              value={columnNames}
              disabled={!selectedTable}
              onValueChange={setColumnNames}
            >
              <SelectTrigger
                id="mark-sensitive-data-column"
                aria-labelledby="mark-sensitive-data-column-label"
                className="w-full"
              >
                <SelectValue placeholder={t("common.select")} />
              </SelectTrigger>
              <SelectContent>
                {selectedTable?.columns.map((column) => (
                  <SelectItem key={column.name} value={column.name}>
                    {column.name}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </FormField>

          <FormField
            title={
              <FormLabel htmlFor="mark-sensitive-data-semantic-type">
                {t(
                  "settings.sensitive-data.semantic-types.table.semantic-type"
                )}
              </FormLabel>
            }
            description={t("settings.sensitive-data.semantic-type-description")}
          >
            <SemanticTypeSelect
              value={semanticTypeId}
              onValueChange={setSemanticTypeId}
              id="mark-sensitive-data-semantic-type"
              aria-label={t(
                "settings.sensitive-data.semantic-types.table.semantic-type"
              )}
              emptyLabel={t("database.catalog-tags.none")}
              className="w-full"
              semanticTypeList={semanticTypeList}
            />
          </FormField>

          <FormField
            title={
              <FormLabel htmlFor="mark-sensitive-data-level">
                {t("database.catalog-tags.level")}
              </FormLabel>
            }
            description={t("database.catalog-tags.level-description")}
          >
            <LevelTagSelect
              id="mark-sensitive-data-level"
              size="md"
              tags={levelTags}
              className="max-w-none"
              onChange={setLevelTags}
            />
            {missingTag && (
              <FormError>
                {t("settings.sensitive-data.semantic-type-or-level-required")}
              </FormError>
            )}
          </FormField>
          {saveError && <Alert variant="error">{saveError}</Alert>}
        </FormFieldGroup>
      </SheetBody>
      <SheetFooter>
        <Button
          type="button"
          appearance="outline"
          disabled={saving}
          onClick={onClose}
        >
          {t("common.cancel")}
        </Button>
        <Button type="button" disabled={!canSave} onClick={handleSave}>
          {saving && <Loader2 className="size-4 animate-spin" />}
          {t("settings.sensitive-data.apply-masking")}
        </Button>
      </SheetFooter>
    </>
  );
}
