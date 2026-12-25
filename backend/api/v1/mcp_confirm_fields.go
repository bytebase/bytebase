package v1

import (
	"cmp"
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"connectrpc.com/connect/v2"
	annotationsproto "google.golang.org/genproto/googleapis/api/annotations"
	"google.golang.org/genproto/googleapis/type/expr"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/known/durationpb"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/bytebase/bytebase/backend/api/auth"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
)

// mcpFieldDiff lists the fields a request changes, for a confirmation form. A
// field with an audit_behavior is a secret and shows only as set or removed.
type mcpFieldDiff struct {
	facts []auth.MCPFact
	// creating is set when nothing is stored, so there is no earlier value to
	// show.
	creating bool
}

// changedFields describes the fields in paths, or every field when paths is
// empty, whose value in requested differs from stored. A nil stored describes a
// create, which saves every field the request sets.
func changedFields(requested, stored proto.Message, paths []string) ([]auth.MCPFact, error) {
	d := &mcpFieldDiff{creating: stored == nil}
	after := requested.ProtoReflect()
	before := after.Type().Zero()
	if stored != nil {
		before = stored.ProtoReflect()
	}
	if len(paths) == 0 || slices.Contains(paths, "*") || stored == nil {
		d.message("", before, after)
		return d.facts, nil
	}
	for _, path := range paths {
		if err := d.path(path, before, after); err != nil {
			return nil, err
		}
	}
	return d.facts, nil
}

func (d *mcpFieldDiff) add(leads bool, format string, args ...any) {
	d.facts = append(d.facts, auth.MCPFact{Text: capitalizeFirst(fmt.Sprintf(format, args...)), Leads: leads})
}

func (d *mcpFieldDiff) path(path string, before, after protoreflect.Message) error {
	segments := strings.Split(path, ".")
	var label []string
	for i, segment := range segments {
		field := maskField(after.Descriptor(), segment)
		if field == nil {
			return connect.Errorf(connect.CodeInvalidArgument, "update_mask names %q, which is no field", path)
		}
		if !isMCPWrapperField(field) {
			label = append(label, fieldLabel(field))
		}
		if i == len(segments)-1 {
			if field.Kind() == protoreflect.MessageKind && !field.IsList() && !field.IsMap() && isMCPWrapperField(field) {
				d.message(strings.Join(label, " "), before.Get(field).Message(), after.Get(field).Message())
				return nil
			}
			secret := auditBehaviorOf(field) != v1pb.AuditBehavior_AUDIT_BEHAVIOR_UNSPECIFIED
			if secret && isServerSetField(field) {
				// Naming a credential the server makes, such as service_key, asks for
				// another.
				d.add(true, "%s: a new one. The current one stops working at once.", strings.Join(label, " "))
				return nil
			}
			if secret && isEmptyValue(field, after.Get(field)) {
				d.add(true, "%s: removed", strings.Join(label, " "))
				return nil
			}
			d.field(strings.Join(label, " "), field, before, after)
			return nil
		}
		if field.Kind() != protoreflect.MessageKind || field.IsList() || field.IsMap() {
			return connect.Errorf(connect.CodeInvalidArgument, "update_mask names %q, which is no field", path)
		}
		before, after = before.Get(field).Message(), after.Get(field).Message()
	}
	return nil
}

func (d *mcpFieldDiff) message(label string, before, after protoreflect.Message) {
	fields := after.Descriptor().Fields()
	for i := range fields.Len() {
		field := fields.Get(i)
		if isServerSetField(field) {
			continue
		}
		next := label
		if !isMCPWrapperField(field) {
			next = strings.TrimSpace(label + " " + fieldLabel(field))
		}
		d.field(next, field, before, after)
	}
}

func (d *mcpFieldDiff) field(label string, field protoreflect.FieldDescriptor, before, after protoreflect.Message) {
	was, is := before.Get(field), after.Get(field)
	if auditBehaviorOf(field) != v1pb.AuditBehavior_AUDIT_BEHAVIOR_UNSPECIFIED {
		// Reads blank a stored secret, so one the request leaves out shows nothing
		// here. A mask that names it clears it, which path says.
		if after.Has(field) && !isEmptyValue(field, is) {
			d.add(false, "%s: %s", label, secretText(field, is))
		}
		return
	}
	if before.Has(field) == after.Has(field) && was.Equal(is) {
		return
	}
	switch {
	case field.IsMap():
		d.mapField(label, field, was.Map(), is.Map())
	case field.IsList():
		d.list(label, field, was.List(), is.List())
	case field.Kind() == protoreflect.MessageKind && !isLeafMessage(field.Message()):
		// Only the fields of a wrapper have a name, until none of them is set.
		name := cmp.Or(label, fieldLabel(field))
		if !after.Has(field) {
			d.add(true, "%s: removed (was %s)", name, inlineMessage(was.Message()))
			return
		}
		seen := len(d.facts)
		d.message(label, was.Message(), is.Message())
		if len(d.facts) == seen && !before.Has(field) {
			d.add(false, "%s: set, with nothing in it", name)
		}
	default:
		d.scalar(label, field, before, after)
	}
}

func (d *mcpFieldDiff) scalar(label string, field protoreflect.FieldDescriptor, before, after protoreflect.Message) {
	was, is := formValue(field, before), formValue(field, after)
	if d.creating {
		d.add(false, "%s: %s", label, is)
		return
	}
	opens := field.Kind() == protoreflect.BoolKind && after.Get(field).Bool() && strings.HasPrefix(string(field.Name()), "allow_")
	d.add(opens || !after.Has(field) || isEmptyValue(field, after.Get(field)), "%s: %s (was %s)", label, is, was)
}

func (d *mcpFieldDiff) mapField(label string, field protoreflect.FieldDescriptor, before, after protoreflect.Map) {
	var added, removed []string
	after.Range(func(key protoreflect.MapKey, value protoreflect.Value) bool {
		if !before.Has(key) || !before.Get(key).Equal(value) {
			added = append(added, fmt.Sprintf("%s=%s", key.String(), inlineValue(field.MapValue(), value)))
		}
		return true
	})
	before.Range(func(key protoreflect.MapKey, _ protoreflect.Value) bool {
		if !after.Has(key) {
			removed = append(removed, key.String())
		}
		return true
	})
	slices.Sort(added)
	slices.Sort(removed)
	d.listed(label, false, added, removed)
}

// givesAccess names the lists whose items let someone do more.
var givesAccess = map[protoreflect.FullName]bool{
	"bytebase.v1.Group.members":                     true,
	"bytebase.v1.Role.permissions":                  true,
	"bytebase.v1.RolloutPolicy.roles":               true,
	"bytebase.v1.MaskingExemptionPolicy.exemptions": true,
}

func (d *mcpFieldDiff) listed(label string, access bool, added, removed []string) {
	if len(removed) > 0 {
		d.add(true, "%s: removes %s", label, strings.Join(removed, ", "))
	}
	switch {
	case len(added) == 0:
	case d.creating:
		d.add(false, "%s: %s", label, strings.Join(added, ", "))
	default:
		d.add(access, "%s: adds %s", label, strings.Join(added, ", "))
	}
}

func (d *mcpFieldDiff) list(label string, field protoreflect.FieldDescriptor, before, after protoreflect.List) {
	if key := identityField(field, before, after); key != nil {
		d.keyedList(label, givesAccess[field.FullName()], key, before, after)
		return
	}
	was, is := inlineItems(field, before), inlineItems(field, after)
	added, removed := missingFrom(is, was), missingFrom(was, is)
	d.listed(label, givesAccess[field.FullName()], added, removed)
	if len(added)+len(removed) == 0 {
		d.add(true, "%s: in another order", label)
	}
}

// keyedList pairs the items of two lists by their identity, so a changed item
// shows as a change and not as one removed and one added.
func (d *mcpFieldDiff) keyedList(label string, access bool, key protoreflect.FieldDescriptor, before, after protoreflect.List) {
	stored := map[string]protoreflect.Message{}
	var was, is, kept, added, removed []string
	for i := range before.Len() {
		item := before.Get(i).Message()
		id := item.Get(key).String()
		stored[id] = item
		was = append(was, id)
	}
	for i := range after.Len() {
		item := after.Get(i).Message()
		id := item.Get(key).String()
		is = append(is, id)
		old, ok := stored[id]
		if !ok {
			added = append(added, inlineMessage(item))
			continue
		}
		kept = append(kept, id)
		seen := len(d.facts)
		d.message(fmt.Sprintf("%s %q", label, id), old, item)
		for i := range d.facts[seen:] {
			d.facts[seen+i].Leads = d.facts[seen+i].Leads || access
		}
	}
	for _, id := range was {
		if !slices.Contains(is, id) {
			removed = append(removed, inlineMessage(stored[id]))
		}
	}
	d.listed(label, access, added, removed)
	if order := slices.DeleteFunc(slices.Clone(was), func(id string) bool { return !slices.Contains(is, id) }); !slices.Equal(order, kept) {
		d.add(true, "%s: in the order %s", label, strings.Join(is, ", "))
	}
}

// identityField is the field that names each item, when every item of both
// lists has its own value of it.
func identityField(field protoreflect.FieldDescriptor, lists ...protoreflect.List) protoreflect.FieldDescriptor {
	if field.Kind() != protoreflect.MessageKind {
		return nil
	}
	for _, name := range []protoreflect.Name{"id", "name", "member"} {
		key := field.Message().Fields().ByName(name)
		if key == nil || key.Kind() != protoreflect.StringKind || key.IsList() {
			continue
		}
		unique := true
		for _, list := range lists {
			seen := map[string]bool{}
			for i := range list.Len() {
				id := list.Get(i).Message().Get(key).String()
				unique = unique && id != "" && !seen[id]
				seen[id] = true
			}
		}
		if unique {
			return key
		}
	}
	return nil
}

func inlineItems(field protoreflect.FieldDescriptor, list protoreflect.List) []string {
	items := make([]string, 0, list.Len())
	for i := range list.Len() {
		items = append(items, inlineValue(field, list.Get(i)))
	}
	return items
}

// missingFrom returns the items that others lacks, counting repeats.
func missingFrom(items, others []string) []string {
	left := slices.Clone(others)
	var missing []string
	for _, item := range items {
		if i := slices.Index(left, item); i >= 0 {
			left = slices.Delete(left, i, i+1)
			continue
		}
		missing = append(missing, item)
	}
	return missing
}

func formValue(field protoreflect.FieldDescriptor, message protoreflect.Message) string {
	if !message.Has(field) && field.Kind() != protoreflect.BoolKind {
		return "none"
	}
	return inlineValue(field, message.Get(field))
}

func inlineValue(field protoreflect.FieldDescriptor, value protoreflect.Value) string {
	switch field.Kind() {
	case protoreflect.BoolKind:
		if value.Bool() {
			return "on"
		}
		return "off"
	case protoreflect.EnumKind:
		if named := field.Enum().Values().ByNumber(value.Enum()); named != nil {
			return string(named.Name())
		}
		return strconv.Itoa(int(value.Enum()))
	case protoreflect.StringKind:
		if value.String() == "" {
			return "none"
		}
		return strconv.Quote(value.String())
	case protoreflect.BytesKind:
		return fmt.Sprintf("%d bytes", len(value.Bytes()))
	case protoreflect.MessageKind:
		return inlineMessage(value.Message())
	default:
		return value.String()
	}
}

// secretText stands for a secret in a form. A webhook's address shows its host,
// since whoever knows the whole address can post to the channel.
func secretText(field protoreflect.FieldDescriptor, value protoreflect.Value) string {
	if field.FullName() == "bytebase.v1.Webhook.url" {
		if parsed, err := url.Parse(value.String()); err == nil && parsed.Host != "" {
			return strconv.Quote(parsed.Host)
		}
	}
	return "set"
}

func isLeafMessage(message protoreflect.MessageDescriptor) bool {
	switch message.FullName() {
	case "google.protobuf.Duration", "google.protobuf.Timestamp", "google.type.Expr", "google.protobuf.Struct", "google.protobuf.Value", "google.protobuf.Any":
		return true
	default:
		return false
	}
}

// inlineMessage writes a message on one line, its identity first.
func inlineMessage(message protoreflect.Message) string {
	switch m := message.Interface().(type) {
	case *durationpb.Duration:
		return readableMCPDuration(m.AsDuration())
	case *timestamppb.Timestamp:
		return m.AsTime().UTC().Format("2006-01-02 15:04 MST")
	case *expr.Expr:
		return mcpConditionText(m)
	}
	if isLeafMessage(message.Descriptor()) {
		return protojson.MarshalOptions{}.Format(message.Interface())
	}
	var parts []string
	identity := ""
	fields := message.Descriptor().Fields()
	for i := range fields.Len() {
		field := fields.Get(i)
		if !message.Has(field) || isServerSetField(field) && field.Name() != "name" {
			continue
		}
		value := message.Get(field)
		if auditBehaviorOf(field) != v1pb.AuditBehavior_AUDIT_BEHAVIOR_UNSPECIFIED {
			parts = append(parts, lowerFirst(fieldLabel(field))+" "+secretText(field, value))
			continue
		}
		var text string
		switch {
		case field.IsMap():
			d := &mcpFieldDiff{creating: true}
			d.mapField("", field, message.Type().Zero().Get(field).Map(), value.Map())
			text = strings.TrimPrefix(d.facts[0].Text, ": ")
		case field.IsList():
			text = strings.Join(inlineItems(field, value.List()), ", ")
			if value.List().Len() > 1 {
				text = "[" + text + "]"
			}
		default:
			text = inlineValue(field, value)
		}
		if identity == "" && len(parts) == 0 && field.Kind() == protoreflect.StringKind && !field.IsList() {
			identity = text
			continue
		}
		if field.Kind() == protoreflect.BoolKind && !field.IsList() && value.Bool() {
			parts = append(parts, lowerFirst(fieldLabel(field)))
			continue
		}
		parts = append(parts, lowerFirst(fieldLabel(field))+" "+text)
	}
	switch {
	case identity == "":
		return strings.Join(parts, ", ")
	case len(parts) == 0:
		return identity
	default:
		return identity + " (" + strings.Join(parts, ", ") + ")"
	}
}

func mcpConditionText(condition *expr.Expr) string {
	text := condition.GetExpression()
	// A condition is mostly quotes, so escaping is kept for one that could break
	// the form's lines.
	if strings.ContainsFunc(text, func(r rune) bool { return !unicode.IsPrint(r) }) {
		text = strconv.Quote(text)
	}
	if text == "" {
		text = "no condition"
	}
	var notes []string
	for _, note := range []struct{ label, text string }{
		{"title", condition.GetTitle()}, {"description", condition.GetDescription()}, {"location", condition.GetLocation()},
	} {
		if note.text != "" {
			notes = append(notes, fmt.Sprintf("%s %q", note.label, note.text))
		}
	}
	if len(notes) > 0 {
		text += " (" + strings.Join(notes, ", ") + ")"
	}
	return text
}

func readableMCPDuration(d time.Duration) string {
	for _, unit := range []struct {
		length time.Duration
		name   string
	}{{24 * time.Hour, "day"}, {time.Hour, "hour"}, {time.Minute, "minute"}, {time.Second, "second"}} {
		if d >= unit.length && d%unit.length == 0 {
			return countOf(int(d/unit.length), unit.name)
		}
	}
	return d.String()
}

func isEmptyValue(field protoreflect.FieldDescriptor, value protoreflect.Value) bool {
	switch {
	case field.IsList():
		return value.List().Len() == 0
	case field.IsMap():
		return value.Map().Len() == 0
	case field.Kind() == protoreflect.MessageKind:
		return !value.Message().IsValid()
	default:
		zero := field.Default()
		if field.Kind() == protoreflect.EnumKind {
			return value.Enum() == 0
		}
		return value.Equal(zero)
	}
}

// isServerSetField reports a field the request cannot change. A resource's name
// is in the form's title.
func isServerSetField(field protoreflect.FieldDescriptor) bool {
	switch field.Name() {
	case "name", "etag":
		if field.ContainingMessage().Fields().ByName("id") == nil {
			return true
		}
	default:
	}
	return hasFieldBehavior(field, annotationsproto.FieldBehavior_OUTPUT_ONLY)
}

func hasFieldBehavior(field protoreflect.FieldDescriptor, behavior annotationsproto.FieldBehavior) bool {
	behaviors, ok := proto.GetExtension(field.Options(), annotationsproto.E_FieldBehavior).([]annotationsproto.FieldBehavior)
	return ok && slices.Contains(behaviors, behavior)
}

// isMCPWrapperField reports a field that only wraps the value the title already
// names, or the type beside it does: a setting's value and its one kind, a
// policy's payload, and a sign-in provider's config.
func isMCPWrapperField(field protoreflect.FieldDescriptor) bool {
	switch field.ContainingMessage().FullName() {
	case "bytebase.v1.SettingValue", "bytebase.v1.IdentityProviderConfig":
		return true
	case "bytebase.v1.IdentityProvider":
		return field.Name() == "config"
	case "bytebase.v1.Setting":
		return field.Name() == "value"
	case "bytebase.v1.Policy":
		return field.ContainingOneof() != nil
	default:
		return false
	}
}

var labelWords = map[string]string{
	"ai": "AI", "api": "API", "ca": "CA", "dn": "DN", "id": "ID", "ids": "IDs", "idp": "sign-in provider", "ldap": "LDAP", "mfa": "MFA", "oidc": "OIDC",
	"sql": "SQL", "ssh": "SSH", "ssl": "SSL", "tls": "TLS", "url": "URL", "im": "chat app", "smtp": "SMTP", "srv": "SRV", "2fa": "2FA",
}

// fieldLabel names a field as its API name does, in words. The console's own
// name wins where the two differ.
func fieldLabel(field protoreflect.FieldDescriptor) string {
	if label, ok := consoleLabels[field.FullName()]; ok {
		return label
	}
	words := strings.Split(string(field.Name()), "_")
	for i, word := range words {
		if named, ok := labelWords[word]; ok {
			words[i] = named
		}
	}
	return strings.Join(words, " ")
}

var consoleLabels = map[protoreflect.FullName]string{
	"bytebase.v1.Project.allow_just_in_time_access": "Allow access grants",
	"bytebase.v1.Project.allow_request_role":        "Allow role requests",
}

func capitalizeFirst(text string) string {
	if text == "" {
		return text
	}
	return strings.ToUpper(text[:1]) + text[1:]
}

func lowerFirst(text string) string {
	if len(text) > 1 && unicode.IsUpper(rune(text[1])) {
		return text
	}
	return strings.ToLower(text[:1]) + text[1:]
}

func countOf(n int, noun string) string {
	if n == 1 {
		return "1 " + noun
	}
	return fmt.Sprintf("%d %ss", n, noun)
}

// maskField is the field an update_mask segment names in message, or nil.
func maskField(message protoreflect.MessageDescriptor, segment string) protoreflect.FieldDescriptor {
	if message.FullName() == "bytebase.v1.Webhook" && segment == "notification_type" {
		// The console names this field in the singular, and the handler takes both.
		segment = "notification_types"
	}
	return message.Fields().ByName(protoreflect.Name(segment))
}

// onlyFields returns message with its name and the top-level fields paths are in,
// or whole when there are no paths.
func onlyFields(message proto.Message, paths []string) proto.Message {
	if len(paths) == 0 {
		return message
	}
	from := message.ProtoReflect()
	kept := from.New()
	for _, path := range append([]string{"name"}, paths...) {
		segment, _, _ := strings.Cut(path, ".")
		if field := maskField(from.Descriptor(), segment); field != nil && from.Has(field) {
			kept.Set(field, from.Get(field))
		}
	}
	return kept.Interface()
}

// onlySettingFields returns setting with its name and the values paths name, or
// whole when there are no paths. Unlike onlyFields it follows a path to its end,
// since every path of a setting starts at its value.
func onlySettingFields(setting *v1pb.Setting, paths []string) *v1pb.Setting {
	if len(paths) == 0 {
		return setting
	}
	kept := &v1pb.Setting{Name: setting.GetName()}
	for _, path := range paths {
		keepPath(kept.ProtoReflect(), setting.ProtoReflect(), path)
	}
	return kept
}

func keepPath(kept, from protoreflect.Message, path string) {
	segment, rest, nested := strings.Cut(path, ".")
	field := maskField(from.Descriptor(), segment)
	if field == nil || !from.Has(field) {
		return
	}
	if nested && field.Message() != nil && !field.IsList() && !field.IsMap() {
		keepPath(kept.Mutable(field).Message(), from.Get(field).Message(), rest)
		return
	}
	kept.Set(field, from.Get(field))
}
