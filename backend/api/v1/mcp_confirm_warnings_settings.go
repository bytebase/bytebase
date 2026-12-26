package v1

import (
	"cmp"
	"context"
	"fmt"
	"net"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"connectrpc.com/connect/v2"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"

	"github.com/bytebase/bytebase/backend/api/auth"
	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/component/config"
	"github.com/bytebase/bytebase/backend/component/review"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	"github.com/bytebase/bytebase/backend/store"
)

func warnNewProject(ctx context.Context, b *mcpFormBuilder, r *v1pb.CreateProjectRequest) error {
	if r.GetProject().GetAllowJustInTimeAccess() {
		return b.warnGrantedAtOnce(ctx, storepb.WorkspaceApprovalSetting_Rule_REQUEST_ACCESS)
	}
	return nil
}

func warnProjectUpdate(ctx context.Context, b *mcpFormBuilder, r *v1pb.UpdateProjectRequest) error {
	paths := r.GetUpdateMask().GetPaths()
	stored, err := storedProject(ctx, b.mcpForms, r.GetProject().GetName())
	if err != nil {
		return err
	}
	project, ok := stored.(*v1pb.Project)
	if !ok {
		return nil
	}
	if on := r.GetProject().GetAllowJustInTimeAccess(); slices.Contains(paths, "allow_just_in_time_access") && on != project.GetAllowJustInTimeAccess() {
		if err := b.warnAccessGrants(ctx, projectOf(project.GetName()), on); err != nil {
			return err
		}
	}
	if slices.Contains(paths, "allow_request_role") && r.GetProject().GetAllowRequestRole() && !project.GetAllowRequestRole() {
		return b.warnGrantedAtOnce(ctx, storepb.WorkspaceApprovalSetting_Rule_REQUEST_ROLE)
	}
	return nil
}

func (b *mcpFormBuilder) warnAccessGrants(ctx context.Context, projectID string, on bool) error {
	active, err := b.store.CountActiveAccessGrants(ctx, projectID)
	if err != nil {
		return connect.NewError(connect.CodeInternal, err.Error()).WithCause(err)
	}
	if !on {
		if active > 0 {
			b.lead("Stops %s at once.", countOf(active, "active access grant"))
		}
		return nil
	}
	if active > 0 {
		b.lead("Makes %s work again at once.", countOf(active, "earlier access grant"))
	}
	return b.warnGrantedAtOnce(ctx, storepb.WorkspaceApprovalSetting_Rule_REQUEST_ACCESS)
}

func (b *mcpFormBuilder) warnGrantedAtOnce(ctx context.Context, source storepb.WorkspaceApprovalSetting_Rule_Source) error {
	setting, err := b.store.GetWorkspaceApprovalSetting(ctx, common.GetWorkspaceIDFromContext(ctx))
	if err != nil {
		return connect.Errorf(connect.CodeInternal, "failed to get the approval rules: %v", err).WithCause(err)
	}
	requests := capitalizeFirst(approvalSourceText(v1pb.WorkspaceApprovalSetting_Rule_Source(source)))
	if warning := review.CoverageOf(setting.GetRules(), source).GrantedAtOnce(requests); warning != "" {
		b.lead("%s", warning)
	}
	return nil
}

func warnSetting(ctx context.Context, b *mcpFormBuilder, r *v1pb.UpdateSettingRequest) error {
	workspaceID := common.GetWorkspaceIDFromContext(ctx)
	name := storepb.SettingName(storepb.SettingName_value[strings.TrimPrefix(r.GetSetting().GetName(), common.SettingNamePrefix)])
	value, paths := r.GetSetting().GetValue(), r.GetUpdateMask().GetPaths()
	setting, err := b.store.GetSetting(ctx, workspaceID, name)
	if err != nil {
		return connect.Errorf(connect.CodeInternal, "failed to get setting %s: %v", name, err).WithCause(err)
	}
	var stored proto.Message
	if setting != nil {
		stored = setting.Value
	}
	switch name {
	case storepb.SettingName_WORKSPACE_APPROVAL:
		before := messageAs[*storepb.WorkspaceApprovalSetting](stored)
		b.warnApprovalRules(before.GetRules(), value.GetWorkspaceApproval().GetRules())
	case storepb.SettingName_ENVIRONMENT:
		before := messageAs[*storepb.EnvironmentSetting](stored)
		return b.warnRemovedEnvironments(ctx, before, value.GetEnvironment())
	case storepb.SettingName_DATA_CLASSIFICATION:
		if err := b.warnSwitchedClassification(ctx, value.GetDataClassification()); err != nil {
			return err
		}
		return b.warnClassificationMasking(ctx, value.GetDataClassification())
	case storepb.SettingName_SEMANTIC_TYPES:
		return b.warnSemanticTypes(ctx, value.GetSemanticType())
	case storepb.SettingName_WORKSPACE_PROFILE:
		if slices.Contains(paths, "value.workspace_profile.external_url") {
			before := messageAs[*storepb.WorkspaceProfileSetting](stored)
			return b.warnExternalURL(ctx, before.GetExternalUrl(), value.GetWorkspaceProfile().GetExternalUrl())
		}
	case storepb.SettingName_APP_IM:
		before := messageAs[*storepb.AppIMSetting](stored)
		b.warnChatApps(before, value.GetAppIm(), paths)
	case storepb.SettingName_EXPORT:
		before := messageAs[*storepb.ExportSetting](stored)
		after := value.GetExport().GetSharepoint()
		clears := func(path, sent string) bool { return slices.Contains(paths, path) && strings.TrimSpace(sent) == "" }
		if before.GetSharepoint() != nil && clears("value.export.sharepoint.tenant_id", after.GetTenantId()) && clears("value.export.sharepoint.client_id", after.GetClientId()) {
			return b.warnSharePointRemoved(ctx)
		}
	case storepb.SettingName_EMAIL:
		before := messageAs[*storepb.EmailSetting](stored)
		if slices.Contains(paths, "value.email.smtp") && smtpAddress(value.GetEmail().GetSmtp()) != smtpAddress(before.GetSmtp()) {
			b.lead("This server gets everyone's sign-in codes and password reset codes.")
		}
	case storepb.SettingName_AI:
		before := messageAs[*storepb.AISetting](stored)
		if host := hostOf(value.GetAi().GetEndpoint()); slices.Contains(paths, "value.ai.endpoint") && host != "" && host != hostOf(before.GetEndpoint()) && !slices.Contains(paths, "value.ai.api_key") {
			b.warnStoredSecret(before.GetApiKey(), "", host)
		}
	default:
	}
	return nil
}

// warnStoredSecret says where a stored secret that the request does not replace
// goes.
func (b *mcpFormBuilder) warnStoredSecret(stored, sent, address string) {
	if stored != "" && sent == "" && address != "" {
		b.lead("The stored secret goes to %q.", address)
	}
}

func smtpAddress(smtp interface {
	GetHost() string
	GetPort() int32
}) string {
	if smtp.GetHost() == "" {
		return ""
	}
	return net.JoinHostPort(smtp.GetHost(), strconv.Itoa(int(smtp.GetPort())))
}

// hostOf returns the host and port of an address, or the address when it is no
// URL.
func hostOf(address string) string {
	u, err := url.Parse(address)
	if err != nil || u.Host == "" {
		return address
	}
	return strings.ToLower(u.Host)
}

// warnApprovalRules names what loses approval, or may, as rules go. A new rule
// that names no approver for only some requests says so on its own line.
func (b *mcpFormBuilder) warnApprovalRules(before []*storepb.WorkspaceApprovalSetting_Rule, sent []*v1pb.WorkspaceApprovalSetting_Rule) {
	after := make([]*storepb.WorkspaceApprovalSetting_Rule, 0, len(sent))
	for _, rule := range sent {
		after = append(after, &storepb.WorkspaceApprovalSetting_Rule{
			Source:    storepb.WorkspaceApprovalSetting_Rule_Source(rule.GetSource()),
			Condition: rule.GetCondition(),
			Template:  &storepb.ApprovalTemplate{Flow: &storepb.ApprovalFlow{Roles: rule.GetTemplate().GetFlow().GetRoles()}},
		})
	}
	sources := []v1pb.WorkspaceApprovalSetting_Rule_Source{
		v1pb.WorkspaceApprovalSetting_Rule_CHANGE_DATABASE, v1pb.WorkspaceApprovalSetting_Rule_CREATE_DATABASE,
		v1pb.WorkspaceApprovalSetting_Rule_REQUEST_ROLE, v1pb.WorkspaceApprovalSetting_Rule_REQUEST_ACCESS,
	}
	var none, some, maybe []string
	for _, source := range sources {
		was, is := review.CoverageOf(before, storepb.WorkspaceApprovalSetting_Rule_Source(source)), review.CoverageOf(after, storepb.WorkspaceApprovalSetting_Rule_Source(source))
		switch {
		case was.Approved && !is.Approved:
			none = append(none, approvalSourceText(source))
		case !was.Open && is.Open:
			some = append(some, approvalSourceText(source))
		case review.MayLoseApproval(before, after, storepb.WorkspaceApprovalSetting_Rule_Source(source)):
			maybe = append(maybe, approvalSourceText(source))
		default:
		}
	}
	if len(none) == len(sources) {
		b.lead("Nothing needs approval any more.")
		return
	}
	// One line for many kinds leaves the message room for the rule itself.
	if n := len(none) + len(some) + len(maybe); n > 2 {
		kinds := slices.Clone(none)
		for _, kind := range some {
			kinds = append(kinds, "some "+kind)
		}
		for _, kind := range maybe {
			kinds = append(kinds, "maybe some "+kind)
		}
		b.change.Facts = append(b.change.Facts, auth.MCPFact{Text: fmt.Sprintf("%d kinds of request lose approval, or may lose it", n), Leads: true, Items: kinds})
		return
	}
	if len(none) > 0 {
		b.lead("%s no longer need approval.", capitalizeFirst(joinAnd(none)))
	}
	if len(some) > 0 {
		b.lead("Some %s no longer need approval.", joinAnd(some))
	}
	if len(maybe) > 0 {
		b.lead("Some %s may no longer need approval.", joinAnd(maybe))
	}
}

func joinAnd(items []string) string {
	if len(items) < 2 {
		return strings.Join(items, "")
	}
	return strings.Join(items[:len(items)-1], ", ") + " and " + items[len(items)-1]
}

func (b *mcpFormBuilder) warnRemovedEnvironments(ctx context.Context, before *storepb.EnvironmentSetting, after *v1pb.EnvironmentSetting) error {
	var removed []string
	for _, environment := range before.GetEnvironments() {
		if !slices.ContainsFunc(after.GetEnvironments(), func(e *v1pb.EnvironmentSetting_Environment) bool { return e.GetId() == environment.GetId() }) {
			removed = append(removed, environment.GetId())
		}
	}
	if len(removed) == 0 {
		return nil
	}
	workspaceID := common.GetWorkspaceIDFromContext(ctx)
	instances, err := b.store.CountInstancesInEnvironments(ctx, workspaceID, removed)
	if err != nil {
		return connect.NewError(connect.CodeInternal, err.Error()).WithCause(err)
	}
	databases, err := b.store.ListDatabasesInEnvironments(ctx, workspaceID, removed)
	if err != nil {
		return connect.Errorf(connect.CodeInternal, "failed to list the databases that lose their environment: %v", err).WithCause(err)
	}
	var parts []string
	if len(databases) > 0 {
		parts = append(parts, countOf(len(databases), "database"))
	}
	if instances > 0 {
		parts = append(parts, countOf(instances, "instance"))
	}
	switch {
	case len(databases)+instances == 1:
		b.lead("%s loses its environment.", capitalizeFirst(joinAnd(parts)))
	case len(parts) > 0:
		b.lead("%s lose their environment.", capitalizeFirst(joinAnd(parts)))
	default:
	}

	// A database that loses its own environment takes its instance's.
	var owned []string
	for _, database := range databases {
		if database.EnvironmentID != nil {
			owned = append(owned, database.InstanceID)
		}
	}
	inherits := map[string]*string{}
	if len(owned) > 0 {
		holders, err := b.store.ListInstances(ctx, &store.FindInstanceMessage{Workspace: workspaceID, ResourceIDs: &owned})
		if err != nil {
			return connect.Errorf(connect.CodeInternal, "failed to list the instances of the databases that lose their environment: %v", err).WithCause(err)
		}
		for _, instance := range holders {
			if instance.EnvironmentID != nil && !slices.Contains(removed, *instance.EnvironmentID) {
				inherits[instance.ResourceID] = instance.EnvironmentID
			}
		}
	}
	moves := make([]databaseMove, 0, len(databases))
	for _, database := range databases {
		after := *database
		after.EnvironmentID, after.EffectiveEnvironmentID = nil, inherits[database.InstanceID]
		moves = append(moves, databaseMove{before: database, after: &after})
	}
	return b.warnMoves(ctx, moves)
}

func (b *mcpFormBuilder) activeProjects(ctx context.Context, matches func(*storepb.Project) bool) (int, error) {
	projects, err := b.store.ListProjects(ctx, &store.FindProjectMessage{Workspace: common.GetWorkspaceIDFromContext(ctx)})
	if err != nil {
		return 0, connect.Errorf(connect.CodeInternal, "failed to list projects: %v", err).WithCause(err)
	}
	count := 0
	for _, project := range projects {
		if matches(project.Setting) {
			count++
		}
	}
	return count, nil
}

func (b *mcpFormBuilder) warnSwitchedClassification(ctx context.Context, sent *v1pb.DataClassificationSetting) error {
	id := ""
	if configs := sent.GetConfigs(); len(configs) > 0 {
		id = configs[0].GetId()
	}
	switched, err := b.activeProjects(ctx, func(p *storepb.Project) bool {
		return p.GetDataClassificationConfigId() != "" && p.GetDataClassificationConfigId() != id
	})
	if err != nil || switched == 0 {
		return err
	}
	b.lead("Replaces the classification of %s.", countOf(switched, "project"))
	return nil
}

func (b *mcpFormBuilder) warnSharePointRemoved(ctx context.Context) error {
	exporting, err := b.activeProjects(ctx, func(p *storepb.Project) bool { return p.GetExportSetting().GetSharepoint().GetUrl() != "" })
	if err != nil || exporting == 0 {
		return err
	}
	b.lead("%s can no longer export to SharePoint.", capitalizeFirst(countOf(exporting, "project")))
	return nil
}

func (b *mcpFormBuilder) warnExternalURL(ctx context.Context, before, after string) error {
	if after != "" {
		normalized, err := config.NormalizeExternalURL(after)
		if err != nil {
			return connect.NewError(connect.CodeInvalidArgument, err.Error()).WithCause(err)
		}
		after = normalized
	}
	if before == after {
		return nil
	}
	workspaceID := common.GetWorkspaceIDFromContext(ctx)
	connections, err := b.store.CountMCPConnections(ctx, workspaceID)
	if err != nil {
		return connect.NewError(connect.CodeInternal, err.Error()).WithCause(err)
	}
	if connections > 0 {
		b.lead("Ends %s.", countOf(connections, "MCP connection"))
	}
	stored, err := b.store.ListIdentityProviders(ctx, &store.FindIdentityProviderMessage{Workspace: &workspaceID})
	if err != nil {
		return connect.Errorf(connect.CodeInternal, "failed to list the sign-in providers: %v", err).WithCause(err)
	}
	providers := 0
	for _, provider := range stored {
		if provider.Type == storepb.IdentityProviderType_OAUTH2 || provider.Type == storepb.IdentityProviderType_OIDC {
			providers++
		}
	}
	if after != "" {
		if providers > 0 {
			b.lead("Sign-in through %s stops until each accepts the new address.", countOf(providers, "provider"))
		}
		return nil
	}
	webhooks := 0
	projects, err := b.store.ListProjects(ctx, &store.FindProjectMessage{Workspace: workspaceID})
	if err != nil {
		return connect.Errorf(connect.CodeInternal, "failed to list projects: %v", err).WithCause(err)
	}
	var ids []string
	for _, project := range projects {
		ids = append(ids, project.ResourceID)
	}
	if len(ids) > 0 {
		list, err := b.store.ListProjectWebhooks(ctx, &store.FindProjectWebhookMessage{ProjectIDs: ids})
		if err != nil {
			return connect.Errorf(connect.CodeInternal, "failed to list webhooks: %v", err).WithCause(err)
		}
		webhooks = len(list)
	}
	var stops []string
	if providers > 0 {
		stops = append(stops, countOf(providers, "sign-in provider"))
	}
	if webhooks > 0 {
		stops = append(stops, countOf(webhooks, "webhook"))
	}
	if len(stops) > 0 {
		b.lead("Stops %s.", joinAnd(stops))
	}
	return nil
}

// warnChatApps names the credentials an app loses because the request, which
// replaces them whole, leaves them out.
func (b *mcpFormBuilder) warnChatApps(before *storepb.AppIMSetting, sent *v1pb.AppIMSetting, paths []string) {
	credentials := func(payload protoreflect.Message) protoreflect.Message {
		field := payload.WhichOneof(payload.Descriptor().Oneofs().ByName("payload"))
		if field == nil {
			return nil
		}
		return payload.Get(field).Message()
	}
	for _, stored := range before.GetSettings() {
		app := strings.ToLower(stored.GetType().String())
		// The paths do not share a prefix: Teams has its own.
		if !slices.ContainsFunc(paths, func(path string) bool { return strings.HasSuffix(path, "."+app) }) {
			continue
		}
		for _, setting := range sent.GetSettings() {
			if !strings.EqualFold(setting.GetType().String(), app) {
				continue
			}
			was, is := credentials(stored.ProtoReflect()), credentials(setting.ProtoReflect())
			if was == nil || is == nil {
				continue
			}
			var left []string
			fields := is.Descriptor().Fields()
			for i := range fields.Len() {
				field := fields.Get(i)
				if old := was.Descriptor().Fields().ByName(field.Name()); old != nil && was.Has(old) && !is.Has(field) {
					left = append(left, fieldLabel(field))
				}
			}
			if len(left) > 0 {
				b.lead("%s loses its stored %s, which the request leaves out.", capitalizeFirst(app), joinAnd(left))
			}
		}
	}
}

const mcpProviderWarning = "Whoever runs it can sign in as any member, admins too, without 2FA."

func warnNewProvider(_ context.Context, b *mcpFormBuilder, _ *v1pb.CreateIdentityProviderRequest) error {
	b.lead(mcpProviderWarning)
	return nil
}

func warnProviderUpdate(ctx context.Context, b *mcpFormBuilder, r *v1pb.UpdateIdentityProviderRequest) error {
	stored, err := b.providers.getIdentityProviderMessage(ctx, r.GetIdentityProvider().GetName())
	if connect.CodeOf(err) == connect.CodeNotFound {
		b.lead(mcpProviderWarning)
		return nil
	}
	if err != nil {
		return err
	}
	paths := r.GetUpdateMask().GetPaths()
	was := providerIdentityOf(stored.Config)
	is := was
	if slices.Contains(paths, "config") {
		is = providerIdentityOf(r.GetIdentityProvider().GetConfig())
	}
	if is.addresses != was.addresses || is.email != was.email || (slices.Contains(paths, "domain") && r.GetIdentityProvider().GetDomain() != stored.Domain) {
		b.lead(mcpProviderWarning)
	}
	if is.secretTo != was.secretTo {
		b.warnStoredSecret(was.secret, is.secret, is.secretTo)
	}
	return nil
}

func warnTestProvider(ctx context.Context, b *mcpFormBuilder, r *v1pb.TestIdentityProviderRequest) error {
	is := providerIdentityOf(r.GetIdentityProvider().GetConfig())
	if is.secret != "" {
		return nil
	}
	stored, err := b.providers.getIdentityProviderMessage(ctx, r.GetIdentityProvider().GetName())
	if err != nil {
		return err
	}
	b.warnStoredSecret(providerIdentityOf(stored.Config).secret, "", is.secretTo)
	return nil
}

// providerIdentity is what decides who a sign-in provider lets in, and where
// its secret goes.
type providerIdentity struct {
	addresses, email, secret, secretTo string
}

// providerIdentityOf reads a provider's config, as the API or the store has it.
func providerIdentityOf(config proto.Message) providerIdentity {
	reflected := config.ProtoReflect()
	kind := reflected.WhichOneof(reflected.Descriptor().Oneofs().ByName("config"))
	if kind == nil {
		return providerIdentity{}
	}
	provider := reflected.Get(kind).Message()
	text := func(message protoreflect.Message, name protoreflect.Name) string {
		field := message.Descriptor().Fields().ByName(name)
		if field == nil {
			return ""
		}
		return message.Get(field).String()
	}
	secretTo := hostOf(cmp.Or(text(provider, "token_url"), text(provider, "issuer")))
	if host := text(provider, "host"); host != "" {
		secretTo = net.JoinHostPort(host, text(provider, "port"))
	}
	return providerIdentity{
		addresses: strings.Join([]string{text(provider, "auth_url"), text(provider, "token_url"), text(provider, "user_info_url"), text(provider, "issuer"), text(provider, "host"), text(provider, "port")}, "\n"),
		email:     text(provider.Get(provider.Descriptor().Fields().ByName("field_mapping")).Message(), "identifier"),
		secret:    text(provider, "client_secret") + text(provider, "bind_password"),
		secretTo:  secretTo,
	}
}
