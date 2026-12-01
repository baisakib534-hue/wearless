package main

import (
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	protocol "github.com/baisakib534-hue/wearless/shared"
)

func TestTunnelRelaysUDP(t *testing.T) {
	udpListener, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer udpListener.Close()
	go func() {
		buf := make([]byte, 2048)
		for {
			n, from, err := udpListener.ReadFrom(buf)
			if err != nil {
				return
			}
			if _, err := udpListener.WriteTo(buf[:n], from); err != nil {
				return
			}
		}
	}()

	s := &server{key: "test-key", allowPrivate: true}
	mux := http.NewServeMux()
	mux.HandleFunc(protocol.HandshakePath, s.handleTunnel)
	httpServer := httptest.NewServer(mux)
	defer httpServer.Close()

	wsURL := "ws" + strings.TrimPrefix(httpServer.URL, "http") + protocol.HandshakePath
	header := http.Header{"Authorization": []string{"Bearer test-key"}}
	ws, _, err := websocket.DefaultDialer.Dial(wsURL, header)
	if err != nil {
		t.Fatal(err)
	}
	defer ws.Close()

	destination := udpListener.LocalAddr().(*net.UDPAddr)
	datagram := []byte("udp-echo-proof")
	payload := protocol.EncodeUdpPayload(netip.MustParseAddr("127.0.0.1"), uint16(destination.Port), datagram)
	if err := ws.WriteMessage(websocket.BinaryMessage, protocol.EncodeFrame(protocol.Frame{
		Version: protocol.ProtocolVersion, Type: protocol.FrameUdpSend, RequestID: 7, Payload: payload,
	})); err != nil {
		t.Fatal(err)
	}

	_ = ws.SetReadDeadline(time.Now().Add(2 * time.Second))
	_, response, err := ws.ReadMessage()
	if err != nil {
		t.Fatal(err)
	}
	frame, err := protocol.DecodeFrame(response)
	if err != nil {
		t.Fatal(err)
	}
	if frame.Type != protocol.FrameUdpData {
		t.Fatalf("frame type = %s, want %s", frame.Type, protocol.FrameUdpData)
	}
	ip, port, reply, err := protocol.DecodeUdpPayload(frame.Payload)
	if err != nil {
		t.Fatal(err)
	}
	if ip.String() != "127.0.0.1" || port != uint16(destination.Port) || string(reply) != string(datagram) {
		t.Fatalf("UDP reply = ip=%s port=%d data=%q", ip, port, reply)
	}
	if frame.RequestID != 7 {
		t.Fatalf("RequestID = %d, want 7", frame.RequestID)
	}
}

func TestTunnelRejectsPrivateUDPWhenPrivateEgressDisabled(t *testing.T) {
	s := &server{key: "test-key"}
	mux := http.NewServeMux()
	mux.HandleFunc(protocol.HandshakePath, s.handleTunnel)
	httpServer := httptest.NewServer(mux)
	defer httpServer.Close()

	wsURL := "ws" + strings.TrimPrefix(httpServer.URL, "http") + protocol.HandshakePath
	header := http.Header{"Authorization": []string{"Bearer test-key"}}
	ws, _, err := websocket.DefaultDialer.Dial(wsURL, header)
	if err != nil {
		t.Fatal(err)
	}
	defer ws.Close()

	payload := protocol.EncodeUdpPayload(netip.MustParseAddr("127.0.0.1"), 53, []byte("blocked"))
	if err := ws.WriteMessage(websocket.BinaryMessage, protocol.EncodeFrame(protocol.Frame{
		Version: protocol.ProtocolVersion, Type: protocol.FrameUdpSend, RequestID: 9, Payload: payload,
	})); err != nil {
		t.Fatal(err)
	}

	_ = ws.SetReadDeadline(time.Now().Add(2 * time.Second))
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
