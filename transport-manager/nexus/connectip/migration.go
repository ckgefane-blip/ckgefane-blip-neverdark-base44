package connectip

import (
	"context"
	"errors"
	"net"

	quic "github.com/apernet/quic-go"
)

// CandidatePath holds a validated alternate socket on the existing QUIC
// connection. It supports migration, with one active sending path at a time.
type CandidatePath struct {
	path      *quic.Path
	transport *quic.Transport
}

// PreparePath probes a caller-owned socket before any switch. The caller must
// bind and protect it for the candidate network before passing it here.
func (c *Client) PreparePath(ctx context.Context, socket *net.UDPConn) (*CandidatePath, error) {
	if socket == nil {
		return nil, errors.New("candidate path needs a pre-bound UDP socket")
	}
	tr := &quic.Transport{Conn: socket, ConnectionIDLength: 8}
	path, err := c.conn.AddPath(tr)
	if err != nil {
		return nil, err
	}
	if err := path.Probe(ctx); err != nil {
		_ = path.Close()
		_ = tr.Close()
		return nil, err
	}
	return &CandidatePath{path: path, transport: tr}, nil
}

// Switch moves the same CONNECT-IP stream onto the validated path.
func (p *CandidatePath) Switch() error { return p.path.Switch() }

// Close releases a standby path. Close the connection before releasing the
// active path and leave the caller-owned UDP socket under caller control.
func (p *CandidatePath) Close() error {
	if err := p.path.Close(); err != nil {
		return err
	}
	return p.transport.Close()
}
