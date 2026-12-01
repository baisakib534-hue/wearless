package main

import (
	"crypto/sha256"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/gorilla/websocket"

	protocol "github.com/baisakib534-hue/wearless/shared"
)

const proofKey = "udp-echo-proof-key"

// gatewayProcess is one `go run .` instance of the userspace gateway.
type gatewayProcess struct {
	cmd      *exec.Cmd
	port     string
	endpoint string
	logging  *os.File
}

func boolEnv(v bool) string {
	if v {
		return "true"
	}
	return "false"
}

// gatewayRoot walks up until it finds the go.mod of the gateway module.
func gatewayRoot() string {
	wd, err := os.Getwd()
	if err != nil {
		fail("getwd failed: %v", err)
	}
	for depth := 0; depth < 64; depth++ {
		if _, err := os.Stat(filepath.Join(wd, "go.mod")); err == nil {
			return wd
		}
		parent := filepath.Dir(wd)
		if parent == wd {
			break
		}
		wd = parent
	}
	fail("no go.mod found above %s", wd)
	return ""
}

// goBinary prefers the go on PATH and falls back to the repository .tools copy.
func goBinary() string {
	if path, err := exec.LookPath("go"); err == nil {
		return path
	}
	root := gatewayRoot()
	for {
		candidates := []string{
			filepath.Join(root, ".tools", "go", "bin", "go.exe"),
			filepath.Join(root, ".tools", "go", "bin", "go"),
		}
		for _, candidate := range candidates {
			if _, err := os.Stat(candidate); err == nil {
				return candidate
			}
		}
		parent := filepath.Dir(root)
		if parent == root {
			break
		}
		root = parent
	}
	return "go"
}

func freePort(name string) string {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		fail("reserve %s port failed: %v", name, err)
	}
	port := listener.Addr().(*net.TCPAddr).Port
	_ = listener.Close()
	return strconv.Itoa(port)
}

func dumpLog(path string) {
	data, err := os.ReadFile(path)
	if err != nil {
		fmt.Printf("LOG path=%s error=%v\n", path, err)
		return
	}
	for _, line := range strings.Split(string(data), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		fmt.Printf("LOG %s\n", line)
	}
}

func waitReady(port string, logPath string) {
	deadline := time.Now().Add(180 * time.Second)
	for time.Now().Before(deadline) {
		response, err := http.Get("http://127.0.0.1:" + port + "/health")
		if err == nil {
			body, _ := io.ReadAll(response.Body)
			_ = response.Body.Close()
			if strings.TrimSpace(string(body)) == "ok" {
				return
			}
		}
		time.Sleep(500 * time.Millisecond)
	}
	dumpLog(logPath)
	fail("gateway on port %s did not become ready", port)
}

func startGateway(allowPrivate bool, logName string) *gatewayProcess {
	port := freePort("gateway")
	logPath := filepath.Join(os.TempDir(), "wearless-udp-echo-"+logName+".log")
	logging, err := os.Create(logPath)
	if err != nil {
		fail("create gateway log failed: %v", err)
	}
	cmd := exec.Command(goBinary(), "run", ".")
	cmd.Dir = gatewayRoot()
	env := append(os.Environ(),
		"PORT="+port,
		"WEARLESS_NODE_KEY="+proofKey,
		"WEARLESS_EGRESS_ALLOW_PRIVATE="+boolEnv(allowPrivate),
	)
	if strings.TrimSpace(os.Getenv("GOMODCACHE")) == "" {
		root := gatewayRoot()
		candidate := filepath.Join(root, ".gopath", "pkg", "mod")
		if _, err := os.Stat(candidate); err == nil {
			env = append(env, "GOMODCACHE="+candidate)
		}
	}
	cmd.Env = env
	cmd.Stdout = logging
	cmd.Stderr = logging
	if err := cmd.Start(); err != nil {
		_ = logging.Close()
		fail("start gateway failed: %v", err)
	}
	waitReady(port, logPath)
	return &gatewayProcess{
		cmd:      cmd,
		port:     port,
		endpoint: "ws://127.0.0.1:" + port + protocol.HandshakePath,
		logging:  logging,
	}
}

func (g *gatewayProcess) stop() {
	_ = g.logging.Close()
	if g.cmd != nil && g.cmd.Process != nil {
		_ = g.cmd.Process.Kill()
	}
	if g.cmd != nil {
		_ = g.cmd.Wait()
	}
}

func (g *gatewayProcess) readyText() string {
	response, err := http.Get("http://127.0.0.1:" + g.port + "/ready")
	if err != nil {
		fail("GET /ready failed: %v", err)
	}
	defer response.Body.Close()
	body, err := io.ReadAll(response.Body)
	if err != nil {
		fail("read /ready failed: %v", err)
	}
	return strings.TrimSpace(string(body))
}

func fail(format string, args ...any) {
	fmt.Printf("UDP_ECHO RESULT=FAIL ERROR=%s\n", fmt.Sprintf(format, args...))
	os.Exit(1)
}

func dialTunnel(endpoint string) *websocket.Conn {
	header := http.Header{"Authorization": []string{"Bearer " + proofKey}}
	ws, response, err := websocket.DefaultDialer.Dial(endpoint, header)
	if err != nil {
		if response != nil {
			fail("websocket dial %s failed: %v; HTTP status %s", endpoint, err, response.Status)
		}
		fail("websocket dial %s failed: %v", endpoint, err)
	}
	ws.SetReadLimit(int64(protocol.MaxFrame()))
	return ws
}

// echoExchange sends one datagram on the shared tunnel and returns the reply.
func echoExchange(ws *websocket.Conn, target string, requestID uint64, payload []byte) ([]byte, time.Duration, error) {
	host, portText, err := net.SplitHostPort(target)
	if err != nil {
		return nil, 0, fmt.Errorf("invalid UDP target %q: %w", target, err)
	}
	ip := net.ParseIP(host)
	if ip == nil {
		return nil, 0, fmt.Errorf("UDP target is not an IP: %s", host)
	}
	port, err := strconv.Atoi(portText)
	if err != nil || port < 1 || port > 65535 {
		return nil, 0, fmt.Errorf("invalid UDP port %q", portText)
	}
	ip16 := ip.To16()
	if ip16 == nil {
		return nil, 0, fmt.Errorf("invalid UDP IP: %s", host)
	}
	var address [16]byte
	copy(address[:], ip16)
	netipAddr := netip.AddrFrom16(address)
	if netipAddr.Is4In6() {
		netipAddr = netipAddr.Unmap()
	}
	start := time.Now()
	frame := protocol.Frame{
		Version:   protocol.ProtocolVersion,
		Type:      protocol.FrameUdpSend,
		RequestID: requestID,
		Payload:   protocol.EncodeUdpPayload(netipAddr, uint16(port), payload),
	}
	if err := ws.WriteMessage(websocket.BinaryMessage, protocol.EncodeFrame(frame)); err != nil {
		return nil, 0, fmt.Errorf("UDP send failed: %w", err)
	}
	_ = ws.SetReadDeadline(time.Now().Add(15 * time.Second))
	_, message, err := ws.ReadMessage()
	if err != nil {
		return nil, 0, fmt.Errorf("UDP response read failed: %w", err)
	}
	reply, err := protocol.DecodeFrame(message)
	if err != nil {
		return nil, 0, fmt.Errorf("UDP response decode failed: %w", err)
	}
	if reply.Type == protocol.FrameError {
		return nil, 0, fmt.Errorf("gateway rejected UDP: %s", string(reply.Payload))
	}
	if reply.Type != protocol.FrameUdpData {
		return nil, 0, fmt.Errorf("unexpected UDP response frame: %s", reply.Type)
	}
	_, _, data, err := protocol.DecodeUdpPayload(reply.Payload)
	if err != nil {
		return nil, 0, fmt.Errorf("UDP payload decode failed: %w", err)
	}
	return data, time.Since(start), nil
}

// startEchoServer returns the echo target address and its listener.
func startEchoServer() (string, *net.UDPConn) {
	conn, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.ParseIP("127.0.0.1"), Port: 0})
	if err != nil {
		fail("local UDP echo listener failed: %v", err)
	}
	go func() {
		buf := make([]byte, 2048)
		for {
			n, peer, err := conn.ReadFrom(buf)
			if err != nil {
				return
			}
			_, _ = conn.WriteTo(buf[:n], peer)
		}
	}()
	return conn.LocalAddr().String(), conn
}

func report(label string, ok bool, detail string) {
	if ok {
		fmt.Printf("%s RESULT=PASS %s\n", label, detail)
		return
	}
	fmt.Printf("%s RESULT=FAIL %s\n", label, detail)
}

func main() {
	target, echo := startEchoServer()
	defer echo.Close()
	fmt.Printf("UDP_ECHO TARGET=%s\n", target)

	positive := startGateway(true, "allow-private")
	ws := dialTunnel(positive.endpoint)

	first := []byte("wearless-udp-echo-proof-v2")
	data, rtt, err := echoExchange(ws, target, 7, first)
	if err != nil {
		positive.stop()
		fail("first datagram failed: %v", err)
	}
	if string(data) != string(first) {
		positive.stop()
		fail("echo mismatch got=%q want=%q", string(data), string(first))
	}
	fmt.Printf("UDP_ECHO RESULT=PASS TARGET=%s REQUEST_ID=7 BYTES=%d SHA256=%x RTT_MS=%.3f\n",
		target, len(data), sha256.Sum256(data), float64(rtt.Microseconds())/1000.0)

	second := []byte("wearless-udp-echo-proof-v2-round-two")
	data2, rtt2, err := echoExchange(ws, target, 7, second)
	if err != nil {
		positive.stop()
		fail("second datagram failed: %v", err)
	}
	if string(data2) != string(second) {
		positive.stop()
		fail("second echo mismatch got=%q want=%q", string(data2), string(second))
	}
	fmt.Printf("UDP_ROUND_TWO RESULT=PASS BYTES=%d SHA256=%x RTT_MS=%.3f\n",
		len(data2), sha256.Sum256(data2), float64(rtt2.Microseconds())/1000.0)

	ready := positive.readyText()
	reused := strings.Contains(ready, "udp_flows_total=1")
	report("UDP_REUSE", reused, "READY="+ready)

	_ = ws.Close()
	cleanup := false
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		ready = positive.readyText()
		if strings.Contains(ready, "udp_flows_active=0") {
			cleanup = true
			break
		}
		time.Sleep(500 * time.Millisecond)
	}
	report("UDP_FLOW_CLEANUP", cleanup, "READY="+ready)

	negative := startGateway(false, "deny-private")
	ws2 := dialTunnel(negative.endpoint)
	_, _, denyErr := echoExchange(ws2, target, 8, []byte("wearless-udp-private-deny"))
	_ = ws2.Close()
	if denyErr != nil {
		report("UDP_PRIVATE_REJECT", true, "ERROR="+denyErr.Error())
	} else {
		report("UDP_PRIVATE_REJECT", false, "expected private rejection, got an echo reply")
	}

	negative.stop()
	positive.stop()
	fmt.Printf("UDP_ECHO PROOF=COMPLETE\n")
}
