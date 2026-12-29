package v1

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"connectrpc.com/connect/v2"
	"google.golang.org/genproto/googleapis/type/expr"
	"google.golang.org/protobuf/proto"

	"github.com/bytebase/bytebase/backend/api/auth"
	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/component/masker"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
)

var mcpSettingTexts = map[v1pb.Setting_SettingName]string{
	v1pb.Setting_WORKSPACE_APPROVAL:  "approval rules",
	v1pb.Setting_ENVIRONMENT:         "environments",
	v1pb.Setting_SEMANTIC_TYPES:      "semantic types",
	v1pb.Setting_DATA_CLASSIFICATION: "data classification",
	v1pb.Setting_WORKSPACE_PROFILE:   "workspace settings",
	v1pb.Setting_AI:                  "AI service",
	v1pb.Setting_APP_IM:              "chat apps",
	v1pb.Setting_EMAIL:               "mail server",
	v1pb.Setting_EXPORT:              "export settings",
}

func describeSetting(ctx context.Context, b *mcpFormBuilder, request *v1pb.UpdateSettingRequest) error {
	settingID, err := common.GetSettingName(request.GetSetting().GetName())
	if err != nil {
		return connect.NewError(connect.CodeInvalidArgument, err.Error()).WithCause(err)
	}
	name := v1pb.Setting_SettingName(v1pb.Setting_SettingName_value[settingID])
	b.title("Save", "Change the %s", mcpSettingTexts[name])
	stored, err := orMissing(fetchStored(ctx, b.settings.GetSetting, &v1pb.GetSettingRequest{Name: request.GetSetting().GetName()}))
	if err != nil {
		return err
	}
	before, ok := stored.(*v1pb.Setting)
	if !ok {
		before = &v1pb.Setting{Name: request.GetSetting().GetName()}
	}
	switch name {
	case v1pb.Setting_WORKSPACE_APPROVAL:
		b.stored = before.GetValue().GetWorkspaceApproval()
		b.approvalRules(ctx, before.GetValue().GetWorkspaceApproval().GetRules(), request.GetSetting().GetValue().GetWorkspaceApproval().GetRules())
		return nil
	case v1pb.Setting_APP_IM:
		b.stored = before
		b.chatApps(request)
		return nil
	case v1pb.Setting_ENVIRONMENT, v1pb.Setting_SEMANTIC_TYPES, v1pb.Setting_DATA_CLASSIFICATION:
		// These are replaced whole, whatever the mask names.
		b.stored = before
		return b.fields(request.GetSetting(), before, nil)
	case v1pb.Setting_EXPORT, v1pb.Setting_EMAIL:
		b.stored = onlySettingFields(before, request.GetUpdateMask().GetPaths())
		// Both keep a stored secret that the request leaves empty.
		paths := slices.DeleteFunc(slices.Clone(request.GetUpdateMask().GetPaths()), func(path string) bool {
			return path == "value.export.sharepoint.client_secret" && request.GetSetting().GetValue().GetExport().GetSharepoint().GetClientSecret() == ""
		})
		if len(paths) == 0 && len(request.GetUpdateMask().GetPaths()) > 0 {
			return nil
		}
		return b.fields(request.GetSetting(), before, paths)
	default:
		b.stored = onlySettingFields(before, request.GetUpdateMask().GetPaths())
		return b.fields(request.GetSetting(), before, request.GetUpdateMask().GetPaths())
	}
}

// approvalRules lists the rules a new list adds, changes, moves and removes, and
// settles the kinds by the requests those rules are for.
func (b *mcpFormBuilder) approvalRules(ctx context.Context, before, after []*v1pb.WorkspaceApprovalSetting_Rule) {
	kinds := mcpRequestKinds{}
	touch := func(rule *v1pb.WorkspaceApprovalSetting_Rule) {
		switch rule.GetSource() {
		case v1pb.WorkspaceApprovalSetting_Rule_REQUEST_ACCESS, v1pb.WorkspaceApprovalSetting_Rule_REQUEST_ROLE:
			kinds = kinds.and(mcpRequestKinds{all: []mcpRequestKind{manageDataPolicies}})
		case v1pb.WorkspaceApprovalSetting_Rule_SOURCE_UNSPECIFIED:
			kinds = kinds.and(mcpRequestKinds{all: []mcpRequestKind{manageChangePolicies, manageDataPolicies}})
		default:
			kinds = kinds.and(mcpRequestKinds{all: []mcpRequestKind{manageChangePolicies}})
		}
	}
	key := func(rule *v1pb.WorkspaceApprovalSetting_Rule) string {
		return rule.GetSource().String() + "\n" + rule.GetCondition().GetExpression()
	}
	stored := map[string][]*v1pb.WorkspaceApprovalSetting_Rule{}
	for _, rule := range before {
		stored[key(rule)] = append(stored[key(rule)], rule)
	}
	var kept []*v1pb.WorkspaceApprovalSetting_Rule
	for _, rule := range after {
		same := stored[key(rule)]
		if len(same) == 0 {
			touch(rule)
			b.approvalRule("Adds", rule)
			continue
		}
		old := same[0]
		stored[key(rule)] = same[1:]
		kept = append(kept, old)
		stated, storedAs := withEmptyParts(rule), withEmptyParts(old)
		if !proto.Equal(storedAs, stated) {
			touch(rule)
			was := fmt.Sprintf("was %q, %s", old.GetTemplate().GetTitle(), approversText(old))
			if !proto.Equal(storedAs.GetCondition(), stated.GetCondition()) {
				was += ", when " + mcpConditionText(old.GetCondition())
			}
			b.approvalRule("Changes", rule, was)
		}
	}
	for _, rule := range before {
		if left := stored[key(rule)]; slices.Contains(left, rule) {
			touch(rule)
			b.approvalRule("Removes", rule)
		}
	}
	// A rule is tried in order within its own source, so moving one past a rule
	// of another source changes nothing.
	for _, source := range []v1pb.WorkspaceApprovalSetting_Rule_Source{
		v1pb.WorkspaceApprovalSetting_Rule_CHANGE_DATABASE, v1pb.WorkspaceApprovalSetting_Rule_CREATE_DATABASE,
		v1pb.WorkspaceApprovalSetting_Rule_REQUEST_ROLE, v1pb.WorkspaceApprovalSetting_Rule_REQUEST_ACCESS,
		v1pb.WorkspaceApprovalSetting_Rule_SOURCE_UNSPECIFIED,
	} {
		ofSource := func(rules []*v1pb.WorkspaceApprovalSetting_Rule, only func(*v1pb.WorkspaceApprovalSetting_Rule) bool) []*v1pb.WorkspaceApprovalSetting_Rule {
			return slices.DeleteFunc(slices.Clone(rules), func(rule *v1pb.WorkspaceApprovalSetting_Rule) bool {
				return rule.GetSource() != source || !only(rule)
			})
		}
		was := ofSource(before, func(rule *v1pb.WorkspaceApprovalSetting_Rule) bool { return slices.Contains(kept, rule) })
		is := ofSource(kept, func(*v1pb.WorkspaceApprovalSetting_Rule) bool { return true })
		if slices.Equal(was, is) {
			continue
		}
		touch(is[0])
		titles := make([]string, 0, len(is))
		for _, rule := range is {
			titles = append(titles, strconv.Quote(rule.GetTemplate().GetTitle()))
		}
		b.lead("Reorders the rules for %s: %s", approvalSourceText(is[0].GetSource()), strings.Join(titles, ", "))
	}
	if len(kinds.all) == 0 {
		b.fact("The rules stay as they are.")
		// Either row is enough for a save that changes no rule.
		kinds.all = []mcpRequestKind{manageChangePolicies}
		if !mcpRowAllowed(ctx, manageChangePolicies.row) {
			kinds.all = []mcpRequestKind{manageDataPolicies}
		}
	}
	b.kinds = kinds
}

// withEmptyParts returns rule with each part it leaves out as an empty one,
// which means the same but is not proto.Equal to it.
func withEmptyParts(rule *v1pb.WorkspaceApprovalSetting_Rule) *v1pb.WorkspaceApprovalSetting_Rule {
	rule = proto.CloneOf(rule)
	if rule.Condition == nil {
		rule.Condition = &expr.Expr{}
	}
	if rule.Template == nil {
		rule.Template = &v1pb.ApprovalTemplate{}
	}
	if rule.Template.Flow == nil {
		rule.Template.Flow = &v1pb.ApprovalFlow{}
	}
	return rule
}

func approvalSourceText(source v1pb.WorkspaceApprovalSetting_Rule_Source) string {
	switch source {
	case v1pb.WorkspaceApprovalSetting_Rule_CHANGE_DATABASE:
		return "database changes"
	case v1pb.WorkspaceApprovalSetting_Rule_CREATE_DATABASE:
		return "database creation"
	case v1pb.WorkspaceApprovalSetting_Rule_REQUEST_ROLE:
		return "role requests"
	case v1pb.WorkspaceApprovalSetting_Rule_REQUEST_ACCESS:
		return "access requests"
	default:
		return "requests no other rule matches"
	}
}

// approvalRule states what happens to rule. That it needs no approval always
// stays in the message, and the rest moves under the choice when it does not
// fit.
func (b *mcpFormBuilder) approvalRule(verb string, rule *v1pb.WorkspaceApprovalSetting_Rule, was ...string) {
	text := fmt.Sprintf("%s %q for %s", verb, rule.GetTemplate().GetTitle(), approvalSourceText(rule.GetSource()))
	details := append([]string{"when " + mcpConditionText(rule.GetCondition())}, was...)
	if approvers := approversText(rule); len(rule.GetTemplate().GetFlow().GetRoles()) == 0 {
		text += ", " + approvers
	} else {
		details = append([]string{approvers}, details...)
	}
	b.change.Facts = append(b.change.Facts, auth.MCPFact{Text: text, Leads: true, Items: details})
}

func approversText(rule *v1pb.WorkspaceApprovalSetting_Rule) string {
	roles := rule.GetTemplate().GetFlow().GetRoles()
	if len(roles) == 0 {
		return "no approval needed"
	}
	names := make([]string, len(roles))
	for i, role := range roles {
		names[i] = roleText(role)
	}
	return "approved by " + strings.Join(names, ", then ")
}

// chatApps lists each app the mask names, which is replaced whole.
func (b *mcpFormBuilder) chatApps(request *v1pb.UpdateSettingRequest) {
	for _, path := range request.GetUpdateMask().GetPaths() {
		app := path[strings.LastIndex(path, ".")+1:]
		sent := false
		for _, setting := range request.GetSetting().GetValue().GetAppIm().GetSettings() {
			// The save removes an app that comes with no credentials.
			if strings.EqualFold(setting.GetType().String(), app) && setting.GetPayload() != nil {
				sent = true
				b.fact("%s: credentials set", capitalizeFirst(app))
			}
		}
		if !sent {
			b.lead("%s: removed", capitalizeFirst(app))
		}
	}
}

// catalogEntry is what one column, or one property inside a document column,
// says about its data.
type catalogEntry struct{ semanticType, classification string }

func describeCatalog(ctx context.Context, b *mcpFormBuilder, request *v1pb.UpdateDatabaseCatalogRequest) error {
	catalog := request.GetCatalog()
	b.title("Save", "Classify columns in %q", strings.TrimSuffix(catalog.GetName(), common.CatalogSuffix))
	stored, err := fetchStored(ctx, b.catalogs.GetDatabaseCatalog, &v1pb.GetDatabaseCatalogRequest{Name: catalog.GetName()})
	if err != nil {
		return err
	}
	b.stored = stored
	semanticTypes, err := b.store.GetSemanticTypesSetting(ctx, common.GetWorkspaceIDFromContext(ctx))
	if err != nil {
		return connect.Errorf(connect.CodeInternal, "failed to get the semantic types: %v", err).WithCause(err)
	}
	nameType := semanticTypeNamer(semanticTypes)
	nameClass := func(id string) string {
		if id == "" {
			return ""
		}
		return strconv.Quote(id)
	}
	before, _ := catalogEntries(stored)
	after, order := catalogEntries(catalog)
	for name := range before {
		if _, ok := after[name]; !ok {
			order = append(order, name)
		}
	}
	slices.Sort(order)

	type change struct{ what, was, is string }
	columns := map[change][]string{}
	var changes []change
	add := func(name, what, was, is string) {
		if was == is {
			return
		}
		key := change{what, was, is}
		if _, ok := columns[key]; !ok {
			changes = append(changes, key)
		}
		columns[key] = append(columns[key], name)
	}
	for _, name := range order {
		add(name, "Semantic type", nameType(before[name].semanticType), nameType(after[name].semanticType))
		add(name, "Classification", nameClass(before[name].classification), nameClass(after[name].classification))
	}
	for _, key := range changes {
		names := columns[key]
		fact := auth.MCPFact{Leads: key.was != "", MayCut: key.was == ""}
		var text string
		switch {
		case key.is == "":
			text = fmt.Sprintf("%s %s removed from ", key.what, key.was)
		case key.was == "":
			text = fmt.Sprintf("%s %s on ", key.what, key.is)
		default:
			text = fmt.Sprintf("%s %s replaces %s on ", key.what, key.is, key.was)
		}
		if len(names) == 1 {
			fact.Text = text + names[0]
		} else {
			fact.Text, fact.Items = text+countOf(len(names), "column"), names
		}
		b.change.Facts = append(b.change.Facts, fact)
	}
	slices.SortStableFunc(b.change.Facts, func(x, y auth.MCPFact) int { return boolRank(y.Leads) - boolRank(x.Leads) })
	if len(b.change.Facts) == 0 {
		b.fact("No semantic type or classification changes.")
	}
	return nil
}

// semanticTypeNamer names a semantic type by its title, and adds its ID when
// another type has the same title.
func semanticTypeNamer(setting *storepb.SemanticTypeSetting) func(id string) string {
	titles, holders := map[string]string{}, map[string]int{}
	for _, semanticType := range masker.WithBuiltinSemanticTypes(setting.GetTypes()) {
		titles[semanticType.GetId()] = semanticType.GetTitle()
		holders[semanticType.GetTitle()]++
	}
	return func(id string) string {
		switch title := titles[id]; {
		case id == "":
			return ""
		case title == "":
			return strconv.Quote(id)
		case holders[title] > 1:
			return fmt.Sprintf("%q (ID %s)", title, id)
		default:
			return strconv.Quote(title)
		}
	}
}

func boolRank(v bool) int {
	if v {
		return 1
	}
	return 0
}

// catalogEntries returns every column and nested property that has a semantic
// type or a classification, by its path.
func catalogEntries(catalog *v1pb.DatabaseCatalog) (map[string]catalogEntry, []string) {
	entries := map[string]catalogEntry{}
	var names []string
	add := func(name string, entry catalogEntry) {
		if entry != (catalogEntry{}) {
			entries[name] = entry
			names = append(names, name)
		}
	}
	var walk func(path string, object *v1pb.ObjectSchema)
	walk = func(path string, object *v1pb.ObjectSchema) {
		if object == nil {
			return
		}
		add(path, catalogEntry{semanticType: object.GetSemanticType()})
		for name, property := range object.GetStructKind().GetProperties() {
			walk(path+"."+pathPart(name), property)
		}
		walk(path+"[]", object.GetArrayKind().GetKind())
	}
	for _, schema := range catalog.GetSchemas() {
		for _, table := range schema.GetTables() {
			path := pathPart(table.GetName())
			if schema.GetName() != "" {
				path = pathPart(schema.GetName()) + "." + path
			}
			walk(path+".$", table.GetObjectSchema())
			for _, column := range table.GetColumns().GetColumns() {
				name := path + "." + pathPart(column.GetName())
				add(name, catalogEntry{column.GetSemanticType(), column.GetClassification()})
				walk(name+".$", column.GetObjectSchema())
			}
		}
	}
	return entries, names
}

// pathPart quotes a name that would read as more than one part of a path.
func pathPart(name string) string {
	if strings.ContainsAny(name, `.[]$"`) {
		return strconv.Quote(name)
	}
	return name
}

func conditionOf(expression string) *expr.Expr { return &expr.Expr{Expression: expression} }

func roleText(role string) string { return strconv.Quote(strings.TrimPrefix(role, common.RolePrefix)) }

// memberText names a member as its binding does, without the "user:" that most
// have.
func memberText(member string) string {
	kind, email, ok := strings.Cut(member, ":")
	if !ok {
		return member
	}
	switch kind + ":" {
	case common.GroupBindingPrefix:
		return "group " + email
	case common.ServiceAccountBindingPrefix:
		return "service account " + email
	case common.WorkloadIdentityBindingPrefix:
		return "workload identity " + email
	default:
		return email
	}
}

func policyText(policyType v1pb.PolicyType) string {
	switch policyType {
	case v1pb.PolicyType_TAG:
		return "SQL review config"
	case v1pb.PolicyType_REVIEW_RULE:
		return "SQL review rules"
	case v1pb.PolicyType_REVIEW_AI:
		return "AI review policy"
	case v1pb.PolicyType_ROLLOUT_POLICY:
		return "rollout policy"
	case v1pb.PolicyType_MASKING_RULE:
		return "masking rules"
	case v1pb.PolicyType_MASKING_EXEMPTION:
		return "masking exemptions"
	case v1pb.PolicyType_DATA_QUERY:
		return "query policy"
	default:
		return "policy"
	}
}

func policyParentText(parent string) string {
	if id, ok := strings.CutPrefix(parent, common.ProjectNamePrefix); ok {
		return fmt.Sprintf("project %q", id)
	}
	if id, ok := strings.CutPrefix(parent, common.EnvironmentNamePrefix); ok {
		return fmt.Sprintf("environment %q", id)
	}
	return "the workspace"
}
