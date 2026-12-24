//nolint:revive
package db

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"io"
	"net"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/ssh"

	"github.com/bytebase/bytebase/backend/common/testcontainer"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
)

func newSSHClient(t *testing.T) *ssh.Client {
	t.Helper()
	sshServer := testcontainer.NewSSHServer(t)
	client, err := GetSSHClient(context.Background(), &storepb.DataSource{
		SshHost:       sshServer.GetHost(),
		SshPort:       sshServer.GetPort(),
		SshUser:       sshServer.GetUser(),
		SshPrivateKey: sshServer.GetPrivateKey(),
	})
	require.NoError(t, err)
	t.Cleanup(func() { _ = client.Close() })
	return client
}

// openTunnel returns a tunneled connection to a TCP server that runs handle
// on it, with the address the tunnel was asked to reach.
func openTunnel(t *testing.T, handle func(net.Conn)) (net.Conn, string) {
	t.Helper()
	addr := net.JoinHostPort(testcontainer.NewTCPServer(t, handle))
	conn, err := DialSSHTunnel(context.Background(), newSSHClient(t), "tcp", addr)
	require.NoError(t, err)
	t.Cleanup(func() { _ = conn.Close() })
	return conn, addr
}

func silent(net.Conn) {}

func echo(conn net.Conn) { _, _ = io.Copy(conn, conn) }

// within fails the test unless f returns in time, so a call the connection
// fails to interrupt reads as a failure rather than a hung test binary.
func within[T any](t *testing.T, timeout time.Duration, f func() T) T {
	t.Helper()
	done := make(chan T, 1)
	go func() { done <- f() }()
	select {
	case v := <-done:
		return v
	case <-time.After(timeout):
		require.FailNow(t, "the call was still blocked", "after %s", timeout)
		var zero T
		return zero
	}
}

func requireTimeout(t *testing.T, err error) {
	t.Helper()
	var netErr net.Error
	require.ErrorAs(t, err, &netErr)
	require.True(t, netErr.Timeout(), "want a timeout, got %v", err)
}

func TestGetSSHClientStopsWhenContextEnds(t *testing.T) {
	t.Parallel()
	// The server accepts the connection and never starts the handshake.
	host, port := testcontainer.NewTCPServer(t, silent)
	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()

	err := within(t, 10*time.Second, func() error {
		_, err := GetSSHClient(ctx, &storepb.DataSource{SshHost: host, SshPort: port, SshUser: "bytebase", SshPassword: "secret"})
		return err
	})
	require.ErrorIs(t, err, context.DeadlineExceeded)
}

func TestGetSSHClientVerifiesHostKey(t *testing.T) {
	t.Parallel()
	sshServer := testcontainer.NewSSHServer(t)
	hostKey := sshServer.GetHostKey()
	otherHostKey := testcontainer.NewSSHServer(t).GetHostKey()
	rsaKey, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	rsaPublicKey, err := ssh.NewPublicKey(&rsaKey.PublicKey)
	require.NoError(t, err)

	for name, tc := range map[string]struct {
		hostKey string
		wantErr string
	}{
		"not configured":             {hostKey: ""},
		"the server's key":           {hostKey: hostKey},
		"one of several keys":        {hostKey: otherHostKey + hostKey},
		"ssh-keyscan output":         {hostKey: "# bastion.example.com:22 SSH-2.0-OpenSSH_9.6\n[bastion.example.com]:2222 " + hostKey},
		"another key":                {hostKey: otherHostKey, wantErr: "does not match the SSH host key configured"},
		"a key of another algorithm": {hostKey: string(ssh.MarshalAuthorizedKey(rsaPublicKey)), wantErr: "no common algorithm for host key"},
		"not a key":                  {hostKey: "bastion.example.com", wantErr: "invalid SSH host key"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			client, err := GetSSHClient(context.Background(), &storepb.DataSource{
				SshHost:       sshServer.GetHost(),
				SshPort:       sshServer.GetPort(),
				SshUser:       sshServer.GetUser(),
				SshPrivateKey: sshServer.GetPrivateKey(),
				SshHostKey:    tc.hostKey,
			})
			if tc.wantErr != "" {
				require.ErrorContains(t, err, tc.wantErr)
				return
			}
			require.NoError(t, err)
			require.NoError(t, client.Close())
		})
	}
}

func TestVerifySSHHostKeyAcceptsRSASHA2(t *testing.T) {
	t.Parallel()
	rsaKey, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	publicKey, err := ssh.NewPublicKey(&rsaKey.PublicKey)
	require.NoError(t, err)

	config := &ssh.ClientConfig{}
	verifySSHHostKey(config, []ssh.PublicKey{publicKey})
	require.Equal(t, []string{ssh.KeyAlgoRSASHA256, ssh.KeyAlgoRSASHA512, ssh.KeyAlgoRSA}, config.HostKeyAlgorithms)
}

func TestParseSSHHostKeysRejectsUnusableInput(t *testing.T) {
	t.Parallel()
	hostKey := testcontainer.NewSSHServer(t).GetHostKey()
	for name, input := range map[string]string{
		"blank lines":          " \n\n",
		"only a comment":       "# bastion.example.com:22 SSH-2.0-OpenSSH_9.6",
		"a bad line":           "ssh-ed25519 truncated\n" + hostKey,
		"a revoked key":        "@revoked bastion.example.com " + hostKey,
		"a certificate issuer": "@cert-authority *.example.com " + hostKey,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			_, err := ParseSSHHostKeys(input)
			require.Error(t, err)
		})
	}
}

func TestSSHTunnelConnRelaysBothDirections(t *testing.T) {
	t.Parallel()
	conn, _ := openTunnel(t, echo)

	// Larger than the ssh channel window, so the relay has to keep pace in both directions.
	sent := make([]byte, 4<<20)
	_, err := rand.Read(sent)
	require.NoError(t, err)
	go func() { _, _ = conn.Write(sent) }()

	received := make([]byte, len(sent))
	err = within(t, 30*time.Second, func() error {
		_, err := io.ReadFull(conn, received)
		return err
	})
	require.NoError(t, err)
	require.Equal(t, sent, received)
}

func TestSSHTunnelConnReportsDialedAddress(t *testing.T) {
	t.Parallel()
	conn, addr := openTunnel(t, silent)

	require.Equal(t, "tcp", conn.RemoteAddr().Network())
	require.Equal(t, addr, conn.RemoteAddr().String())
}

func TestSSHTunnelConnReadDeadlineInterruptsBlockedRead(t *testing.T) {
	t.Parallel()
	conn, _ := openTunnel(t, echo)

	require.NoError(t, conn.SetReadDeadline(time.Now().Add(100*time.Millisecond)))
	err := within(t, 10*time.Second, func() error {
		_, err := conn.Read(make([]byte, 1))
		return err
	})
	requireTimeout(t, err)

	require.NoError(t, conn.SetReadDeadline(time.Time{}))
	_, err = conn.Write([]byte("ping"))
	require.NoError(t, err)
	reply := make([]byte, 4)
	_, err = io.ReadFull(conn, reply)
	require.NoError(t, err, "the connection must stay usable once the deadline is cleared")
	require.Equal(t, "ping", string(reply))
}

func TestSSHTunnelConnWriteDeadlineInterruptsBlockedWrite(t *testing.T) {
	t.Parallel()
	conn, _ := openTunnel(t, silent)

	require.NoError(t, conn.SetWriteDeadline(time.Now().Add(500*time.Millisecond)))
	chunk := make([]byte, 1<<20)
	err := within(t, 30*time.Second, func() error {
		// The peer never reads, so the write blocks once the buffers on the way to it fill up.
		for {
			if _, err := conn.Write(chunk); err != nil {
				return err
			}
		}
	})
	requireTimeout(t, err)
}

func TestSSHTunnelConnCloseInterruptsBlockedRead(t *testing.T) {
	t.Parallel()
	conn, _ := openTunnel(t, silent)

	readErr := make(chan error, 1)
	go func() {
		_, err := conn.Read(make([]byte, 1))
		readErr <- err
	}()
	require.NoError(t, conn.Close())
	require.Error(t, within(t, 10*time.Second, func() error { return <-readErr }))
}

func TestSSHTunnelConnCloseDeliversAcceptedWrites(t *testing.T) {
	t.Parallel()
	received := make(chan []byte, 1)
	conn, _ := openTunnel(t, func(conn net.Conn) {
		data, _ := io.ReadAll(conn)
		received <- data
	})

	sent := make([]byte, 256<<10)
	_, err := rand.Read(sent)
	require.NoError(t, err)
	_, err = conn.Write(sent)
	require.NoError(t, err)
	require.NoError(t, conn.Close())

	require.Equal(t, sent, within(t, 10*time.Second, func() []byte { return <-received }),
		"the peer must see every accepted byte, then the end of the stream")
}

func TestSSHTunnelConnReadsEOFWhenPeerCloses(t *testing.T) {
	t.Parallel()
	conn, _ := openTunnel(t, func(conn net.Conn) {
		_, _ = conn.Write([]byte("bye"))
		_ = conn.Close()
	})

	var data []byte
	err := within(t, 10*time.Second, func() (err error) {
		data, err = io.ReadAll(conn)
		return err
	})
	require.NoError(t, err)
	require.Equal(t, "bye", string(data))
}

func TestDialSSHTunnelReturnsWhenContextEnds(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := DialSSHTunnel(ctx, newSSHClient(t), "tcp", net.JoinHostPort(testcontainer.NewTCPServer(t, silent)))
	require.ErrorIs(t, err, context.Canceled)
}
