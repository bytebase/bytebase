package migrator

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/google/uuid"
	"github.com/lib/pq"
	"github.com/pkg/errors"
	"google.golang.org/genproto/googleapis/type/expr"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"

	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/component/masker"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
)

// migrate3_25_4 moves each workspace from Data Masking v0 to v1: semantic types
// and data classifications become CATALOG_TAGS, masking rules map conditions
// to algorithms, and database catalogs store tags.
//
// Each workspace migrates in one transaction that ends by writing its
// CATALOG_TAGS row, and a workspace that already has the row is skipped, so a
// failed run resumes where it stopped.
func migrate3_25_4(ctx context.Context, conn *sql.Conn) error {
	workspaces, err := listMigration3_25_4Workspaces(ctx, conn)
	if err != nil {
		return err
	}
	for _, workspace := range workspaces {
		if err := migrate3_25_4Workspace(ctx, conn, workspace); err != nil {
			return errors.Wrapf(err, "failed to migrate data masking of workspace %q", workspace)
		}
	}
	return nil
}

func listMigration3_25_4Workspaces(ctx context.Context, conn *sql.Conn) ([]string, error) {
	rows, err := conn.QueryContext(ctx, `SELECT resource_id FROM workspace ORDER BY resource_id`)
	if err != nil {
		return nil, errors.Wrap(err, "failed to list workspaces")
	}
	defer rows.Close()
	var workspaces []string
	for rows.Next() {
		var workspace string
		if err := rows.Scan(&workspace); err != nil {
			return nil, errors.Wrap(err, "failed to scan workspace")
		}
		workspaces = append(workspaces, workspace)
	}
	return workspaces, errors.Wrap(rows.Err(), "failed to iterate workspaces")
}

var migration3_25_4BatchSize = 500

const (
	legacyDefaultSemanticTypeID        = "bb.default"
	legacyDefaultPartialSemanticTypeID = "bb.default-partial"
	defaultPartialSemanticTypeID       = "custom.default-partial"
	classificationTagKey               = "classification"
)

var legacyClassificationLevelPattern = regexp.MustCompile(`\bresource\.classification_level\b`)

type legacySemanticTypeSetting struct {
	Types []struct {
		ID          string          `json:"id"`
		Title       string          `json:"title"`
		Description string          `json:"description"`
		Icon        string          `json:"icon"`
		Algorithm   json.RawMessage `json:"algorithm"`
	} `json:"types"`
}

type legacyDataClassificationSetting struct {
	Configs []*legacyClassificationConfig `json:"configs"`
}

type legacyClassificationConfig struct {
	ID     string `json:"id"`
	Levels []struct {
		Title string `json:"title"`
		Level int32  `json:"level"`
	} `json:"levels"`
	Classification map[string]legacyClassification `json:"classification"`
}

type legacyClassification struct {
	Title string `json:"title"`
	Level *int32 `json:"level"`
}

type legacyMaskingRulePolicy struct {
	Rules []struct {
		ID           string          `json:"id"`
		Condition    json.RawMessage `json:"condition"`
		SemanticType string          `json:"semanticType"`
		Algorithm    json.RawMessage `json:"algorithm"`
	} `json:"rules"`
}

type maskingRuleRow struct {
	resourceType string
	resource     string
	policy       legacyMaskingRulePolicy
}

// migratedSemanticType is a v0 custom semantic type with its v1 algorithm,
// Reveal when v0 masked nothing with it.
type migratedSemanticType struct {
	id        string
	title     string
	algorithm *storepb.MaskingAlgorithm
}

// classificationTag is what a v0 classification entry becomes on a catalog.
type classificationTag struct {
	value string
	level int32
}

type migration3_25_4State struct {
	customTypes []*storepb.CatalogTagSetting_SemanticType
	// semanticTypeIDs maps each v0 semantic type ID that masking knew to its
	// v1 ID. A catalog reference to any other ID is dropped.
	semanticTypeIDs map[string]string
	// algorithms holds the v1 algorithm of each v0 custom semantic type.
	algorithms map[string]*storepb.MaskingAlgorithm
	types      []migratedSemanticType

	// classifications maps a v0 data classification config ID and entry ID to
	// its tags. Only configs bound by a project are present.
	classifications map[string]map[string]classificationTag
	levels          []*storepb.CatalogTagSetting_Level
	allowedValues   []string

	usesDefaultPartial bool
}

func migrate3_25_4Workspace(ctx context.Context, conn *sql.Conn, workspace string) error {
	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		return errors.Wrap(err, "failed to begin transaction")
	}
	defer tx.Rollback()

	var migrated bool
	if err := tx.QueryRowContext(ctx,
		`SELECT EXISTS (SELECT 1 FROM setting WHERE workspace = $1 AND name = 'CATALOG_TAGS')`,
		workspace,
	).Scan(&migrated); err != nil {
		return errors.Wrap(err, "failed to check CATALOG_TAGS")
	}
	if migrated {
		return nil
	}

	var semanticTypes legacySemanticTypeSetting
	if err := readLegacySetting(ctx, tx, workspace, "SEMANTIC_TYPES", &semanticTypes); err != nil {
		return err
	}
	var dataClassification legacyDataClassificationSetting
	if err := readLegacySetting(ctx, tx, workspace, "DATA_CLASSIFICATION", &dataClassification); err != nil {
		return err
	}
	projectConfigs, err := listProjectClassificationConfigs(ctx, tx, workspace)
	if err != nil {
		return err
	}

	state := &migration3_25_4State{}
	state.addSemanticTypes(semanticTypes)
	state.addClassifications(dataClassification, projectConfigs)

	maskingRules, err := listLegacyMaskingRules(ctx, tx, workspace)
	if err != nil {
		return err
	}
	for _, row := range maskingRules {
		for _, rule := range row.policy.Rules {
			if rule.SemanticType == legacyDefaultPartialSemanticTypeID {
				state.usesDefaultPartial = true
			}
		}
	}

	if err := migrateDatabaseCatalogs(ctx, tx, workspace, projectConfigs, state); err != nil {
		return err
	}

	if err := migrateMaskingRules(ctx, tx, workspace, maskingRules, state); err != nil {
		return err
	}
	if err := migrateMaskingExemptions(ctx, tx, workspace); err != nil {
		return err
	}

	if _, err := tx.ExecContext(ctx,
		`UPDATE project SET setting = setting - 'dataClassificationConfigId'
		WHERE workspace = $1 AND setting ? 'dataClassificationConfigId'`,
		workspace,
	); err != nil {
		return errors.Wrap(err, "failed to remove project data classification configs")
	}

	catalogTags, err := protojson.Marshal(state.catalogTagSetting())
	if err != nil {
		return errors.Wrap(err, "failed to marshal CATALOG_TAGS")
	}
	if _, err := tx.ExecContext(ctx,
		`DELETE FROM setting WHERE workspace = $1 AND name IN ('SEMANTIC_TYPES', 'DATA_CLASSIFICATION')`,
		workspace,
	); err != nil {
		return errors.Wrap(err, "failed to delete legacy settings")
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO setting (workspace, name, value) VALUES ($1, 'CATALOG_TAGS', $2)`,
		workspace, string(catalogTags),
	); err != nil {
		return errors.Wrap(err, "failed to write CATALOG_TAGS")
	}

	return errors.Wrap(tx.Commit(), "failed to commit")
}

func readLegacySetting(ctx context.Context, tx *sql.Tx, workspace, name string, value any) error {
	var raw []byte
	if err := tx.QueryRowContext(ctx,
		`SELECT value FROM setting WHERE workspace = $1 AND name = $2`,
		workspace, name,
	).Scan(&raw); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		return errors.Wrapf(err, "failed to read setting %s", name)
	}
	return errors.Wrapf(json.Unmarshal(raw, value), "failed to decode setting %s", name)
}

// listProjectClassificationConfigs returns each project's bound data
// classification config ID.
func listProjectClassificationConfigs(ctx context.Context, tx *sql.Tx, workspace string) (map[string]string, error) {
	rows, err := tx.QueryContext(ctx, `
		SELECT resource_id, setting->>'dataClassificationConfigId'
		FROM project
		WHERE workspace = $1 AND COALESCE(setting->>'dataClassificationConfigId', '') != ''`,
		workspace,
	)
	if err != nil {
		return nil, errors.Wrap(err, "failed to list project data classification configs")
	}
	defer rows.Close()
	configs := make(map[string]string)
	for rows.Next() {
		var project, configID string
		if err := rows.Scan(&project, &configID); err != nil {
			return nil, errors.Wrap(err, "failed to scan project")
		}
		configs[project] = configID
	}
	return configs, errors.Wrap(rows.Err(), "failed to iterate projects")
}

func (s *migration3_25_4State) addSemanticTypes(setting legacySemanticTypeSetting) {
	s.semanticTypeIDs = map[string]string{
		legacyDefaultSemanticTypeID:        masker.SensitiveSemanticTypeID,
		legacyDefaultPartialSemanticTypeID: defaultPartialSemanticTypeID,
	}
	s.algorithms = make(map[string]*storepb.MaskingAlgorithm)
	for _, semanticType := range setting.Types {
		// v0 masked the built-in IDs by ID and ignored a stored entry with one.
		if semanticType.ID == legacyDefaultSemanticTypeID || semanticType.ID == legacyDefaultPartialSemanticTypeID {
			continue
		}
		if _, ok := s.algorithms[semanticType.ID]; ok {
			continue
		}
		id := migratedSemanticTypeID(semanticType.ID)
		s.semanticTypeIDs[semanticType.ID] = id
		algorithm := migrateLegacyAlgorithm(semanticType.Algorithm)
		s.algorithms[semanticType.ID] = algorithm
		if !masker.IsBuiltinSemanticTypeID(id) {
			s.customTypes = append(s.customTypes, &storepb.CatalogTagSetting_SemanticType{
				Id:          id,
				Title:       semanticType.Title,
				Description: semanticType.Description,
				Icon:        semanticType.Icon,
			})
		}
		title := semanticType.Title
		if title == "" {
			title = id
		}
		s.types = append(s.types, migratedSemanticType{id: id, title: title, algorithm: algorithm})
	}
}

// migratedSemanticTypeID keeps a custom ID unless it is in the "bb." namespace
// that v1 reserves for built-in types without defining it as one.
func migratedSemanticTypeID(id string) string {
	if !masker.IsBuiltinSemanticTypeID(id) {
		return id
	}
	for _, builtin := range masker.BuiltinSemanticTypes() {
		if builtin.GetId() == id {
			return id
		}
	}
	return "custom." + strings.TrimPrefix(id, masker.BuiltinTagPrefix)
}

// migrateLegacyAlgorithm converts a v0 semantic type algorithm. One that masked
// nothing in v0 becomes Reveal; one that v1 rejects becomes a full mask so
// no data v0 masked is exposed.
func migrateLegacyAlgorithm(raw json.RawMessage) *storepb.MaskingAlgorithm {
	if len(bytes.TrimSpace(raw)) == 0 || bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		return masker.RevealAlgorithm()
	}
	algorithm, err := decodeLegacyAlgorithm(raw)
	if err != nil {
		return masker.FullMaskAlgorithm()
	}
	switch m := algorithm.GetMask().(type) {
	case nil, *storepb.MaskingAlgorithm_DefaultPartialMask_, *storepb.MaskingAlgorithm_Reveal_:
		// v0 algorithms had no DefaultPartialMask or Reveal arm.
		return masker.RevealAlgorithm()
	case *storepb.MaskingAlgorithm_RangeMask_:
		if len(m.RangeMask.GetSlices()) == 0 {
			return masker.RevealAlgorithm()
		}
	default:
	}
	if err := masker.ValidateAlgorithm(algorithm); err != nil {
		return masker.FullMaskAlgorithm()
	}
	return algorithm
}

// decodeLegacyAlgorithm decodes a stored algorithm. v1 dropped the MD5 mask, and
// the store's unmarshaler discards unknown keys, so a v0 "md5Mask" would decode
// as no algorithm and unmask its columns; it becomes a SHA-256 mask with the
// same salt instead.
func decodeLegacyAlgorithm(raw json.RawMessage) (*storepb.MaskingAlgorithm, error) {
	var arms map[string]json.RawMessage
	if err := json.Unmarshal(raw, &arms); err != nil {
		return nil, err
	}
	for _, key := range []string{"md5Mask", "md5_mask"} {
		md5Raw, ok := arms[key]
		if !ok {
			continue
		}
		var md5 struct {
			Salt string `json:"salt"`
		}
		if len(bytes.TrimSpace(md5Raw)) > 0 && !bytes.Equal(bytes.TrimSpace(md5Raw), []byte("null")) {
			if err := json.Unmarshal(md5Raw, &md5); err != nil {
				return nil, err
			}
		}
		return &storepb.MaskingAlgorithm{Mask: &storepb.MaskingAlgorithm_Sha256Mask{
			Sha256Mask: &storepb.MaskingAlgorithm_SHA256Mask{Salt: md5.Salt},
		}}, nil
	}
	algorithm := &storepb.MaskingAlgorithm{}
	if err := common.ProtojsonUnmarshaler.Unmarshal(raw, algorithm); err != nil {
		return nil, err
	}
	return algorithm, nil
}

func (s *migration3_25_4State) addClassifications(setting legacyDataClassificationSetting, projectConfigs map[string]string) {
	boundConfigIDs := make(map[string]bool)
	for _, configID := range projectConfigs {
		boundConfigIDs[configID] = true
	}

	levelTitles := make(map[int32]string)
	var maxLevel int32
	for _, config := range setting.Configs {
		for _, level := range config.Levels {
			if level.Level <= 0 {
				continue
			}
			if _, ok := levelTitles[level.Level]; !ok {
				levelTitles[level.Level] = level.Title
			}
			maxLevel = max(maxLevel, level.Level)
		}
	}

	type entry struct {
		configID, id, title, parentTitle string
		level                            int32
	}
	var entries []entry
	parentTitles := make(map[string]map[string]bool)
	seenConfigs := make(map[string]bool)
	for _, config := range setting.Configs {
		if !boundConfigIDs[config.ID] || seenConfigs[config.ID] {
			continue
		}
		seenConfigs[config.ID] = true
		ids := make([]string, 0, len(config.Classification))
		for id := range config.Classification {
			ids = append(ids, id)
		}
		slices.SortFunc(ids, compareClassificationIDs)
		for _, id := range ids {
			classification := config.Classification[id]
			e := entry{configID: config.ID, id: id, title: classification.Title}
			if classification.Level != nil && *classification.Level > 0 {
				e.level = *classification.Level
				maxLevel = max(maxLevel, e.level)
			}
			if i := strings.LastIndex(id, "-"); i >= 0 {
				e.parentTitle = config.Classification[id[:i]].Title
			}
			entries = append(entries, e)
			if parentTitles[e.title] == nil {
				parentTitles[e.title] = make(map[string]bool)
			}
			parentTitles[e.title][e.parentTitle] = true
		}
	}

	s.classifications = make(map[string]map[string]classificationTag)
	seenValues := make(map[string]bool)
	for _, e := range entries {
		value := e.title
		if value != "" && e.parentTitle != "" && len(parentTitles[e.title]) > 1 {
			value = e.parentTitle + " / " + e.title
		}
		if s.classifications[e.configID] == nil {
			s.classifications[e.configID] = make(map[string]classificationTag)
		}
		s.classifications[e.configID][e.id] = classificationTag{value: value, level: e.level}
		if value != "" && !seenValues[value] {
			seenValues[value] = true
			s.allowedValues = append(s.allowedValues, value)
		}
	}

	if maxLevel == 0 {
		s.levels = masker.DefaultLevels()
		return
	}
	for level := int32(1); level <= maxLevel; level++ {
		title := levelTitles[level]
		if title == "" {
			title = fmt.Sprintf("Level %d", level)
		}
		s.levels = append(s.levels, &storepb.CatalogTagSetting_Level{Level: level, Title: title})
	}
}

// compareClassificationIDs orders IDs such as "1-10" after "1-2".
func compareClassificationIDs(a, b string) int {
	as, bs := strings.Split(a, "-"), strings.Split(b, "-")
	for i := 0; i < len(as) && i < len(bs); i++ {
		an, aErr := strconv.Atoi(as[i])
		bn, bErr := strconv.Atoi(bs[i])
		if aErr == nil && bErr == nil {
			if an != bn {
				return an - bn
			}
			continue
		}
		if c := strings.Compare(as[i], bs[i]); c != 0 {
			return c
		}
	}
	return len(as) - len(bs)
}

func (s *migration3_25_4State) catalogTagSetting() *storepb.CatalogTagSetting {
	setting := &storepb.CatalogTagSetting{
		SemanticTypes: s.customTypes,
		Levels:        s.levels,
	}
	if s.usesDefaultPartial && !slices.ContainsFunc(s.customTypes, func(t *storepb.CatalogTagSetting_SemanticType) bool {
		return t.GetId() == defaultPartialSemanticTypeID
	}) {
		setting.SemanticTypes = append(setting.SemanticTypes, &storepb.CatalogTagSetting_SemanticType{
			Id:    defaultPartialSemanticTypeID,
			Title: "Default Partial",
		})
	}
	if len(s.allowedValues) > 0 {
		setting.CustomTags = []*storepb.CatalogTagSetting_CustomTag{{
			Key:           classificationTagKey,
			Title:         "Classification",
			AllowedValues: s.allowedValues,
		}}
	}
	return setting
}

func migrateDatabaseCatalogs(ctx context.Context, tx *sql.Tx, workspace string, projectConfigs map[string]string, state *migration3_25_4State) error {
	afterInstance, afterDatabase := "", ""
	for {
		var instances, databases, configs []string
		scanned := 0
		if err := func() error {
			rows, err := tx.QueryContext(ctx, `
				SELECT db_schema.instance, db_schema.db_name, db_schema.config, db.project
				FROM db_schema
				JOIN db ON db.instance = db_schema.instance AND db.name = db_schema.db_name
				JOIN instance ON instance.resource_id = db_schema.instance
				WHERE instance.workspace = $1
				  AND (db_schema.instance, db_schema.db_name) > ($2, $3)
				  AND (db_schema.config::text LIKE '%"semanticType"%' OR db_schema.config::text LIKE '%"classification"%')
				ORDER BY db_schema.instance, db_schema.db_name
				LIMIT $4`,
				workspace, afterInstance, afterDatabase, migration3_25_4BatchSize,
			)
			if err != nil {
				return errors.Wrap(err, "failed to list database catalogs")
			}
			defer rows.Close()
			for rows.Next() {
				var instance, database, project string
				var raw []byte
				if err := rows.Scan(&instance, &database, &raw, &project); err != nil {
					return errors.Wrap(err, "failed to scan database catalog")
				}
				scanned++
				afterInstance, afterDatabase = instance, database
				config, changed, err := state.migrateDatabaseConfig(raw, state.classifications[projectConfigs[project]])
				if err != nil {
					return errors.Wrapf(err, "failed to migrate catalog of database %s/%s", instance, database)
				}
				if changed {
					instances = append(instances, instance)
					databases = append(databases, database)
					configs = append(configs, config)
				}
			}
			return errors.Wrap(rows.Err(), "failed to iterate database catalogs")
		}(); err != nil {
			return err
		}
		if len(instances) > 0 {
			if _, err := tx.ExecContext(ctx, `
				UPDATE db_schema
				SET config = u.config::jsonb
				FROM unnest($1::text[], $2::text[], $3::text[]) AS u(instance, db_name, config)
				WHERE db_schema.instance = u.instance AND db_schema.db_name = u.db_name`,
				pq.Array(instances), pq.Array(databases), pq.Array(configs),
			); err != nil {
				return errors.Wrap(err, "failed to update database catalogs")
			}
		}
		if scanned < migration3_25_4BatchSize {
			return nil
		}
	}
}

// migrateDatabaseConfig rewrites a DatabaseConfig's v0 semantic types and
// classifications into tags. classifications is nil when the database's
// project binds no data classification config.
func (s *migration3_25_4State) migrateDatabaseConfig(raw []byte, classifications map[string]classificationTag) (string, bool, error) {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	var config map[string]any
	if err := decoder.Decode(&config); err != nil {
		return "", false, err
	}
	changed := false
	for _, schema := range jsonObjects(config["schemas"]) {
		for _, table := range jsonObjects(schema["tables"]) {
			if s.migrateCatalogObject(table, classifications) {
				changed = true
			}
			for _, column := range jsonObjects(table["columns"]) {
				if s.migrateCatalogObject(column, classifications) {
					changed = true
				}
			}
		}
	}
	if !changed {
		return "", false, nil
	}
	normalized, err := json.Marshal(config)
	if err != nil {
		return "", false, err
	}
	databaseConfig := &storepb.DatabaseConfig{}
	if err := common.ProtojsonUnmarshaler.Unmarshal(normalized, databaseConfig); err != nil {
		return "", false, err
	}
	out, err := protojson.Marshal(databaseConfig)
	if err != nil {
		return "", false, err
	}
	return string(out), true, nil
}

// migrateCatalogObject migrates a TableCatalog or ColumnCatalog in place.
func (s *migration3_25_4State) migrateCatalogObject(object map[string]any, classifications map[string]classificationTag) bool {
	changed := false
	setTag := func(key string, value map[string]any) {
		tags, ok := object["tags"].(map[string]any)
		if !ok {
			tags = make(map[string]any)
			object["tags"] = tags
		}
		tags[key] = value
	}
	if value, ok := object["semanticType"]; ok {
		delete(object, "semanticType")
		changed = true
		if id := s.migrateSemanticTypeReference(value); id != "" {
			setTag(masker.SemanticTypeTagKey, map[string]any{"stringValue": id})
		}
	}
	if value, ok := object["classification"]; ok {
		delete(object, "classification")
		changed = true
		id, isString := value.(string)
		if classification, ok := classifications[id]; ok && isString && id != "" {
			if classification.value != "" {
				setTag(classificationTagKey, map[string]any{"stringValue": classification.value})
			}
			if classification.level > 0 {
				setTag(masker.LevelTagKey, map[string]any{"intValue": classification.level})
			}
		}
	}
	if objectSchema, ok := object["objectSchema"].(map[string]any); ok {
		if s.migrateObjectSchema(objectSchema) {
			changed = true
		}
	}
	return changed
}

func (s *migration3_25_4State) migrateObjectSchema(objectSchema map[string]any) bool {
	changed := false
	if value, ok := objectSchema["semanticType"]; ok {
		original, isString := value.(string)
		id := s.migrateSemanticTypeReference(value)
		if id == "" {
			delete(objectSchema, "semanticType")
		} else {
			objectSchema["semanticType"] = id
		}
		if !isString || id != original || id == "" {
			changed = true
		}
	}
	if structKind, ok := objectSchema["structKind"].(map[string]any); ok {
		if properties, ok := structKind["properties"].(map[string]any); ok {
			for _, property := range properties {
				if property, ok := property.(map[string]any); ok && s.migrateObjectSchema(property) {
					changed = true
				}
			}
		}
	}
	if arrayKind, ok := objectSchema["arrayKind"].(map[string]any); ok {
		if kind, ok := arrayKind["kind"].(map[string]any); ok && s.migrateObjectSchema(kind) {
			changed = true
		}
	}
	return changed
}

// migrateSemanticTypeReference returns the v1 ID for a catalog's v0 semantic
// type, or "" when v0 masking did not know the ID.
func (s *migration3_25_4State) migrateSemanticTypeReference(value any) string {
	id, ok := value.(string)
	if !ok || id == "" {
		return ""
	}
	migrated := s.semanticTypeIDs[id]
	if migrated == defaultPartialSemanticTypeID && id == legacyDefaultPartialSemanticTypeID {
		s.usesDefaultPartial = true
	}
	return migrated
}

func jsonObjects(value any) []map[string]any {
	array, ok := value.([]any)
	if !ok {
		return nil
	}
	objects := make([]map[string]any, 0, len(array))
	for _, item := range array {
		if object, ok := item.(map[string]any); ok {
			objects = append(objects, object)
		}
	}
	return objects
}

func listLegacyMaskingRules(ctx context.Context, tx *sql.Tx, workspace string) ([]*maskingRuleRow, error) {
	rows, err := tx.QueryContext(ctx, `
		SELECT resource_type, resource, payload
		FROM policy
		WHERE workspace = $1 AND type = 'MASKING_RULE'
		ORDER BY resource_type, resource
		FOR UPDATE`,
		workspace,
	)
	if err != nil {
		return nil, errors.Wrap(err, "failed to list masking rule policies")
	}
	defer rows.Close()
	var policies []*maskingRuleRow
	for rows.Next() {
		row := &maskingRuleRow{}
		var payload []byte
		if err := rows.Scan(&row.resourceType, &row.resource, &payload); err != nil {
			return nil, errors.Wrap(err, "failed to scan masking rule policy")
		}
		if err := json.Unmarshal(payload, &row.policy); err != nil {
			return nil, errors.Wrapf(err, "failed to decode masking rule policy of %s", row.resource)
		}
		policies = append(policies, row)
	}
	return policies, errors.Wrap(rows.Err(), "failed to iterate masking rule policies")
}

func migrateMaskingRules(ctx context.Context, tx *sql.Tx, workspace string, rows []*maskingRuleRow, state *migration3_25_4State) error {
	workspaceResource := common.FormatWorkspace(workspace)
	hasWorkspacePolicy := slices.ContainsFunc(rows, func(row *maskingRuleRow) bool {
		return row.resourceType == "WORKSPACE" && row.resource == workspaceResource
	})
	if !hasWorkspacePolicy {
		rows = append(rows, &maskingRuleRow{resourceType: "WORKSPACE", resource: workspaceResource})
	}
	for _, row := range rows {
		policy, err := state.migrateMaskingRulePolicy(row.policy)
		if err != nil {
			return errors.Wrapf(err, "failed to migrate masking rule policy of %s", row.resource)
		}
		payload, err := protojson.Marshal(policy)
		if err != nil {
			return errors.Wrap(err, "failed to marshal masking rule policy")
		}
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO policy (workspace, resource_type, resource, type, payload, inherit_from_parent, enforce)
			VALUES ($1, $2, $3, 'MASKING_RULE', $4, FALSE, TRUE)
			ON CONFLICT (workspace, resource_type, resource, type)
			DO UPDATE SET payload = EXCLUDED.payload, enforce = TRUE`,
			workspace, row.resourceType, row.resource, string(payload),
		); err != nil {
			return errors.Wrapf(err, "failed to write masking rule policy of %s", row.resource)
		}
	}
	return nil
}

func (s *migration3_25_4State) migrateMaskingRulePolicy(legacy legacyMaskingRulePolicy) (*storepb.MaskingRulePolicy, error) {
	policy := &storepb.MaskingRulePolicy{}
	for _, legacyRule := range legacy.Rules {
		condition := &expr.Expr{}
		if len(legacyRule.Condition) > 0 {
			if err := common.ProtojsonUnmarshaler.Unmarshal(legacyRule.Condition, condition); err != nil {
				return nil, errors.Wrapf(err, "failed to decode condition of rule %q", legacyRule.ID)
			}
		}
		condition.Expression = migrateClassificationLevel(condition.Expression)
		id := legacyRule.ID
		if id == "" {
			id = uuid.NewString()
		}

		if len(legacyRule.Algorithm) > 0 {
			algorithm, err := decodeLegacyAlgorithm(legacyRule.Algorithm)
			if err != nil {
				return nil, errors.Wrapf(err, "failed to decode algorithm of rule %q", legacyRule.ID)
			}
			if algorithm.GetMask() != nil {
				policy.Rules = append(policy.Rules, &storepb.MaskingRulePolicy_MaskingRule{Id: id, Condition: condition, Algorithm: algorithm})
				continue
			}
		}

		switch legacyRule.SemanticType {
		case "":
			// v0 fell through to the column's own semantic type and skipped
			// every later rule, so the rule expands to the catalog's masks and
			// leaves anything else unmasked.
			// The trailing guard already leaves types that mask nothing unmasked.
			for _, rule := range s.catalogMaskingRules(false /* withUnmaskedTypes */) {
				rule.Condition.Expression = andExpression(condition.Expression, rule.Condition.Expression)
				rule.Condition.Title = joinTitle(condition.Title, rule.Condition.Title)
				policy.Rules = append(policy.Rules, rule)
			}
			guard := proto.CloneOf(condition)
			if guard.Expression == "" {
				guard.Expression = "true"
			}
			policy.Rules = append(policy.Rules, &storepb.MaskingRulePolicy_MaskingRule{
				Id:        uuid.NewString(),
				Condition: guard,
				Algorithm: masker.RevealAlgorithm(),
			})
		default:
			policy.Rules = append(policy.Rules, &storepb.MaskingRulePolicy_MaskingRule{
				Id:        id,
				Condition: condition,
				Algorithm: s.ruleAlgorithm(legacyRule.SemanticType),
			})
		}
	}
	policy.Rules = append(policy.Rules, s.catalogMaskingRules(true /* withUnmaskedTypes */)...)
	policy.Rules = append(policy.Rules, masker.DefaultMaskingRules()...)
	for _, rule := range policy.Rules {
		if err := masker.ValidateAlgorithm(rule.Algorithm); err != nil {
			rule.Algorithm = masker.FullMaskAlgorithm()
		}
	}
	return policy, nil
}

// ruleAlgorithm returns the algorithm of a v0 rule's semantic type. A deleted
// type masked nothing.
func (s *migration3_25_4State) ruleAlgorithm(semanticTypeID string) *storepb.MaskingAlgorithm {
	switch semanticTypeID {
	case legacyDefaultSemanticTypeID:
		return masker.FullMaskAlgorithm()
	case legacyDefaultPartialSemanticTypeID:
		return defaultPartialMaskAlgorithm()
	default:
		if algorithm, ok := s.algorithms[semanticTypeID]; ok {
			return proto.CloneOf(algorithm)
		}
		return masker.RevealAlgorithm()
	}
}

// catalogMaskingRules returns fresh rules that mask each migrated catalog
// semantic type as v0 did. withUnmaskedTypes adds a Reveal rule for each
// type that masked nothing, so later rules such as the catch-all skip it.
func (s *migration3_25_4State) catalogMaskingRules(withUnmaskedTypes bool) []*storepb.MaskingRulePolicy_MaskingRule {
	semanticTypeCondition := func(id string) string {
		return fmt.Sprintf("%s == %q", "resource.tags."+masker.SemanticTypeTagKey, id)
	}
	var rules []*storepb.MaskingRulePolicy_MaskingRule
	for _, semanticType := range s.types {
		if !withUnmaskedTypes && semanticType.algorithm.GetReveal() != nil {
			continue
		}
		rules = append(rules, masker.NewMaskingRule(semanticType.title, semanticTypeCondition(semanticType.id), proto.CloneOf(semanticType.algorithm)))
	}
	rules = append(rules, masker.NewMaskingRule("Sensitive", semanticTypeCondition(masker.SensitiveSemanticTypeID), masker.FullMaskAlgorithm()))
	if s.usesDefaultPartial {
		rules = append(rules, masker.NewMaskingRule("Default Partial", semanticTypeCondition(defaultPartialSemanticTypeID), defaultPartialMaskAlgorithm()))
	}
	return rules
}

func defaultPartialMaskAlgorithm() *storepb.MaskingAlgorithm {
	return &storepb.MaskingAlgorithm{Mask: &storepb.MaskingAlgorithm_DefaultPartialMask_{DefaultPartialMask: &storepb.MaskingAlgorithm_DefaultPartialMask{}}}
}

func andExpression(condition, tagCondition string) string {
	if strings.TrimSpace(condition) == "" {
		return tagCondition
	}
	return "(" + condition + ") && " + tagCondition
}

func joinTitle(ruleTitle, typeTitle string) string {
	if ruleTitle == "" {
		return typeTitle
	}
	return ruleTitle + " / " + typeTitle
}

func migrateClassificationLevel(expression string) string {
	return legacyClassificationLevelPattern.ReplaceAllString(expression, "resource.tags.bb.level")
}

func migrateMaskingExemptions(ctx context.Context, tx *sql.Tx, workspace string) error {
	exemptionRows, err := listMigration3_25_4Exemptions(ctx, tx, workspace)
	if err != nil {
		return err
	}
	for _, row := range exemptionRows {
		policy := &storepb.MaskingExemptionPolicy{}
		if err := common.ProtojsonUnmarshaler.Unmarshal(row.payload, policy); err != nil {
			return errors.Wrapf(err, "failed to decode masking exemption policy of %s", row.resource)
		}
		changed := false
		for _, exemption := range policy.GetExemptions() {
			if exemption.GetCondition() == nil {
				continue
			}
			if expression := migrateClassificationLevel(exemption.Condition.Expression); expression != exemption.Condition.Expression {
				exemption.Condition.Expression = expression
				changed = true
			}
		}
		if !changed {
			continue
		}
		payload, err := protojson.Marshal(policy)
		if err != nil {
			return errors.Wrap(err, "failed to marshal masking exemption policy")
		}
		if _, err := tx.ExecContext(ctx, `
			UPDATE policy SET payload = $4
			WHERE workspace = $1 AND resource_type = $2 AND resource = $3 AND type = 'MASKING_EXEMPTION'`,
			workspace, row.resourceType, row.resource, string(payload),
		); err != nil {
			return errors.Wrapf(err, "failed to update masking exemption policy of %s", row.resource)
		}
	}
	return nil
}

type maskingExemptionRow struct {
	resourceType, resource string
	payload                []byte
}

// listMigration3_25_4Exemptions lists the exemption policies whose conditions
// may use resource.classification_level.
func listMigration3_25_4Exemptions(ctx context.Context, tx *sql.Tx, workspace string) ([]maskingExemptionRow, error) {
	rows, err := tx.QueryContext(ctx, `
		SELECT resource_type, resource, payload
		FROM policy
		WHERE workspace = $1 AND type = 'MASKING_EXEMPTION' AND payload::text LIKE '%classification_level%'
		ORDER BY resource_type, resource
		FOR UPDATE`,
		workspace,
	)
	if err != nil {
		return nil, errors.Wrap(err, "failed to list masking exemption policies")
	}
	defer rows.Close()
	var exemptionRows []maskingExemptionRow
	for rows.Next() {
		var row maskingExemptionRow
		if err := rows.Scan(&row.resourceType, &row.resource, &row.payload); err != nil {
			return nil, errors.Wrap(err, "failed to scan masking exemption policy")
		}
		exemptionRows = append(exemptionRows, row)
	}
	return exemptionRows, errors.Wrap(rows.Err(), "failed to iterate masking exemption policies")
}
