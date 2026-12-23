package enterprise

import (
	"crypto/rand"
	"crypto/rsa"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/common/testcontainer"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/store"
)

func TestCloudLicenseAtomicWrites(t *testing.T) {
	ctx := t.Context()
	db, stores, dsn := testcontainer.NewMetadataDB(t)
	for _, id := range []string{"paid", "other"} {
		_, err := stores.CreateWorkspace(ctx, &store.WorkspaceMessage{ResourceID: id}, "admin@example.com")
		require.NoError(t, err)
	}
	_, err := db.ExecContext(ctx, `UPDATE setting SET value='{"preserved":true}' WHERE name='SYSTEM' AND workspace='paid'`)
	require.NoError(t, err)
	original, err := stores.UpsertSubscription(ctx, "paid", &storepb.SubscriptionPayload{
		Plan: storepb.SubscriptionPayload_CLOUD, Status: storepb.SubscriptionPayload_ACTIVE,
		Seat: 20, StripeSubscriptionId: "sub_test", ExpiresAt: timestamppb.New(time.Now().Add(time.Hour)),
	})
	require.NoError(t, err)
	writer, err := NewLicenseService(common.ReleaseModeDev, stores, true, "")
	require.NoError(t, err)
	next := proto.CloneOf(original.Payload)
	next.Seat = 22
	checkRejected := func() {
		t.Helper()
		ok, err := stores.CompareAndSwapCloudSubscription(ctx, "paid", original, next)
		require.Error(t, err)
		require.False(t, ok)
		after, err := stores.GetSubscriptionByWorkspace(ctx, "paid")
		require.NoError(t, err)
		require.Equal(t, original.Etag, after.Etag)
	}
	checkRejected()
	writer.config.PrivateKey, err = rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	checkRejected()
	writer.config.PublicKey = &writer.config.PrivateKey.PublicKey
	replica, err := store.New(ctx, dsn)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, replica.Close()) })
	reader, err := NewLicenseService(common.ReleaseModeDev, replica, true, "")
	require.NoError(t, err)
	reader.config.PublicKey = writer.config.PublicKey
	check := func(want int32) string {
		t.Helper()
		sub, err := reader.LoadEffectiveSubscription(ctx, "paid")
		require.NoError(t, err)
		require.Equal(t, want, sub.Seats)
		other, err := reader.LoadEffectiveSubscription(ctx, "other")
		require.NoError(t, err)
		require.Equal(t, int32(10), other.Seats)
		setting, err := stores.GetSystemSetting(ctx, "other")
		require.NoError(t, err)
		require.Empty(t, setting.License)
		var preserved bool
		var token string
		require.NoError(t, db.QueryRowContext(ctx, `SELECT value->>'preserved',COALESCE(value->>'license', '') FROM setting WHERE workspace='paid' AND name='SYSTEM'`).Scan(&preserved, &token))
		require.True(t, preserved)
		return token
	}
	require.Empty(t, check(20))
	ok, err := stores.CompareAndSwapCloudSubscription(ctx, "paid", original, next)
	require.NoError(t, err)
	require.True(t, ok)
	renewed := check(22)
	require.NotEmpty(t, renewed)
	next.Status = storepb.SubscriptionPayload_CANCELED
	ok, err = stores.CompareAndSwapCloudSubscription(ctx, "paid", original, next)
	require.NoError(t, err)
	require.False(t, ok)
	require.Equal(t, renewed, check(22))
}

func TestCloudLicenseExpiryWithoutWebhook(t *testing.T) {
	s, err := NewLicenseService(common.ReleaseModeDev, nil, true, "")
	require.NoError(t, err)
	s.config.PrivateKey, err = rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	s.config.PublicKey = &s.config.PrivateKey.PublicKey
	now := time.Now().Truncate(time.Second)
	for _, tc := range []struct {
		name   string
		end    time.Time
		cancel bool
		want   int32
	}{
		{"before reduction", now.Add(time.Hour), false, 20},
		{"reduction during grace", now.Add(-time.Hour), false, 14},
		{"canceled at term end", now.Add(-time.Hour), true, 10},
		{"renewal grace elapsed", now.Add(-25 * time.Hour), false, 10},
	} {
		t.Run(tc.name, func(t *testing.T) {
			end := timestamppb.New(tc.end)
			p := &storepb.SubscriptionPayload{
				Plan: storepb.SubscriptionPayload_CLOUD, Status: storepb.SubscriptionPayload_ACTIVE, StripeSubscriptionId: "sub_test",
				Seat: 20, PendingSeat: 14, ExpiresAt: end, CloudCancelAtPeriodEnd: tc.cancel,
				CloudOrder: &storepb.SubscriptionPayload_CloudOrder{EffectiveTime: end},
			}
			token, err := s.signLicense(stripeLicense("cloud", p))
			require.NoError(t, err)
			terms := s.ResolveSaaSLicense("cloud", token, true)
			require.Equal(t, tc.want, terms.Subscription.Seats)
			require.Equal(t, tc.want, CloudBillingSeats(p, now))
			require.False(t, terms.Manual)
			require.Equal(t, int32(10), s.ResolveSaaSLicense("other", token, true).Subscription.Seats)
		})
	}
	expired, err := s.CreateLicense(&LicenseParams{WorkspaceID: "cloud", Plan: "CLOUD", Seats: 20, ExpiresAt: now.Add(-time.Minute)})
	require.NoError(t, err)
	terms := s.ResolveSaaSLicense("cloud", expired, false)
	require.True(t, terms.Cloud)
	require.False(t, terms.Manual)
	require.Equal(t, int32(10), terms.Subscription.Seats)
}

func TestCloudBillingWithoutStoredLicense(t *testing.T) {
	ctx := t.Context()
	_, st, _ := testcontainer.NewMetadataDB(t)
	s, err := NewLicenseService(common.ReleaseModeDev, st, true, "")
	require.NoError(t, err)
	s.config.PrivateKey, err = rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	s.config.PublicKey = &s.config.PrivateKey.PublicKey
	for _, id := range []string{"paid", "legacy"} {
		_, err := st.CreateWorkspace(ctx, &store.WorkspaceMessage{ResourceID: id}, "admin@example.com")
		require.NoError(t, err)
	}
	p := &storepb.SubscriptionPayload{Plan: storepb.SubscriptionPayload_CLOUD, Status: storepb.SubscriptionPayload_ACTIVE, StripeSubscriptionId: "sub_test", Seat: 20, ExpiresAt: timestamppb.New(time.Now().Add(time.Hour))}
	legacy, err := s.CreateLicense(&LicenseParams{WorkspaceID: "legacy", Plan: "TEAM", Seats: 17})
	require.NoError(t, err)
	require.NoError(t, st.UpdateLicense(ctx, "legacy", legacy))
	_, err = st.UpsertSubscription(ctx, "legacy", p)
	require.NoError(t, err)
	check := func(want int32) {
		t.Helper()
		// A pre-upgrade replica writes only the billing record.
		before, err := st.UpsertSubscription(ctx, "paid", p)
		require.NoError(t, err)
		got, err := s.LoadEffectiveSubscription(ctx, "paid")
		require.NoError(t, err)
		require.Equal(t, want, got.Seats)
		after, err := st.GetSubscriptionByWorkspace(ctx, "paid")
		require.NoError(t, err)
		require.Equal(t, before.Etag, after.Etag)
	}
	check(20)
	setting, err := st.GetSystemSetting(ctx, "paid")
	require.NoError(t, err)
	require.Empty(t, setting.License)
	p.Seat = 25
	check(25)
	p.Status = storepb.SubscriptionPayload_CANCELED
	check(10)
	licensed, err := s.LoadEffectiveSubscription(ctx, "legacy")
	require.NoError(t, err)
	require.EqualValues(t, 17, licensed.Seats)
	other, err := st.GetSystemSetting(ctx, "legacy")
	require.NoError(t, err)
	require.Equal(t, legacy, other.License)
	expired, err := s.CreateLicense(&LicenseParams{WorkspaceID: "legacy", Plan: "TEAM", Seats: 17, ExpiresAt: time.Now().Add(-time.Hour)})
	require.NoError(t, err)
	require.NoError(t, st.UpdateLicense(ctx, "legacy", expired))
	sub, err := s.LoadEffectiveSubscription(ctx, "legacy")
	require.NoError(t, err)
	require.EqualValues(t, 20, sub.Seats)
}

func TestBillingOnlyRenewalAfterStripeLicenseExpiry(t *testing.T) {
	ctx := t.Context()
	_, st, _ := testcontainer.NewMetadataDB(t)
	s, err := NewLicenseService(common.ReleaseModeDev, st, true, "")
	require.NoError(t, err)
	s.config.PrivateKey, err = rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	s.config.PublicKey = &s.config.PrivateKey.PublicKey
	_, err = st.CreateWorkspace(ctx, &store.WorkspaceMessage{ResourceID: "renewed"}, "admin@example.com")
	require.NoError(t, err)
	p := &storepb.SubscriptionPayload{
		Plan: storepb.SubscriptionPayload_CLOUD, Status: storepb.SubscriptionPayload_ACTIVE,
		StripeSubscriptionId: "sub_test", Seat: 20, ExpiresAt: timestamppb.New(time.Now().Add(-25 * time.Hour)),
	}
	token, err := s.signLicense(stripeLicense("renewed", p))
	require.NoError(t, err)
	require.NoError(t, st.UpdateLicense(ctx, "renewed", token))
	p.ExpiresAt = timestamppb.New(time.Now().Add(time.Hour))
	_, err = st.UpsertSubscription(ctx, "renewed", p)
	require.NoError(t, err)
	sub, err := s.LoadEffectiveSubscription(ctx, "renewed")
	require.NoError(t, err)
	require.EqualValues(t, 20, sub.Seats)
	require.Nil(t, sub.ExpiresTime)
}

func TestLegacyLicenseClaims(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	for _, saas := range []bool{false, true} {
		ctx := t.Context()
		_, st, _ := testcontainer.NewMetadataDB(t)
		s, err := NewLicenseService(common.ReleaseModeDev, st, saas, "")
		require.NoError(t, err)
		s.config.PublicKey = &key.PublicKey
		for _, plan := range []string{"TEAM", "ENTERPRISE"} {
			_, err := st.CreateWorkspace(ctx, &store.WorkspaceMessage{ResourceID: plan}, "admin@example.com")
			require.NoError(t, err)
			// Use the original issuer's field names independently of the current Claims type.
			token := jwt.NewWithClaims(jwt.SigningMethodRS256, jwt.MapClaims{"aud": "bb.license", "iss": "bytebase", "plan": plan, "workspaceId": plan, "instanceCount": 3, "instance": 17, "seat": 23, "ha": true})
			token.Header["kid"] = "v1"
			signed, err := token.SignedString(key)
			require.NoError(t, err)
			require.NoError(t, s.StoreLicense(ctx, plan, signed))
			got, err := s.LoadEffectiveSubscription(ctx, plan)
			require.NoError(t, err)
			require.Equal(t, plan, got.Plan.String())
			require.True(t, got.Ha)
			require.Nil(t, got.ExpiresTime)
			policy, err := s.Entitlements(ctx, plan)
			require.NoError(t, err)
			require.Equal(t, 23, policy.UserLimit)
			require.Equal(t, 17, policy.InstanceLimit)
			require.Equal(t, 3, policy.ActivatedInstanceLimit)
		}
	}
}
