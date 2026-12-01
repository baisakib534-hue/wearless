package main

import (
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	protocol "github.com/baisakib534-hue/wearless/shared"
)

// startEchoServer returns a UDP echo listener and the port it listens on.
func startEchoServer(t *testing.T) (*net.UDPConn, uint16) {
	t.Helper()
	listener, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	go func() {
		buf := make([]byte, 2048)
		for {
			n, from, err := listener.ReadFrom(buf)
			if err != nil {
				return
			}
			if _, err := listener.WriteTo(buf[:n], from); err != nil {
				return
			}
		}
	}()
	return listener.(*net.UDPConn), uint16(listener.LocalAddr().(*net.UDPAddr).Port)
}

// startSilentServer returns a UDP listener that reads and drops every datagram:
// it never answers, which is what a quiet UDP peer looks like on the wire.
func startSilentServer(t *testing.T) (*net.UDPConn, uint16) {
	t.Helper()
	listener, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	go func() {
		buf := make([]byte, 2048)
		for {
			if _, _, err := listener.ReadFrom(buf); err != nil {
				return
			}
		}
	}()
	return listener.(*net.UDPConn), uint16(listener.LocalAddr().(*net.UDPAddr).Port)
}

// startGateway runs the real userspace gateway on localhost with private
// egress enabled, which is what lets the proof reach a loopback echo server.
func startGateway(t *testing.T, allowPrivate bool) (string, *server) {
	t.Helper()
	s := &server{key: "test-key", allowPrivate: allowPrivate}
	mux := http.NewServeMux()
	mux.HandleFunc(protocol.HandshakePath, s.handleTunnel)
	mux.HandleFunc("/health", s.handleHealth)
	mux.HandleFunc("/ready", s.handleReady)
	httpServer := httptest.NewServer(mux)
	t.Cleanup(httpServer.Close)
	return "ws" + strings.TrimPrefix(httpServer.URL, "http") + protocol.HandshakePath, s
}

func dialTunnel(t *testing.T, wsURL string) *websocket.Conn {
	t.Helper()
	ws, _, err := websocket.DefaultDialer.Dial(wsURL, http.Header{"Authorization": []string{"Bearer test-key"}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ws.Close() })
	ws.SetReadLimit(int64(protocol.MaxFrame()))
	return ws
}

func udpSend(t *testing.T, ws *websocket.Conn, requestID uint64, destIP string, destPort uint16, datagram []byte) {
	t.Helper()
	payload := protocol.EncodeUdpPayload(netip.MustParseAddr(destIP), destPort, datagram)
	if err := ws.WriteMessage(websocket.BinaryMessage, protocol.EncodeFrame(protocol.Frame{
		Version: protocol.ProtocolVersion, Type: protocol.FrameUdpSend, RequestID: requestID, Payload: payload,
	})); err != nil {
		t.Fatal(err)
	}
}

func readUDPData(t *testing.T, ws *websocket.Conn) protocol.Frame {
	t.Helper()
	_ = ws.SetReadDeadline(time.Now().Add(5 * time.Second))
	_, message, err := ws.ReadMessage()
	if err != nil {
		t.Fatal(err)
	}
	frame, err := protocol.DecodeFrame(message)
	if err != nil {
		t.Fatal(err)
	}
	if frame.Type != protocol.FrameUdpData {
		t.Fatalf("frame type = %s, want %s", frame.Type, protocol.FrameUdpData)
	}
	return frame
}

func TestTunnelRelaysUDP(t *testing.T) {
	echo, port := startEchoServer(t)
	_ = echo
	wsURL, _ := startGateway(t, true)
	ws := dialTunnel(t, wsURL)

	datagram := []byte("udp-echo-proof")
	udpSend(t, ws, 7, "127.0.0.1", port, datagram)
	frame := readUDPData(t, ws)
	ip, replyPort, reply, err := protocol.DecodeUdpPayload(frame.Payload)
	if err != nil {
		t.Fatal(err)
	}
	if ip.String() != "127.0.0.1" || replyPort != port || string(reply) != string(datagram) {
		t.Fatalf("UDP reply = ip=%s port=%d data=%q", ip, replyPort, reply)
	}
	if frame.RequestID != 7 {
		t.Fatalf("RequestID = %d, want 7", frame.RequestID)
	}
	if frame.Version != protocol.ProtocolVersion {
		t.Fatalf("reply version = %d, want %d", frame.Version, protocol.ProtocolVersion)
	}
}

func TestTunnelRejectsPrivateUDPWhenPrivateEgressDisabled(t *testing.T) {
	wsURL, _ := startGateway(t, false)
	ws := dialTunnel(t, wsURL)

	udpSend(t, ws, 9, "127.0.0.1", 53, []byte("blocked"))
	_ = ws.SetReadDeadline(time.Now().Add(5 * time.Second))
	_, response, err := ws.ReadMessage()
	if err != nil {
		t.Fatal(err)
	}
	frame, err := protocol.DecodeFrame(response)
	if err != nil {
		t.Fatal(err)
	}
	if frame.Type != protocol.FrameError {
		t.Fatalf("frame type = %s, want %s", frame.Type, protocol.FrameError)
	}
	if frame.RequestID != 9 {
		t.Fatalf("RequestID = %d, want 9", frame.RequestID)
	}
}

// One UDP datagram must never block other frames on the same WebSocket: every
// flow reads on its own goroutine, so DNS and QUIC style traffic multiplex
// concurrently while some peers stay silent.
func TestTunnelUDPFlowsMultiplexWithoutBlocking(t *testing.T) {
	echo, port := startEchoServer(t)
	_ = echo
	wsURL, _ := startGateway(t, true)
	ws := dialTunnel(t, wsURL)

	// The silent flow gets its own reader goroutine; it must not stop the
	// echoing flow from answering.
	silentListener, silentPort := startSilentServer(t)
	defer func() { _ = silentListener.Close() }() // never answers
	udpSend(t, ws, 12, "127.0.0.1", silentPort, []byte("no-reply-expected"))
	udpSend(t, ws, 13, "127.0.0.1", port, []byte("flow-request"))

	frame := readUDPData(t, ws)
	if frame.RequestID != 13 {
		t.Fatalf("reply RequestID = %d, want 13", frame.RequestID)
	}
	_, _, datagram, err := protocol.DecodeUdpPayload(frame.Payload)
	if err != nil {
		t.Fatal(err)
	}
	if string(datagram) != "flow-request" {
		t.Fatalf("reply datagram = %q, want flow-request", datagram)
	}
}

// The same requestID is a single flow: repeated writes keep flowing through
// the same socket instead of opening one socket per datagram.
func TestTunnelUDPSameFlowReusesSocket(t *testing.T) {
	echo, port := startEchoServer(t)
	_ = echo
	wsURL, gateway := startGateway(t, true)
	ws := dialTunnel(t, wsURL)

	for i := 0; i < 3; i++ {
		udpSend(t, ws, 21, "127.0.0.1", port, []byte("same-flow"))
		readUDPData(t, ws)
	}

	if got := gateway.udpFlowsTotal; got != 1 {
		t.Fatalf("udp_flows_total = %d, want 1 (one socket for three datagrams)", got)
	}
	if got := gateway.udpActive(); got != 1 {
		t.Fatalf("udp_flows_active = %d, want 1", got)
	}
}

// A legacy version 1 TCP client must still work unchanged: v1 CONNECT frames
// are accepted, and only v2 UDP frames need the new protocol version.
func TestTunnelAcceptsLegacyVersionOneTCPClient(t *testing.T) {
	echoTCP, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer echoTCP.Close()
	go func() {
		conn, err := echoTCP.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		buf := make([]byte, 64)
		n, _ := conn.Read(buf)
		_, _ = conn.Write(buf[:n])
	}()

	wsURL, _ := startGateway(t, true)
	ws := dialTunnel(t, wsURL)

	connectFrame := protocol.EncodeFrame(protocol.Frame{Version: protocol.MinProtocolVersion, Type: protocol.FrameConnectRequest, RequestID: 1, Payload: []byte(echoTCP.Addr().String())})
	connectFrame[0] = protocol.MinProtocolVersion
	if err := ws.WriteMessage(websocket.BinaryMessage, connectFrame); err != nil {
		t.Fatal(err)
	}
	_ = ws.SetReadDeadline(time.Now().Add(5 * time.Second))
	_, message, err := ws.ReadMessage()
	if err != nil {
		t.Fatal(err)
	}
	frame, err := protocol.DecodeFrame(message)
	if err != nil {
		t.Fatal(err)
	}
	if frame.Type != protocol.FrameConnectResponse || len(frame.Payload) != 0 {
		t.Fatalf("legacy CONNECT response = %s %q", frame.Type, frame.Payload)
	}

	dataFrame := protocol.EncodeFrame(protocol.Frame{Version: protocol.MinProtocolVersion, Type: protocol.FrameData, RequestID: 1, Payload: []byte("legacy-ping")})
	dataFrame[0] = protocol.MinProtocolVersion
	if err := ws.WriteMessage(websocket.BinaryMessage, dataFrame); err != nil {
		t.Fatal(err)
	}
	_ = ws.SetReadDeadline(time.Now().Add(5 * time.Second))
	_, message, err = ws.ReadMessage()
	if err != nil {
		t.Fatal(err)
	}
	frame, err = protocol.DecodeFrame(message)
	if err != nil {
		t.Fatal(err)
	}
	if frame.Type != protocol.FrameData || string(frame.Payload) != "legacy-ping" {
		t.Fatalf("legacy DATA response = %s %q", frame.Type, frame.Payload)
	}
}

// Closing the WebSocket must close every relaying UDP socket: the /ready
// gauge is the observable authority for that cleanup.
func TestTunnelUDPFlowsDroppedWhenWebSocketCloses(t *testing.T) {
	echo, port := startEchoServer(t)
	_ = echo
	wsURL, gateway := startGateway(t, true)

	ws, _, err := websocket.DefaultDialer.Dial(wsURL, http.Header{"Authorization": []string{"Bearer test-key"}})
	if err != nil {
		t.Fatal(err)
	}
	ws.SetReadLimit(int64(protocol.MaxFrame()))
	udpSend(t, ws, 31, "127.0.0.1", port, []byte("closing"))
	readUDPData(t, ws)
	if got := gateway.udpActive(); got != 1 {
		t.Fatalf("udp_flows_active = %d while flow open, want 1", got)
	}

	if err := ws.Close(); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if gateway.udpActive() == 0 {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if got := gateway.udpActive(); got != 0 {
		t.Fatalf("udp_flows_active = %d after WebSocket close, want 0", got)
	}
	if got := gateway.udpFlowsTotal; got != 1 {
		t.Fatalf("udp_flows_total = %d, want 1", got)
	}
}

// /ready reports the live UDP flow gauge so operators can see relays happen.
func TestReadyReportsUDPFlowGauge(t *testing.T) {
	echo, port := startEchoServer(t)
	_ = echo
	wsURL, s := startGateway(t, true)
	mux := http.NewServeMux()
	mux.HandleFunc("/ready", s.handleReady)
	httpServer := httptest.NewServer(mux)
	defer httpServer.Close()
	ws := dialTunnel(t, wsURL)

	request, err := http.NewRequest(http.MethodGet, httpServer.URL+"/ready", nil)
	if err != nil {
		t.Fatal(err)
	}
	before, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer before.Body.Close()
	_ = before

	udpSend(t, ws, 41, "127.0.0.1", port, []byte("gauge"))
	readUDPData(t, ws)

	response, err := http.Get(httpServer.URL + "/ready")
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		t.Fatalf("ready status = %d, want 200", response.StatusCode)
	}
	body := make([]byte, 128)
	n, _ := response.Body.Read(body)
	text := string(body[:n])
	if !strings.Contains(text, "udp_flows_active=1") {
		t.Fatalf("ready body = %q, want udp_flows_active=1", text)
	}
	fields := strings.Fields(text)
	if len(fields) < 2 || fields[0] != "ready" {
		t.Fatalf("ready body = %q, want leading ready token", text)
	}
	_ = strconv.Itoa(len(fields))
}
