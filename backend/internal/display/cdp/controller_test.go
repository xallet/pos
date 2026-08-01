package cdp

import (
	"bufio"
	"context"
	"crypto/sha1"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	orchestrator "github.com/akive/xallet/backend/internal/display"
)

func TestControllerInteractionFlow(t *testing.T) {
	t.Parallel()

	server := newFakeCDPServer(t)
	defer server.Close()

	artifactDir := t.TempDir()
	rawOptions, err := json.Marshal(map[string]any{
		"address":     server.URL,
		"artifactDir": artifactDir,
	})
	if err != nil {
		t.Fatal(err)
	}
	config, err := DecodeOptions(rawOptions)
	if err != nil {
		t.Fatalf("DecodeOptions() error = %v", err)
	}
	handle, err := Attach(context.Background(), config)
	if err != nil {
		t.Fatalf("Attach() error = %v", err)
	}
	t.Cleanup(func() {
		if err := handle.Close(context.Background()); err != nil {
			t.Errorf("Close() error = %v", err)
		}
	})
	controller := handle

	capabilities, err := controller.Capabilities(context.Background())
	if err != nil {
		t.Fatalf("Capabilities() error = %v", err)
	}
	gotNames := make([]string, 0, len(capabilities))
	for _, capability := range capabilities {
		gotNames = append(gotNames, capability.Name)
		if !json.Valid(capability.InputSchema) {
			t.Errorf("capability %q has invalid input schema", capability.Name)
		}
	}
	if got, want := strings.Join(gotNames, ","), "navigate,fill,click,press,pointer.click,screenshot"; got != want {
		t.Fatalf("capability names = %q, want %q", got, want)
	}

	observation, err := controller.Observe(context.Background(), orchestrator.ObserveRequest{})
	if err != nil {
		t.Fatalf("Observe() error = %v", err)
	}
	var state struct {
		URL      string `json:"url"`
		Elements []any  `json:"elements"`
	}
	if err := json.Unmarshal(observation.State, &state); err != nil {
		t.Fatalf("decode observation state: %v", err)
	}
	if state.URL != "https://example.test/form" || len(state.Elements) != 1 {
		t.Fatalf("observation state = %s", observation.State)
	}

	fillResult, err := controller.Act(context.Background(), orchestrator.ActionRequest{
		Name:  "fill",
		Input: json.RawMessage(`{"selector":"#name","text":"Ada"}`),
	})
	if err != nil {
		t.Fatalf("fill Act() error = %v", err)
	}
	if fillResult.Observation == nil {
		t.Fatal("fill Act() did not return a resulting observation")
	}

	if _, err := controller.Act(context.Background(), orchestrator.ActionRequest{
		Name:  "click",
		Input: json.RawMessage(`{"selector":"button[type=submit]"}`),
	}); err != nil {
		t.Fatalf("click Act() error = %v", err)
	}
	if _, err := controller.Act(context.Background(), orchestrator.ActionRequest{
		Name:  "press",
		Input: json.RawMessage(`{"key":"Enter","code":"Enter"}`),
	}); err != nil {
		t.Fatalf("press Act() error = %v", err)
	}
	if _, err := controller.Act(context.Background(), orchestrator.ActionRequest{
		Name: "pointer.click",
		Input: json.RawMessage(
			`{"selector":"canvas","x":0.5,"y":0.5,"normalized":true}`,
		),
	}); err != nil {
		t.Fatalf("pointer.click Act() error = %v", err)
	}
	if _, err := controller.Act(context.Background(), orchestrator.ActionRequest{
		Name:  "navigate",
		Input: json.RawMessage(`{"url":"https://example.test/next"}`),
	}); err != nil {
		t.Fatalf("navigate Act() error = %v", err)
	}

	screenshot, err := controller.Act(context.Background(), orchestrator.ActionRequest{
		Name:  "screenshot",
		Input: json.RawMessage(`{"fullPage":true}`),
	})
	if err != nil {
		t.Fatalf("screenshot Act() error = %v", err)
	}
	if len(screenshot.Artifacts) != 1 {
		t.Fatalf("screenshot artifacts = %#v", screenshot.Artifacts)
	}
	artifactURL, err := url.Parse(screenshot.Artifacts[0].URI)
	if err != nil {
		t.Fatalf("parse artifact URI: %v", err)
	}
	data, err := os.ReadFile(artifactURL.Path)
	if err != nil {
		t.Fatalf("read screenshot artifact: %v", err)
	}
	if got, want := string(data), "fake-png"; got != want {
		t.Fatalf("screenshot data = %q, want %q", got, want)
	}
	if filepath.Dir(artifactURL.Path) != artifactDir {
		t.Fatalf("screenshot path = %q, want directory %q", artifactURL.Path, artifactDir)
	}

	methods := server.Methods()
	for _, expected := range []string{
		"Page.enable",
		"Runtime.enable",
		"Runtime.evaluate",
		"Input.dispatchKeyEvent",
		"Input.dispatchMouseEvent",
		"Page.navigate",
		"Page.captureScreenshot",
	} {
		if !contains(methods, expected) {
			t.Errorf("CDP methods %v do not contain %q", methods, expected)
		}
	}
}

func TestAttachRequiresEndpoint(t *testing.T) {
	t.Parallel()

	_, err := Attach(context.Background(), Options{})
	if err == nil || !strings.Contains(err.Error(), "CDP address is required") {
		t.Fatalf("Attach() error = %v", err)
	}
}

func TestControllerRejectsUnknownActionAndInput(t *testing.T) {
	t.Parallel()

	value := &controller{}
	if _, err := value.Act(context.Background(), orchestrator.ActionRequest{
		Name: "evaluate-javascript",
	}); err == nil || !strings.Contains(err.Error(), "does not advertise") {
		t.Fatalf("unknown Act() error = %v", err)
	}

	server := newFakeCDPServer(t)
	defer server.Close()
	rawOptions := json.RawMessage(fmt.Sprintf(`{"address":%q}`, server.URL))
	config, err := DecodeOptions(rawOptions)
	if err != nil {
		t.Fatalf("DecodeOptions() error = %v", err)
	}
	handle, err := Attach(context.Background(), config)
	if err != nil {
		t.Fatalf("Attach() error = %v", err)
	}
	defer handle.Close(context.Background())
	interactive := handle
	if _, err := interactive.Act(context.Background(), orchestrator.ActionRequest{
		Name:  "click",
		Input: json.RawMessage(`{"selector":"button","unexpected":true}`),
	}); err == nil || !strings.Contains(err.Error(), "unknown field") {
		t.Fatalf("invalid click Act() error = %v", err)
	}
}

type fakeCDPServer struct {
	*httptest.Server
	mu      sync.Mutex
	methods []string
}

func newFakeCDPServer(t *testing.T) *fakeCDPServer {
	t.Helper()

	fake := &fakeCDPServer{}
	mux := http.NewServeMux()
	mux.HandleFunc("/json/list", func(writer http.ResponseWriter, _ *http.Request) {
		websocketURL := "ws" + strings.TrimPrefix(fake.URL, "http") + "/devtools/page/1"
		_ = json.NewEncoder(writer).Encode([]map[string]any{{
			"id":                   "1",
			"type":                 "page",
			"url":                  "https://example.test/form",
			"title":                "Fixture",
			"webSocketDebuggerUrl": websocketURL,
		}})
	})
	mux.HandleFunc("/devtools/page/1", func(writer http.ResponseWriter, request *http.Request) {
		fake.serveWebSocket(t, writer, request)
	})
	fake.Server = httptest.NewServer(mux)
	return fake
}

func (f *fakeCDPServer) Methods() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.methods...)
}

func (f *fakeCDPServer) serveWebSocket(
	t *testing.T,
	writer http.ResponseWriter,
	request *http.Request,
) {
	t.Helper()

	hijacker, ok := writer.(http.Hijacker)
	if !ok {
		t.Error("test server does not support hijacking")
		return
	}
	connection, buffer, err := hijacker.Hijack()
	if err != nil {
		t.Errorf("hijack websocket: %v", err)
		return
	}
	defer connection.Close()
	accept := testWebSocketAccept(request.Header.Get("Sec-WebSocket-Key"))
	_, _ = fmt.Fprintf(
		buffer,
		"HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Accept: %s\r\n\r\n",
		accept,
	)
	if err := buffer.Flush(); err != nil {
		t.Errorf("flush websocket handshake: %v", err)
		return
	}

	for {
		payload, err := readClientFrame(buffer.Reader)
		if err != nil {
			if !isClosedConnection(err) {
				t.Errorf("read websocket frame: %v", err)
			}
			return
		}
		var command struct {
			ID     int            `json:"id"`
			Method string         `json:"method"`
			Params map[string]any `json:"params"`
		}
		if err := json.Unmarshal(payload, &command); err != nil {
			t.Errorf("decode CDP command: %v", err)
			return
		}
		f.mu.Lock()
		f.methods = append(f.methods, command.Method)
		f.mu.Unlock()

		result := f.result(command.Method, command.Params)
		response, _ := json.Marshal(map[string]any{
			"id":     command.ID,
			"result": result,
		})
		if err := writeServerFrame(connection, response); err != nil {
			if !isClosedConnection(err) {
				t.Errorf("write websocket frame: %v", err)
			}
			return
		}
	}
}

func (f *fakeCDPServer) result(method string, params map[string]any) any {
	switch method {
	case "Runtime.evaluate":
		expression, _ := params["expression"].(string)
		var value any
		switch {
		case expression == "document.readyState":
			value = "complete"
		case strings.Contains(expression, "const visible ="):
			value = map[string]any{
				"url":        "https://example.test/form",
				"title":      "Fixture",
				"readyState": "complete",
				"elements": []any{
					map[string]any{"selector": "#name", "tag": "input"},
				},
			}
		case strings.Contains(expression, "const normalized ="):
			value = map[string]any{"ok": true, "selector": "canvas", "x": 320, "y": 240}
		default:
			value = map[string]any{"ok": true}
		}
		return map[string]any{
			"result": map[string]any{"type": "object", "value": value},
		}
	case "Page.navigate":
		return map[string]any{"frameId": "frame-1"}
	case "Page.captureScreenshot":
		return map[string]any{
			"data": base64.StdEncoding.EncodeToString([]byte("fake-png")),
		}
	default:
		return map[string]any{}
	}
}

func testWebSocketAccept(key string) string {
	sum := sha1.Sum([]byte(key + "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"))
	return base64.StdEncoding.EncodeToString(sum[:])
}

func readClientFrame(reader *bufio.Reader) ([]byte, error) {
	header := make([]byte, 2)
	if _, err := io.ReadFull(reader, header); err != nil {
		return nil, err
	}
	length := uint64(header[1] & 0x7f)
	switch length {
	case 126:
		var value uint16
		if err := binary.Read(reader, binary.BigEndian, &value); err != nil {
			return nil, err
		}
		length = uint64(value)
	case 127:
		if err := binary.Read(reader, binary.BigEndian, &length); err != nil {
			return nil, err
		}
	}
	var mask [4]byte
	if header[1]&0x80 != 0 {
		if _, err := io.ReadFull(reader, mask[:]); err != nil {
			return nil, err
		}
	}
	payload := make([]byte, length)
	if _, err := io.ReadFull(reader, payload); err != nil {
		return nil, err
	}
	for index := range payload {
		payload[index] ^= mask[index%4]
	}
	return payload, nil
}

func writeServerFrame(connection net.Conn, payload []byte) error {
	header := []byte{0x81}
	switch {
	case len(payload) < 126:
		header = append(header, byte(len(payload)))
	case len(payload) <= 65535:
		header = append(header, 126, byte(len(payload)>>8), byte(len(payload)))
	default:
		header = append(header, 127)
		length := make([]byte, 8)
		binary.BigEndian.PutUint64(length, uint64(len(payload)))
		header = append(header, length...)
	}
	if _, err := connection.Write(header); err != nil {
		return err
	}
	_, err := connection.Write(payload)
	return err
}

func isClosedConnection(err error) bool {
	return err == io.EOF ||
		strings.Contains(err.Error(), "use of closed network connection") ||
		strings.Contains(err.Error(), "connection reset by peer")
}

func contains(values []string, expected string) bool {
	for _, value := range values {
		if value == expected {
			return true
		}
	}
	return false
}
