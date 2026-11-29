package main

import (
	"bufio"
	"crypto/sha256"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"sync"
	"time"

	"github.com/gorilla/websocket"

	protocol "github.com/baisakib534-hue/wearless/shared"
)

type tunnelNetConn struct {
	ws       *websocket.Conn
	readMu   sync.Mutex
	readBuf  []byte
	writeMu  sync.Mutex
	deadline time.Time
}

func (c *tunnelNetConn) Read(b []byte) (int, error) {
	c.readMu.Lock()
	defer c.readMu.Unlock()
	if len(c.readBuf) > 0 {
		n := copy(b, c.readBuf)
		c.readBuf = c.readBuf[n:]
		return n, nil
	}
	c.ws.SetReadDeadline(c.deadline)
	messageType, message, err := c.ws.ReadMessage()
	if err != nil {
		return 0, err
	}
	frame, err := protocol.DecodeFrame(message)
	if err != nil {
		return 0, err
	}
	if messageType != websocket.BinaryMessage || frame.Type != protocol.FrameData {
		return 0, fmt.Errorf("unexpected WebSocket frame type=%d protocol=%s", messageType, frame.Type)
	}
	n := copy(b, frame.Payload)
	c.readBuf = append(c.readBuf[len(c.readBuf):], frame.Payload[n:]...)
	return n, nil
}

func (c *tunnelNetConn) Write(b []byte) (int, error) {
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	c.ws.SetWriteDeadline(c.deadline)
	frame := protocol.Frame{Version: protocol.ProtocolVersion, Type: protocol.FrameData, Payload: append([]byte(nil), b...)}
	if err := c.ws.WriteMessage(websocket.BinaryMessage, protocol.EncodeFrame(frame)); err != nil {
		return 0, err
	}
	return len(b), nil
}

func (c *tunnelNetConn) Close() error {
	return c.ws.Close()
}

func (c *tunnelNetConn) LocalAddr() net.Addr  { return addr("wearless-proof-local") }
func (c *tunnelNetConn) RemoteAddr() net.Addr { return addr("wearless-proof-remote") }
func (c *tunnelNetConn) SetDeadline(t time.Time) error {
	c.deadline = t
	return nil
}
func (c *tunnelNetConn) SetReadDeadline(t time.Time) error  { c.deadline = t; return nil }
func (c *tunnelNetConn) SetWriteDeadline(t time.Time) error { c.deadline = t; return nil }

type addr string

func (a addr) Network() string { return "wearless" }
func (a addr) String() string  { return string(a) }

func connect(host string) (*tunnelNetConn, time.Duration, error) {
	endpoint := os.Getenv("WEARLESS_ENDPOINT")
	if endpoint == "" {
		endpoint = "wss://wearless-node-test.onrender.com/wearless/v1"
	}
	key := os.Getenv("WEARLESS_NODE_KEY")
	if key == "" {
		return nil, 0, errors.New("WEARLESS_NODE_KEY is required")
	}
	header := http.Header{"Authorization": []string{"Bearer " + key}}
	ws, response, err := websocket.DefaultDialer.Dial(endpoint, header)
	if err != nil {
		if response != nil {
			return nil, 0, fmt.Errorf("websocket dial failed: %w; HTTP status %s", err, response.Status)
		}
		return nil, 0, fmt.Errorf("websocket dial failed: %w", err)
	}
	ws.SetReadLimit(int64(protocol.MaxFrame()))
	start := time.Now()
	request := protocol.Frame{Version: protocol.ProtocolVersion, Type: protocol.FrameConnectRequest, RequestID: 1, Payload: []byte(host)}
	if err := ws.WriteMessage(websocket.BinaryMessage, protocol.EncodeFrame(request)); err != nil {
		_ = ws.Close()
		return nil, 0, fmt.Errorf("CONNECT send failed: %w", err)
	}
	_ = ws.SetReadDeadline(time.Now().Add(10 * time.Second))
	_, message, err := ws.ReadMessage()
	if err != nil {
		_ = ws.Close()
		return nil, 0, fmt.Errorf("CONNECT response read failed: %w", err)
	}
	frame, err := protocol.DecodeFrame(message)
	if err != nil {
		_ = ws.Close()
		return nil, 0, fmt.Errorf("CONNECT response decode failed: %w", err)
	}
	if frame.Type != protocol.FrameConnectResponse || len(frame.Payload) != 0 {
		payload := string(frame.Payload)
		if frame.Type == protocol.FrameError {
			payload = string(frame.Payload)
		}
		_ = ws.Close()
		return nil, 0, fmt.Errorf("CONNECT %s rejected: frame=%s payload=%q", host, frame.Type, payload)
	}
	return &tunnelNetConn{ws: ws}, time.Since(start), nil
}

func readHTTP(conn *tunnelNetConn) (int, string, error) {
	reader := bufio.NewReader(conn)
	response, err := http.ReadResponse(reader, nil)
	if err != nil {
		return 0, "", err
	}
	defer response.Body.Close()
	body, err := io.ReadAll(response.Body)
	if err != nil {
		return 0, "", err
	}
	status := fmt.Sprintf("HTTP %s; content-length=%d", response.Status, response.ContentLength)
	return len(body), status, nil
}

func gatewayEndpoint() string {
	if endpoint := os.Getenv("WEARLESS_ENDPOINT"); endpoint != "" {
		return endpoint
	}
	return "wss://wearless-node-test.onrender.com/wearless/v1"
}

func main() {
	fmt.Println("gateway", gatewayEndpoint())
	fmt.Println("ICMP RESULT=NOT_MEASURED")
	fmt.Println("ICMP_REASON=unsupported by TCP CONNECT protocol")
	fmt.Println("PLAINTEXT RESULT=NOT_MEASURED")
	fmt.Println("PLAINTEXT_REASON=not measured; proof intentionally exercises TCP CONNECT over TLS only")

	conn, rtt, err := connect("api.github.com:443")
	if err != nil {
		fmt.Println("TLS RESULT=FAIL")
		fmt.Println("ERROR=" + err.Error())
		os.Exit(1)
	}
	tlsStart := time.Now()
	tlsConn := tls.Client(conn, &tls.Config{ServerName: "api.github.com", MinVersion: tls.VersionTLS12})
	if err := tlsConn.Handshake(); err != nil {
		fmt.Println("TLS RESULT=FAIL")
		fmt.Println("ERROR=" + err.Error())
		os.Exit(1)
	}
	tlsState := tlsConn.ConnectionState()
	requestURL, _ := url.Parse("https://api.github.com/")
	request2 := &http.Request{Method: http.MethodGet, URL: requestURL, Host: "api.github.com", Header: http.Header{"User-Agent": []string{"wearless-proof"}}, Proto: "HTTP/1.1", ProtoMajor: 1, ProtoMinor: 1}
	transport := &http.Transport{DialTLS: func(string, string) (net.Conn, error) { return tlsConn, nil }}
	client := &http.Client{Transport: transport, Timeout: 20 * time.Second}
	response, err := client.Do(request2)
	if err != nil {
		fmt.Println("TLS RESULT=FAIL")
		fmt.Println("ERROR=" + err.Error())
		os.Exit(1)
	}
	defer response.Body.Close()
	body, err := io.ReadAll(response.Body)
	if err != nil {
		fmt.Println("TLS RESULT=FAIL")
		fmt.Println("ERROR=" + err.Error())
		os.Exit(1)
	}
	fmt.Printf("TLS_CONNECT_RTT_MS=%.3f\n", float64(rtt.Microseconds())/1000)
	fmt.Printf("TLS_HANDSHAKE_MS=%.3f\n", float64(time.Since(tlsStart).Microseconds())/1000)
	fmt.Printf("TLS RESULT=PASS TLS_VERSION=0x%04x CIPHER=0x%04x HTTP_STATUS=%d BODY_BYTES=%d\n", tlsState.Version, tlsState.CipherSuite, response.StatusCode, len(body))
	_ = tlsConn.Close()

	conn, rtt, err = connect("raw.githubusercontent.com:443")
	if err != nil {
		fmt.Println("DOWNLOAD RESULT=FAIL")
		fmt.Println("ERROR=" + err.Error())
		os.Exit(1)
	}
	tlsStart = time.Now()
	tlsConn = tls.Client(conn, &tls.Config{ServerName: "raw.githubusercontent.com", MinVersion: tls.VersionTLS12})
	if err := tlsConn.Handshake(); err != nil {
		fmt.Println("DOWNLOAD RESULT=FAIL")
		fmt.Println("ERROR=" + err.Error())
		os.Exit(1)
	}
	tlsState = tlsConn.ConnectionState()
	requestURL, _ = url.Parse("https://raw.githubusercontent.com/git/git/master/README.md")
	request2 = &http.Request{Method: http.MethodGet, URL: requestURL, Host: "raw.githubusercontent.com", Header: http.Header{"User-Agent": []string{"wearless-proof"}}, Proto: "HTTP/1.1", ProtoMajor: 1, ProtoMinor: 1}
	transport = &http.Transport{DialTLS: func(string, string) (net.Conn, error) { return tlsConn, nil }}
	client = &http.Client{Transport: transport, Timeout: 20 * time.Second}
	response, err = client.Do(request2)
	if err != nil {
		fmt.Println("DOWNLOAD RESULT=FAIL")
		fmt.Println("ERROR=" + err.Error())
		os.Exit(1)
	}
	body, err = io.ReadAll(response.Body)
	if err != nil {
		fmt.Println("DOWNLOAD RESULT=FAIL")
		fmt.Println("ERROR=" + err.Error())
		os.Exit(1)
	}
	fmt.Printf("DOWNLOAD_RTT_MS=%.3f\n", float64(rtt.Microseconds())/1000)
	fmt.Printf("DOWNLOAD_HANDSHAKE_MS=%.3f\n", float64(time.Since(tlsStart).Microseconds())/1000)
	fmt.Printf("DOWNLOAD RESULT=PASS TLS_VERSION=0x%04x CIPHER=0x%04x HTTP_STATUS=%d BODY_BYTES=%d SHA256=%x\n", tlsState.Version, tlsState.CipherSuite, response.StatusCode, len(body), sha256.Sum256(body))
	_ = tlsConn.Close()

}
