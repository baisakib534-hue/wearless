package main

import (
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/netip"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gorilla/websocket"

	protocol "github.com/baisakib534-hue/wearless/shared"
)

const readHeaderTimeout = 15 * time.Second

// UDP flow tuning. The node never blocks the tunnel connection while a UDP
// peer is silent: each flow reads on its own goroutine under its own deadline,
// so DNS, QUIC and TCP traffic multiplex concurrently on one WebSocket.
const (
	udpIdleTimeout     = 90 * time.Second
	udpSweepInterval   = 30 * time.Second
	udpMaxFlowsPerConn = 512
)

var upgrader = websocket.Upgrader{
	ReadBufferSize:  32 * 1024,
	WriteBufferSize: 32 * 1024,
	CheckOrigin:     func(*http.Request) bool { return true },
}

type server struct {
	key           string
	allowedHosts  map[string]struct{}
	allowPrivate  bool
	activeConns   int64
	activeMu      sync.Mutex
	totalConns    uint64
	totalMu       sync.Mutex
	udpFlowsTotal uint64
	udpFlowActive atomic.Int64
	closeMu       sync.Mutex
}

func (s *server) isAllowedIP(ip net.IP) bool {
	if ip == nil {
		return false
	}
	for host := range s.allowedHosts {
		ips, err := net.LookupIP(host)
		if err != nil {
			continue
		}
		for _, resolved := range ips {
			if resolved.Equal(ip) {
				return true
			}
		}
	}
	return false
}

func (s *server) active() int64 {
	s.activeMu.Lock()
	defer s.activeMu.Unlock()
	return s.activeConns
}

func (s *server) incActive() {
	s.activeMu.Lock()
	s.activeConns++
	s.activeMu.Unlock()
}

func (s *server) decActive() {
	s.activeMu.Lock()
	s.activeConns--
	s.activeMu.Unlock()
}

func (s *server) incTotal() uint64 {
	s.totalMu.Lock()
	s.totalConns++
	n := s.totalConns
	s.totalMu.Unlock()
	return n
}

func (s *server) incUDPFlows() uint64 {
	s.totalMu.Lock()
	s.udpFlowsTotal++
	n := s.udpFlowsTotal
	s.totalMu.Unlock()
	s.udpFlowActive.Add(1)
	return n
}

func (s *server) decUDPFlows() { s.udpFlowActive.Add(-1) }

func (s *server) udpActive() int64 { return s.udpFlowActive.Load() }

func (s *server) authenticate(r *http.Request) error {
	if s.key == "" {
		return errors.New("server key is not configured")
	}
	auth := r.Header.Get("Authorization")
	token := strings.TrimSpace(strings.TrimPrefix(auth, "Bearer "))
	if token == "" {
		token = strings.TrimSpace(r.Header.Get("X-Wearless-Key"))
	}
	if token != s.key {
		return errors.New("invalid node key")
	}
	return nil
}

func (s *server) authorizeAddress(address string) (string, error) {
	host, portText, err := net.SplitHostPort(address)
	if err != nil {
		return "", fmt.Errorf("invalid CONNECT address %q: %w", address, err)
	}
	port, err := strconv.Atoi(portText)
	if err != nil || port < 1 || port > 65535 {
		return "", fmt.Errorf("invalid CONNECT port %q", portText)
	}
	host = strings.TrimSpace(host)
	if host == "" {
		return "", errors.New("empty CONNECT host")
	}
	if len(s.allowedHosts) > 0 {
		if _, ok := s.allowedHosts[strings.ToLower(host)]; !ok {
			ip := net.ParseIP(host)
			if ip == nil || !s.isAllowedIP(ip) {
				return "", fmt.Errorf("host not allowed: %s", host)
			}
		}
		return net.JoinHostPort(host, portText), nil
	}
	if !s.allowPrivate {
		ip := net.ParseIP(host)
		if ip == nil {
			ips, err := net.LookupIP(host)
			if err != nil || len(ips) == 0 {
				return "", fmt.Errorf("CONNECT host does not resolve: %s", host)
			}
			ip = ips[0]
		}
		if ip == nil || ip.IsLoopback() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() ||
			ip.IsMulticast() || ip.IsUnspecified() || ip.IsPrivate() {
			return "", fmt.Errorf("private or invalid CONNECT host rejected: %s", host)
		}
	}
	return net.JoinHostPort(host, portText), nil
}

func (s *server) handleHealth(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = io.WriteString(w, "ok\n")
}

func (s *server) handleReady(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	if s.key == "" {
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = io.WriteString(w, "not ready: WEARLESS_NODE_KEY is empty\n")
		return
	}
	w.WriteHeader(http.StatusOK)
	_, _ = fmt.Fprintf(w, "ready active=%d total=%d udp_flows_active=%d udp_flows_total=%d\n", s.active(), s.totalConns, s.udpActive(), s.udpFlowsTotal)
}

func (s *server) handleTunnel(w http.ResponseWriter, r *http.Request) {
	if err := s.authenticate(r); err != nil {
		log.Printf("auth failed remote=%s: %v", r.RemoteAddr, err)
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	conn, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		log.Printf("websocket upgrade failed remote=%s: %v", r.RemoteAddr, err)
		return
	}
	defer conn.Close()

	if err := s.runConnection(conn); err != nil {
		var closeErr *websocket.CloseError
		if !errors.As(err, &closeErr) {
			log.Printf("tunnel ended remote=%s: %v", r.RemoteAddr, err)
		}
	}
}

// udpFlow is one relaying UDP socket on the node side. App datagrams are
// written here; replies come back through a dedicated reader goroutine.
type udpFlow struct {
	requestID   uint64
	destination *net.UDPAddr
	conn        *net.UDPConn
	closed      atomic.Bool
	lastActive  atomic.Int64
	rxDatagrams atomic.Uint64
	rxBytes     atomic.Uint64
}

func (f *udpFlow) touch() { f.lastActive.Store(time.Now().UnixNano()) }

func (f *udpFlow) idleFor() time.Duration {
	return time.Since(time.Unix(0, f.lastActive.Load()))
}

// udpSession multiplexes every UDP flow of one authenticated WebSocket.
type udpSession struct {
	server    *server
	conn      *websocket.Conn
	writeMu   sync.Mutex
	mu        sync.Mutex
	flows     map[uint64]*udpFlow
	closeOnce sync.Once
	done      chan struct{}
}

func newUDPSession(s *server, conn *websocket.Conn) *udpSession {
	return &udpSession{
		server: s,
		conn:   conn,
		flows:  make(map[uint64]*udpFlow),
		done:   make(chan struct{}),
	}
}

func (u *udpSession) writeFrame(frame protocol.Frame) error {
	u.writeMu.Lock()
	defer u.writeMu.Unlock()
	_ = u.conn.SetWriteDeadline(time.Now().Add(30 * time.Second))
	return u.conn.WriteMessage(websocket.BinaryMessage, protocol.EncodeFrame(frame))
}

func (u *udpSession) getFlow(requestID uint64, ip net.IP, port uint16) (*udpFlow, error) {
	u.mu.Lock()
	if existing, ok := u.flows[requestID]; ok {
		u.mu.Unlock()
		return existing, nil
	}
	if len(u.flows) >= udpMaxFlowsPerConn {
		u.mu.Unlock()
		return nil, fmt.Errorf("too many concurrent UDP flows on this connection (max %d)", udpMaxFlowsPerConn)
	}
	destination := &net.UDPAddr{IP: ip, Port: int(port)}
	conn, err := net.DialUDP("udp", nil, destination)
	if err != nil {
		u.mu.Unlock()
		return nil, err
	}
	flow := &udpFlow{requestID: requestID, destination: destination, conn: conn}
	flow.touch()
	u.flows[requestID] = flow
	u.mu.Unlock()
	u.server.incUDPFlows()
	go u.readFlow(flow)
	log.Printf("udp flow open id=%d destination=%s", requestID, destination)
	return flow, nil
}

func (u *udpSession) dropFlow(requestID uint64) {
	u.mu.Lock()
	flow, ok := u.flows[requestID]
	if ok {
		delete(u.flows, requestID)
	}
	u.mu.Unlock()
	if ok && flow.closed.Swap(true) == false {
		_ = flow.conn.Close()
		u.server.decUDPFlows()
		log.Printf("udp flow closed id=%d destination=%s rx_datagrams=%d rx_bytes=%d", requestID, flow.destination, flow.rxDatagrams.Load(), flow.rxBytes.Load())
	}
}

func (u *udpSession) readFlow(flow *udpFlow) {
	defer u.dropFlow(flow.requestID)
	buf := make([]byte, protocol.MaxFrame())
	for {
		_ = flow.conn.SetReadDeadline(time.Now().Add(udpIdleTimeout))
		n, err := flow.conn.Read(buf)
		if n > 0 {
			flow.touch()
			flow.rxDatagrams.Add(1)
			flow.rxBytes.Add(uint64(n))
			datagram := make([]byte, n)
			copy(datagram, buf[:n])
			ip, _ := netip.ParseAddr(flow.destination.IP.String())
			if writeErr := u.writeFrame(protocol.Frame{
				Version:   protocol.ProtocolVersion,
				Type:      protocol.FrameUdpData,
				RequestID: flow.requestID,
				Payload:   protocol.EncodeUdpPayload(ip, uint16(flow.destination.Port), datagram),
			}); writeErr != nil {
				return
			}
		}
		if err != nil {
			var netErr net.Error
			if errors.As(err, &netErr) && netErr.Timeout() {
				log.Printf("udp flow idle timeout id=%d destination=%s idle=%s", flow.requestID, flow.destination, udpIdleTimeout)
			}
			return
		}
	}
}

func (u *udpSession) sweepIdleFlows() {
	u.mu.Lock()
	stale := make([]uint64, 0, len(u.flows))
	for requestID, flow := range u.flows {
		if flow.idleFor() > udpIdleTimeout {
			stale = append(stale, requestID)
		}
	}
	u.mu.Unlock()
	for _, requestID := range stale {
		u.dropFlow(requestID)
	}
}

func (u *udpSession) startSweeper() {
	go func() {
		ticker := time.NewTicker(udpSweepInterval)
		defer ticker.Stop()
		for {
			select {
			case <-u.done:
				return
			case <-ticker.C:
				u.sweepIdleFlows()
			}
		}
	}()
}

func (u *udpSession) close() {
	u.closeOnce.Do(func() {
		close(u.done)
		u.mu.Lock()
		requestIDs := make([]uint64, 0, len(u.flows))
		for requestID := range u.flows {
			requestIDs = append(requestIDs, requestID)
		}
		u.mu.Unlock()
		for _, requestID := range requestIDs {
			u.dropFlow(requestID)
		}
	})
}

func (s *server) runConnection(conn *websocket.Conn) error {
	conn.SetReadLimit(int64(protocol.MaxFrame()))
	var connectionID uint64
	var downstream net.Conn
	udp := newUDPSession(s, conn)
	udp.startSweeper()
	defer udp.close()

	for {
		messageType, message, err := conn.ReadMessage()
		if err != nil {
			if errors.Is(err, io.EOF) || websocket.IsCloseError(err, websocket.CloseNormalClosure, websocket.CloseGoingAway) {
				return nil
			}
			return err
		}
		if messageType != websocket.BinaryMessage {
			return fmt.Errorf("expected binary WebSocket message, got type %d", messageType)
		}
		frame, err := protocol.DecodeFrame(message)
		if err != nil {
			return err
		}
		if frame.Version < protocol.ProtocolVersion {
			log.Printf("legacy protocol frame version=%d type=%s remote=%s", frame.Version, frame.Type, conn.RemoteAddr())
		}

		switch frame.Type {
		case protocol.FrameConnectRequest:
			if downstream != nil {
				return errors.New("CONNECT_REQUEST after connection already established")
			}
			address := string(frame.Payload)
			authorized, err := s.authorizeAddress(address)
			if err != nil {
				_ = writeFrame(conn, protocol.Frame{Version: protocol.ProtocolVersion, Type: protocol.FrameError, RequestID: frame.RequestID, Payload: []byte(err.Error())})
				return err
			}
			downstream, err = net.DialTimeout("tcp", authorized, 10*time.Second)
			if err != nil {
				_ = writeFrame(conn, protocol.Frame{Version: protocol.ProtocolVersion, Type: protocol.FrameConnectResponse, RequestID: frame.RequestID, Payload: []byte("ERROR " + err.Error())})
				return fmt.Errorf("CONNECT %s failed: %w", authorized, err)
			}
			connectionID = s.incTotal()
			s.incActive()
			log.Printf("connected id=%d remote=%s destination=%s", connectionID, conn.RemoteAddr().String(), authorized)
			if err := writeFrame(conn, protocol.Frame{Version: protocol.ProtocolVersion, Type: protocol.FrameConnectResponse, RequestID: frame.RequestID}); err != nil {
				s.closeDownstream(downstream, &connectionID)
				return err
			}
			go s.copyDownstream(conn, downstream, connectionID, udp)

		case protocol.FrameData:
			if downstream == nil {
				return errors.New("DATA before CONNECT_REQUEST")
			}
			if len(frame.Payload) == 0 {
				return errors.New("DATA frame has empty payload")
			}
			if _, err := downstream.Write(frame.Payload); err != nil {
				return fmt.Errorf("downstream write failed: %w", err)
			}

		case protocol.FrameUdpSend:
			ip, port, datagram, err := protocol.DecodeUdpPayload(frame.Payload)
			if err != nil {
				_ = writeFrame(conn, protocol.Frame{Version: protocol.ProtocolVersion, Type: protocol.FrameError, RequestID: frame.RequestID, Payload: []byte(err.Error())})
				return err
			}
			if !ip.IsValid() || port == 0 {
				_ = writeFrame(conn, protocol.Frame{Version: protocol.ProtocolVersion, Type: protocol.FrameError, RequestID: frame.RequestID, Payload: []byte(fmt.Sprintf("invalid UDP destination %s:%d", ip, port))})
				return fmt.Errorf("invalid UDP destination %s:%d", ip, port)
			}
			udpIP := net.IP(ip.AsSlice())
			if !s.udpAllowed(udpIP) {
				_ = writeFrame(conn, protocol.Frame{Version: protocol.ProtocolVersion, Type: protocol.FrameError, RequestID: frame.RequestID, Payload: []byte("private or invalid UDP destination rejected")})
				return fmt.Errorf("private or invalid UDP destination rejected: %s:%d", ip, port)
			}
			if len(datagram) == 0 {
				continue
			}
			flow, err := udp.getFlow(frame.RequestID, udpIP, port)
			if err != nil {
				_ = writeFrame(conn, protocol.Frame{Version: protocol.ProtocolVersion, Type: protocol.FrameError, RequestID: frame.RequestID, Payload: []byte(err.Error())})
				return fmt.Errorf("UDP flow setup to %s:%d failed: %w", ip, port, err)
			}
			_ = flow.conn.SetWriteDeadline(time.Now().Add(udpIdleTimeout))
			if _, err := flow.conn.Write(datagram); err != nil {
				udp.dropFlow(frame.RequestID)
				_ = writeFrame(conn, protocol.Frame{Version: protocol.ProtocolVersion, Type: protocol.FrameError, RequestID: frame.RequestID, Payload: []byte(err.Error())})
				return fmt.Errorf("UDP write to %s:%d failed: %w", ip, port, err)
			}
			flow.touch()

		case protocol.FramePing:
			if err := udp.writeFrame(protocol.Frame{Version: protocol.ProtocolVersion, Type: protocol.FramePong, RequestID: frame.RequestID, Payload: frame.Payload}); err != nil {
				return err
			}

		case protocol.FrameClose:
			s.closeDownstream(downstream, &connectionID)
			downstream = nil
			udp.close()
			_ = conn.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(websocket.CloseNormalClosure, ""), time.Now().Add(time.Second))
			return nil

		default:
			return fmt.Errorf("unexpected frame type %s", frame.Type)
		}
	}
}

func (s *server) udpAllowed(ip net.IP) bool {
	if ip == nil {
		return false
	}
	if len(s.allowedHosts) > 0 {
		return s.isAllowedIP(ip)
	}
	if s.allowPrivate {
		return true
	}
	return !(ip.IsLoopback() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() ||
		ip.IsMulticast() || ip.IsUnspecified() || ip.IsPrivate())
}

func (s *server) copyDownstream(ws *websocket.Conn, downstream net.Conn, connectionID uint64, udp *udpSession) {
	defer s.closeDownstream(downstream, &connectionID)
	buf := make([]byte, 24*1024)
	for {
		n, err := downstream.Read(buf)
		if n > 0 {
			payload := make([]byte, n)
			copy(payload, buf[:n])
			frame := protocol.Frame{Version: protocol.ProtocolVersion, Type: protocol.FrameData, RequestID: connectionID, Payload: payload}
			if writeErr := udp.writeFrame(frame); writeErr != nil {
				return
			}
		}
		if err != nil {
			return
		}
	}
}

func (s *server) closeDownstream(conn net.Conn, connectionID *uint64) {
	if conn == nil {
		return
	}
	s.closeMu.Lock()
	defer s.closeMu.Unlock()
	if connectionID == nil || *connectionID == 0 {
		return
	}
	_ = conn.Close()
	s.decActive()
	*connectionID = 0
}

func writeFrame(conn *websocket.Conn, frame protocol.Frame) error {
	_ = conn.SetWriteDeadline(time.Now().Add(30 * time.Second))
	return conn.WriteMessage(websocket.BinaryMessage, protocol.EncodeFrame(frame))
}

func envFlag(name string) bool {
	value := strings.ToLower(strings.TrimSpace(os.Getenv(name)))
	return value == "1" || value == "true" || value == "yes"
}

func main() {
	log.SetFlags(log.LstdFlags | log.LUTC | log.Lmicroseconds)
	port := strings.TrimSpace(os.Getenv("PORT"))
	if port == "" {
		port = "8080"
	}
	key := os.Getenv("WEARLESS_NODE_KEY")
	allowedHosts := map[string]struct{}{}
	if raw := strings.TrimSpace(os.Getenv("WEARLESS_ALLOWED_HOSTS")); raw != "" {
		for _, rawHost := range strings.Split(raw, ",") {
			host := strings.ToLower(strings.TrimSpace(rawHost))
			if host != "" {
				allowedHosts[host] = struct{}{}
			}
		}
	}
	s := &server{
		key:          key,
		allowedHosts: allowedHosts,
		allowPrivate: envFlag("WEARLESS_EGRESS_ALLOW_PRIVATE"),
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/health", s.handleHealth)
	mux.HandleFunc("/ready", s.handleReady)
	mux.HandleFunc(protocol.HandshakePath, s.handleTunnel)

	server := &http.Server{
		Addr:              ":" + port,
		Handler:           mux,
		ReadHeaderTimeout: readHeaderTimeout,
	}
	log.Printf("userspace gateway listening port=%s allowed_hosts=%d private_egress=%t protocol_versions=%d-%d", port, len(allowedHosts), s.allowPrivate, protocol.MinProtocolVersion, protocol.ProtocolVersion)
	if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Fatalf("userspace gateway failed: %v", err)
	}
}
