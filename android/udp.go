package wearless

// UDP relay for the Android TUN data plane. Every gVisor UDP flow becomes
// its own tunnel PacketConn on its own authenticated WebSocket: the first
// write sends a UdpSend frame, replies arrive as UdpData frames.
import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/netip"
	"strconv"
	"sync"
	"time"

	"github.com/gorilla/websocket"

	M "github.com/xjasonlyu/tun2socks/v2/metadata"

	protocol "github.com/baisakib534-hue/wearless/shared"
)

func (p *wearlessProxy) DialUDP(metadata *M.Metadata) (net.PacketConn, error) {
	if metadata == nil {
		return nil, errors.New("wearless: nil UDP metadata")
	}
	if !metadata.DstIP.IsValid() || metadata.DstPort == 0 {
		return nil, errors.New("wearless: UDP destination address is invalid")
	}
	log.Printf("udp relay open for %s:%d", metadata.DstIP.String(), metadata.DstPort)
	return newTunnelPacketConn(context.Background(), p.config, metadata.DstIP, metadata.DstPort)
}
type udpAddr struct {
	ip   netip.Addr
	port uint16
}
func (a udpAddr) Network() string { return "wearless-udp" }
func (a udpAddr) String() string  { return net.JoinHostPort(a.ip.String(), strconv.Itoa(int(a.port))) }
type tunnelPacketConn struct {
	config        ProxyConfig
	destination   udpAddr
	ws            *websocket.Conn
	readMu        sync.Mutex
	writeMu       sync.Mutex
	closeMu       sync.Mutex
	closed        bool
	readDeadline  time.Time
	writeDeadline time.Time
}
func newTunnelPacketConn(ctx context.Context, config ProxyConfig, destinationIP netip.Addr, destinationPort uint16) (*tunnelPacketConn, error) {
	endpoint := normalizeEndpoint(config.Endpoint)
	header := http.Header{}
	header.Set("Authorization", "Bearer "+config.AuthKey)
	dialer := &websocket.Dialer{
		HandshakeTimeout: websocketHandshakeTimeout,
		NetDialContext:   protectDialContext(config.Protect),
	}
	ws, _, err := dialer.DialContext(ctx, endpoint, header)
	if err != nil {
		if ctx.Err() != nil {
			return nil, fmt.Errorf("wearless: UDP websocket dial %s failed: %w", safeEndpoint(endpoint), err)
		}
		select {
		case <-time.After(coldStartRetryDelay):
		case <-ctx.Done():
			return nil, fmt.Errorf("wearless: UDP websocket dial %s failed: %w", safeEndpoint(endpoint), err)
		}
		retryWS, _, retryErr := dialer.DialContext(ctx, endpoint, header)
		if retryErr != nil {
			return nil, fmt.Errorf("wearless: UDP websocket dial %s failed after retry: %w", safeEndpoint(endpoint), retryErr)
		}
		ws = retryWS
	}
	ws.SetReadLimit(int64(protocol.MaxFrame()))
	log.Printf("udp tunnel websocket ready for %s:%d", destinationIP.String(), destinationPort)
	return &tunnelPacketConn{
		config:      config,
		destination: udpAddr{ip: destinationIP, port: destinationPort},
		ws:          ws,
	}, nil
}
func (c *tunnelPacketConn) WriteTo(b []byte, addr net.Addr) (int, error) {
	if addr == nil {
		addr = c.destination
	}
	udp, ok := addr.(udpAddr)
	if !ok {
		if parsed, err := net.ResolveUDPAddr("udp", addr.String()); err == nil {
			if ip, parseErr := netip.ParseAddr(parsed.IP.String()); parseErr == nil {
				udp = udpAddr{ip: ip, port: uint16(parsed.Port)}
				ok = true
			}
		}
	}
	if !ok || !udp.ip.IsValid() || udp.port == 0 {
		return 0, fmt.Errorf("wearless: invalid UDP destination %v", addr)
	}
	payload := protocol.EncodeUdpPayload(udp.ip, udp.port, b)
	frame := protocol.Frame{
		Version:   protocol.ProtocolVersion,
		Type:      protocol.FrameUdpSend,
		RequestID: 1,
		Payload:   payload,
	}
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	if !c.writeDeadline.IsZero() {
		_ = c.ws.SetWriteDeadline(c.writeDeadline)
	} else {
		_ = c.ws.SetWriteDeadline(time.Now().Add(30 * time.Second))
	}
	if err := c.ws.WriteMessage(websocket.BinaryMessage, protocol.EncodeFrame(frame)); err != nil {
		return 0, err
	}
	log.Printf("udp relay sent %s:%d -> %s bytes=%d", c.destination.ip.String(), c.destination.port, udp.String(), len(b))
	return len(b), nil
}
func (c *tunnelPacketConn) ReadFrom(p []byte) (int, net.Addr, error) {
	c.readMu.Lock()
	defer c.readMu.Unlock()
	for {
		deadline := c.readDeadline
		if deadline.IsZero() {
			deadline = time.Now().Add(udpIdleTimeout)
		}
		_ = c.ws.SetReadDeadline(deadline)
		messageType, message, err := c.ws.ReadMessage()
		if err != nil {
			return 0, nil, err
		}
		if messageType != websocket.BinaryMessage {
			return 0, nil, fmt.Errorf("wearless: UDP downstream WebSocket type = %d, want binary", messageType)
		}
		frame, err := protocol.DecodeFrame(message)
		if err != nil {
			return 0, nil, err
		}
		if frame.Type != protocol.FrameUdpData {
			return 0, nil, fmt.Errorf("wearless: unexpected UDP downstream frame %s", frame.Type)
		}
		ip, port, datagram, err := protocol.DecodeUdpPayload(frame.Payload)
		if err != nil {
			return 0, nil, err
		}
		if len(datagram) > len(p) {
			return 0, nil, io.ErrShortBuffer
		}
		n := copy(p, datagram)
		replyIP := ip.String()
		log.Printf("udp relay got reply from %s:%d for %s:%d bytes=%d", replyIP, port, c.destination.ip.String(), c.destination.port, n)
		return n, udpAddr{ip: ip, port: port}, nil
	}
}
func (c *tunnelPacketConn) Close() error {
	c.closeMu.Lock()
	defer c.closeMu.Unlock()
	if c.closed {
		return nil
	}
	c.closed = true
	_ = c.ws.SetWriteDeadline(time.Now().Add(time.Second))
	_ = c.ws.WriteMessage(websocket.BinaryMessage, protocol.EncodeFrame(protocol.Frame{
		Version: protocol.ProtocolVersion,
		Type:    protocol.FrameClose,
	}))
	return c.ws.Close()
}
func (c *tunnelPacketConn) LocalAddr() net.Addr  { return udpAddr{} }
func (c *tunnelPacketConn) RemoteAddr() net.Addr { return c.destination }
func (c *tunnelPacketConn) SetDeadline(t time.Time) error {
	c.readDeadline = t
	c.writeDeadline = t
	return nil
}
func (c *tunnelPacketConn) SetReadDeadline(t time.Time) error  { c.readDeadline = t; return nil }
func (c *tunnelPacketConn) SetWriteDeadline(t time.Time) error { c.writeDeadline = t; return nil }