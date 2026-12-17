package stripe

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"
	stripego "github.com/stripe/stripe-go/v87"

	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/common/testcontainer"
	"github.com/bytebase/bytebase/backend/enterprise"
	stripeplugin "github.com/bytebase/bytebase/backend/plugin/stripe"
)

func TestMain(m *testing.M) { testcontainer.Main(m) }

func TestLegacyEventsRequireVerifiedWorkspaceVersion(t *testing.T) {
	ctx := t.Context()
	db, stores, _ := testcontainer.NewMetadataDB(t)
	_, err := db.ExecContext(ctx, `INSERT INTO workspace(resource_id, payload) VALUES
		('cloud', '{"pricingVersion":"CLOUD"}'), ('unknown', '{"pricingVersion":"FUTURE"}'), ('future', '{"pricingVersion":999}')`)
	require.NoError(t, err)
	license, err := enterprise.NewLicenseService(common.ReleaseModeDev, stores, true, "")
	require.NoError(t, err)
	h := NewWebhookHandler(stores, license, "")
	for _, workspace := range []string{"cloud", "missing", "unknown", "future"} {
		metadata := fmt.Sprintf(`{"source":%q,"workspace":%q}`, stripeplugin.WebhookSource, workspace)
		for eventType, raw := range map[stripego.EventType]string{
			"customer.subscription.updated": fmt.Sprintf(`{"metadata":%s,"status":"active"}`, metadata),
			"invoice.paid":                  fmt.Sprintf(`{"lines":{"data":[{"metadata":%s}]}}`, metadata),
		} {
			err := h.processEvent(ctx, &stripego.Event{Type: eventType, Data: &stripego.EventData{Raw: []byte(raw)}})
			if workspace == "cloud" || workspace == "missing" {
				require.NoError(t, err, eventType)
			} else {
				require.Error(t, err, eventType)
			}
		}
	}
	sub, err := stores.GetSubscriptionByWorkspace(ctx, "cloud")
	require.NoError(t, err)
	require.Nil(t, sub)
}
