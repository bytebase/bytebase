//nolint:revive
package common

import "connectrpc.com/connect/v2"

// HookedStream runs a hook on the messages of a call. A server interceptor runs
// before the request is decoded, so it reads messages by passing one of these to
// the next handler. An error from a hook is returned in place of the message.
type HookedStream struct {
	connect.ServerStream
	// OnReceive runs after a message is received.
	OnReceive func(msg any) error
	// OnSend runs before a message is sent.
	OnSend func(msg any) error
}

// Receive implements [connect.ServerStream].
func (s *HookedStream) Receive(msg any) error {
	if err := s.ServerStream.Receive(msg); err != nil {
		return err
	}
	if s.OnReceive == nil {
		return nil
	}
	return s.OnReceive(msg)
}

// Send implements [connect.ServerStream].
func (s *HookedStream) Send(msg any) error {
	if s.OnSend != nil {
		if err := s.OnSend(msg); err != nil {
			return err
		}
	}
	return s.ServerStream.Send(msg)
}
