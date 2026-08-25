// Package cdp provides the Chrome DevTools Protocol transport and display
// controller owned by Xallet's display runtime.
package cdp

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha1"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

type Client struct {
	mu     sync.Mutex
	conn   net.Conn
	reader *bufio.Reader
	nextID int
}

type Target struct {
	ID                   string `json:"id"`
	Type                 string `json:"type"`
	URL                  string `json:"url"`
	Title                string `json:"title"`
	WebSocketDebuggerURL string `json:"webSocketDebuggerUrl"`
}

func CreatePage(ctx context.Context, address, targetURL string) (Target, error) {
	base := strings.TrimRight(address, "/")
	endpoint := base + "/json/new?" + url.QueryEscape(targetURL)
	request, err := http.NewRequestWithContext(ctx, http.MethodPut, endpoint, nil)
	if err != nil {
		return Target{}, err
	}
	return requestTarget(request)
}

func PageTargets(ctx context.Context, address string) ([]Target, error) {
	request, err := http.NewRequestWithContext(
		ctx,
		http.MethodGet,
		strings.TrimRight(address, "/")+"/json/list",
		nil,
	)
	if err != nil {
		return nil, err
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		body, _ := io.ReadAll(io.LimitReader(response.Body, 1024))
		return nil, fmt.Errorf("%s: %s", response.Status, strings.TrimSpace(string(body)))
	}

	var targets []Target
	if err := json.NewDecoder(response.Body).Decode(&targets); err != nil {
		return nil, err
	}
	pages := targets[:0]
	for _, target := range targets {
		if target.Type == "page" && target.WebSocketDebuggerURL != "" {
			pages = append(pages, target)
		}
	}
	return pages, nil
}

func requestTarget(request *http.Request) (Target, error) {
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		return Target{}, err
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		body, _ := io.ReadAll(io.LimitReader(response.Body, 1024))
		return Target{}, fmt.Errorf("%s: %s", response.Status, strings.TrimSpace(string(body)))
	}

	var target Target
	if err := json.NewDecoder(response.Body).Decode(&target); err != nil {
		return Target{}, err
	}
	if target.WebSocketDebuggerURL == "" {
		return Target{}, errors.New("CDP target response did not include webSocketDebuggerUrl")
	}
	return target, nil
}

func Dial(rawURL string) (*Client, error) {
	u, err := url.Parse(rawURL)
	if err != nil {
		return nil, err
	}
	if u.Scheme != "ws" {
		return nil, fmt.Errorf("unsupported websocket scheme %q; only ws is supported", u.Scheme)
	}
	host := u.Host
	if !strings.Contains(host, ":") {
		host += ":80"
	}
	conn, err := net.DialTimeout("tcp", host, 10*time.Second)
	if err != nil {
		return nil, err
	}
	keyBytes := make([]byte, 16)
	if _, err := rand.Read(keyBytes); err != nil {
		conn.Close()
		return nil, err
	}
	key := base64.StdEncoding.EncodeToString(keyBytes)
	path := u.RequestURI()
	if path == "" {
		path = "/"
	}
	request := fmt.Sprintf(
		"GET %s HTTP/1.1\r\nHost: %s\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Key: %s\r\nSec-WebSocket-Version: 13\r\n\r\n",
		path,
		u.Host,
		key,
	)
	if _, err := conn.Write([]byte(request)); err != nil {
		conn.Close()
		return nil, err
	}

	reader := bufio.NewReader(conn)
	status, err := reader.ReadString('\n')
	if err != nil {
		conn.Close()
		return nil, err
	}
	if !strings.Contains(status, " 101 ") {
		conn.Close()
		return nil, fmt.Errorf("websocket upgrade failed: %s", strings.TrimSpace(status))
	}
	headers := make(http.Header)
	for {
		line, err := reader.ReadString('\n')
		if err != nil {
			conn.Close()
			return nil, err
		}
		line = strings.TrimRight(line, "\r\n")
		if line == "" {
			break
		}
		if key, value, ok := strings.Cut(line, ":"); ok {
			headers.Add(strings.TrimSpace(key), strings.TrimSpace(value))
		}
	}
	if got, want := headers.Get("Sec-WebSocket-Accept"), websocketAccept(key); got != want {
		conn.Close()
		return nil, errors.New("websocket accept header mismatch")
	}
	return &Client{conn: conn, reader: reader}, nil
}

func websocketAccept(key string) string {
	sum := sha1.Sum([]byte(key + "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"))
	return base64.StdEncoding.EncodeToString(sum[:])
}

func (c *Client) Close() error {
	return c.conn.Close()
}

func (c *Client) Call(method string, params map[string]any, result any) error {
	return c.CallContext(context.Background(), method, params, result)
}

func (c *Client) CallContext(
	ctx context.Context,
	method string,
	params map[string]any,
	result any,
) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	if err := ctx.Err(); err != nil {
		return err
	}
	if deadline, ok := ctx.Deadline(); ok {
		if err := c.conn.SetDeadline(deadline); err != nil {
			return err
		}
		defer c.conn.SetDeadline(time.Time{})
	}

	c.nextID++
	id := c.nextID
	message := map[string]any{"id": id, "method": method}
	if params != nil {
		message["params"] = params
	}
	payload, err := json.Marshal(message)
	if err != nil {
		return err
	}
	if err := c.writeText(payload); err != nil {
		return err
	}

	for {
		frame, err := c.readFrame()
		if err != nil {
			return err
		}
		var envelope struct {
			ID     int             `json:"id"`
			Result json.RawMessage `json:"result"`
			Error  *struct {
				Code    int    `json:"code"`
				Message string `json:"message"`
			} `json:"error"`
		}
		if err := json.Unmarshal(frame, &envelope); err != nil {
			continue
		}
		if envelope.ID != id {
			continue
		}
		if envelope.Error != nil {
			return fmt.Errorf("%s: %s", method, envelope.Error.Message)
		}
		if result != nil && len(envelope.Result) > 0 {
			return json.Unmarshal(envelope.Result, result)
		}
		return nil
	}
}

func (c *Client) writeText(payload []byte) error {
	var buffer bytes.Buffer
	buffer.WriteByte(0x81)
	length := len(payload)
	switch {
	case length < 126:
		buffer.WriteByte(byte(0x80 | length))
	case length <= math.MaxUint16:
		buffer.WriteByte(0x80 | 126)
		_ = binary.Write(&buffer, binary.BigEndian, uint16(length))
	default:
		buffer.WriteByte(0x80 | 127)
		_ = binary.Write(&buffer, binary.BigEndian, uint64(length))
	}
	mask := make([]byte, 4)
	if _, err := rand.Read(mask); err != nil {
		return err
	}
	buffer.Write(mask)
	for index, value := range payload {
		buffer.WriteByte(value ^ mask[index%4])
	}
	_, err := c.conn.Write(buffer.Bytes())
	return err
}

func (c *Client) readFrame() ([]byte, error) {
	header := make([]byte, 2)
	if _, err := io.ReadFull(c.reader, header); err != nil {
		return nil, err
	}
	opcode := header[0] & 0x0f
	masked := header[1]&0x80 != 0
	length := uint64(header[1] & 0x7f)
	switch length {
	case 126:
		var value uint16
		if err := binary.Read(c.reader, binary.BigEndian, &value); err != nil {
			return nil, err
		}
		length = uint64(value)
	case 127:
		if err := binary.Read(c.reader, binary.BigEndian, &length); err != nil {
			return nil, err
		}
	}
	var mask [4]byte
	if masked {
		if _, err := io.ReadFull(c.reader, mask[:]); err != nil {
			return nil, err
		}
	}
	payload := make([]byte, length)
	if _, err := io.ReadFull(c.reader, payload); err != nil {
		return nil, err
	}
	if masked {
		for index := range payload {
			payload[index] ^= mask[index%4]
		}
	}
	switch opcode {
	case 0x1:
		return payload, nil
	case 0x8:
		return nil, io.EOF
	case 0x9:
		_ = c.writePong(payload)
		return c.readFrame()
	default:
		return c.readFrame()
	}
}

func (c *Client) writePong(payload []byte) error {
	if len(payload) > 125 {
		return errors.New("websocket ping payload is too large")
	}
	var buffer bytes.Buffer
	buffer.WriteByte(0x8a)
	buffer.WriteByte(byte(0x80 | len(payload)))
	mask := make([]byte, 4)
	if _, err := rand.Read(mask); err != nil {
		return err
	}
	buffer.Write(mask)
	for index, value := range payload {
		buffer.WriteByte(value ^ mask[index%4])
	}
	_, err := c.conn.Write(buffer.Bytes())
	return err
}
