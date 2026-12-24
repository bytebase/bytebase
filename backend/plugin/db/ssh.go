//nolint:revive
package db

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/pkg/errors"
	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/agent"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
)

// sshConnectTimeout bounds reaching the SSH server and its handshake, which a
// caller whose context has no deadline would otherwise wait on forever.
const sshConnectTimeout = 30 * time.Second

// ParseSSHHostKeys reads the data source's ssh_host_key: one public key per line
// in authorized_keys or known_hosts format. Every line has to parse, because
// ssh.ParseAuthorizedKey silently skips the ones it can't read.
func ParseSSHHostKeys(hostKey string) ([]ssh.PublicKey, error) {
	var keys []ssh.PublicKey
	for line := range strings.Lines(hostKey) {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, _, _, _, err := ssh.ParseAuthorizedKey([]byte(line))
		if err != nil {
			return nil, errors.Wrapf(err, "invalid SSH host key %q", line)
		}
		keys = append(keys, key)
	}
	if len(keys) == 0 {
		return nil, errors.New("no SSH host key found")
	}
	return keys, nil
}

// verifySSHHostKey makes config accept only the given host keys. It also limits
// the handshake to their types, since a server with several host keys would
// otherwise be free to present one that isn't listed.
func verifySSHHostKey(config *ssh.ClientConfig, keys []ssh.PublicKey) {
	for _, key := range keys {
		if key.Type() == ssh.KeyAlgoRSA {
			config.HostKeyAlgorithms = append(config.HostKeyAlgorithms, ssh.KeyAlgoRSASHA256, ssh.KeyAlgoRSASHA512)
		}
		config.HostKeyAlgorithms = append(config.HostKeyAlgorithms, key.Type())
	}
	config.HostKeyCallback = func(_ string, _ net.Addr, presented ssh.PublicKey) error {
		if slices.ContainsFunc(keys, func(key ssh.PublicKey) bool {
			return bytes.Equal(key.Marshal(), presented.Marshal())
		}) {
			return nil
		}
		return errors.Errorf("the server presented the %s host key %s, which does not match the SSH host key configured for this data source", presented.Type(), ssh.FingerprintSHA256(presented))
	}
}

// GetSSHClient connects to the data source's SSH server. It gives up when ctx
// ends or after sshConnectTimeout.
func GetSSHClient(ctx context.Context, ds *storepb.DataSource) (*ssh.Client, error) {
	sshConfig := &ssh.ClientConfig{
		User:            ds.GetSshUser(),
		Auth:            []ssh.AuthMethod{},
		HostKeyCallback: ssh.InsecureIgnoreHostKey(),
	}
	if ds.GetSshHostKey() != "" {
		hostKeys, err := ParseSSHHostKeys(ds.GetSshHostKey())
		if err != nil {
			return nil, err
		}
		verifySSHHostKey(sshConfig, hostKeys)
	}
	if ds.GetSshPrivateKey() != "" {
		signer, err := ssh.ParsePrivateKey([]byte(ds.GetSshPrivateKey()))
		if err != nil {
			return nil, err
		}
		sshConfig.Auth = append(sshConfig.Auth, ssh.PublicKeys(signer))
	} else {
		// Users may use ssh-agent to store the private key with passphrase,
		// we will try to connect to the ssh-agent to get the private key.
		if conn, err := net.Dial("unix", os.Getenv("SSH_AUTH_SOCK")); err == nil {
			defer conn.Close()
			agentClient := agent.NewClient(conn)
			sshConfig.Auth = append(sshConfig.Auth, ssh.PublicKeysCallback(agentClient.Signers))
		}
	}
	// When there's a non empty password add the password AuthMethod.
	if ds.GetSshPassword() != "" {
		sshConfig.Auth = append(sshConfig.Auth, ssh.PasswordCallback(func() (string, error) {
			return ds.GetSshPassword(), nil
		}))
	}
	ctx, cancel := context.WithTimeout(ctx, sshConnectTimeout)
	defer cancel()
	addr := fmt.Sprintf("%s:%s", ds.GetSshHost(), ds.GetSshPort())
	var dialer net.Dialer
	conn, err := dialer.DialContext(ctx, "tcp", addr)
	if err != nil {
		return nil, err
	}
	// The handshake takes no context, so closing the connection stops it.
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	clientConn, channels, requests, err := ssh.NewClientConn(conn, addr, sshConfig)
	if !stop() {
		if err == nil {
			_ = clientConn.Close()
		}
		return nil, errors.Wrapf(ctx.Err(), "failed to connect to SSH server %s", addr)
	}
	if err != nil {
		return nil, err
	}
	return ssh.NewClient(clientConn, channels, requests), nil
}

// DialSSHTunnel dials addr through client. Unlike the ssh channel it wraps, the
// connection it returns honors deadlines and reports addr as its remote
// address. A driver needs both to stop a query whose context ended: pgx sets a
// deadline to release the blocked read, then dials RemoteAddr to send the
// cancel request.
func DialSSHTunnel(ctx context.Context, client *ssh.Client, network, addr string) (net.Conn, error) {
	channel, err := client.DialContext(ctx, network, addr)
	if err != nil {
		return nil, err
	}
	return newSSHTunnelConn(channel, sshTunnelAddr{network: network, address: addr}), nil
}

// sshTunnelFlushTimeout bounds how long Close waits for a peer that stopped
// reading to take the bytes Write already accepted.
const sshTunnelFlushTimeout = time.Second

// sshTunnelConn relays an ssh channel through a net.Pipe. The caller reads and
// writes the near end of the pipe, which is what supplies the deadlines.
type sshTunnelConn struct {
	net.Conn
	channel net.Conn
	remote  net.Addr

	// flushed is closed once the channel has every accepted write and is closed.
	flushed   chan struct{}
	closeOnce sync.Once
}

func newSSHTunnelConn(channel net.Conn, remote net.Addr) *sshTunnelConn {
	near, far := net.Pipe()
	c := &sshTunnelConn{Conn: near, channel: channel, remote: remote, flushed: make(chan struct{})}
	go func() {
		_, _ = io.Copy(far, channel)
		_ = far.Close()
	}()
	go func() {
		defer close(c.flushed)
		_, _ = io.Copy(channel, far)
		_ = far.Close()
		_ = channel.Close()
	}()
	return c
}

func (c *sshTunnelConn) LocalAddr() net.Addr  { return c.channel.LocalAddr() }
func (c *sshTunnelConn) RemoteAddr() net.Addr { return c.remote }

// Close closes the channel after the writes accepted so far, as closing a TCP
// socket still sends what is buffered.
func (c *sshTunnelConn) Close() error {
	c.closeOnce.Do(func() {
		_ = c.Conn.Close()
		timer := time.NewTimer(sshTunnelFlushTimeout)
		defer timer.Stop()
		select {
		case <-c.flushed:
		case <-timer.C:
			_ = c.channel.Close()
		}
	})
	return nil
}

type sshTunnelAddr struct{ network, address string }

func (a sshTunnelAddr) Network() string { return a.network }
func (a sshTunnelAddr) String() string  { return a.address }
