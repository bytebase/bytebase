package store

import (
	"context"

	"github.com/pkg/errors"
	"google.golang.org/protobuf/encoding/protojson"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
)

// SignalChannel is the PostgreSQL NOTIFY channel for HA coordination.
const SignalChannel = "bytebase_signal"

// SendSignals sends notifications to the bytebase_signal channel.
func (s *Store) SendSignals(ctx context.Context, signals ...*storepb.Signal) error {
	if len(signals) == 0 {
		return nil
	}
	payloads := make([]string, 0, len(signals))
	for _, signal := range signals {
		payload, err := protojson.Marshal(signal)
		if err != nil {
			return errors.Wrap(err, "failed to marshal signal payload")
		}
		payloads = append(payloads, string(payload))
	}
	_, err := s.GetDB().ExecContext(ctx, "SELECT pg_notify($1, payload) FROM unnest($2::TEXT[]) AS payload", SignalChannel, payloads)
	return errors.Wrap(err, "failed to send signals")
}
