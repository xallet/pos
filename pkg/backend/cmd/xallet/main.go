// xallet is the headless command client for a local or trusted remote xalletd.
//
// Runtime commands speak only the product-level /v1 HTTP interface. The
// service renderer is an offline installation helper. The client does
// not open the control-plane database, invoke Package processes, or implement
// lifecycle behavior locally.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

const (
	defaultXalletURL = "http://127.0.0.1:8090"
	requestTimeout   = 15 * time.Second
)

type cliConfig struct {
	baseURL string
	token   string
}

type apiClient struct {
	baseURL string
	token   string
	http    *http.Client
}

type apiError struct {
	Status  int
	Code    string
	Message string
}

func (e *apiError) Error() string {
	if e.Code != "" {
		return fmt.Sprintf("%s: %s", e.Code, e.Message)
	}
	return e.Message
}

type responseEnvelope struct {
	Data  json.RawMessage `json:"data"`
	Error *struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

func main() {
	if err := run(context.Background(), os.Args[1:], os.Stdout, os.Stderr); err != nil {
		fmt.Fprintln(os.Stderr, "xallet:", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	config, args, err := parseGlobalOptions(args)
	if err != nil {
		return err
	}
	if len(args) == 0 || isHelp(args[0]) {
		writeUsage(stdout)
		return nil
	}
	if len(args) > 1 && isHelp(args[len(args)-1]) {
		return writeCommandHelp(args[0], stdout)
	}
	if args[0] == "service" {
		return commandService(ctx, args[1:], stdout)
	}
	client, err := newAPIClient(config)
	if err != nil {
		return err
	}

	switch args[0] {
	case "status":
		if len(args) != 1 {
			return errors.New("usage: xallet status")
		}
		return commandStatus(ctx, client, stdout)
	case "entity":
		return commandEntity(ctx, client, args[1:], stdout, stderr)
	case "computers":
		return commandComputers(ctx, client, args[1:], stdout)
	case "packages":
		return commandPackages(ctx, client, args[1:], stdout)
	case "capabilities":
		return commandCapabilities(ctx, client, args[1:], stdout)
	case "pockets":
		return commandPockets(ctx, client, args[1:], stdout)
	case "loads":
		return commandLoads(ctx, client, args[1:], stdout)
	case "operations":
		return commandOperations(ctx, client, args[1:], stdout)
	case "permissions":
		return commandPermissions(ctx, client, args[1:], stdout)
	case "activity":
		return commandActivity(ctx, client, args[1:], stdout)
	case "help":
		writeUsage(stdout)
		return nil
	default:
		return fmt.Errorf("unknown command %q; run xallet help", args[0])
	}
}

func parseGlobalOptions(args []string) (cliConfig, []string, error) {
	config := cliConfig{
		baseURL: strings.TrimSpace(os.Getenv("XALLET_URL")),
		token:   strings.TrimSpace(os.Getenv("XALLET_TOKEN")),
	}
	if config.baseURL == "" {
		config.baseURL = defaultXalletURL
	}
	if config.token == "" {
		config.token = strings.TrimSpace(os.Getenv("XALLET_ADMIN_TOKEN"))
	}
	tokenOption := false
	for len(args) > 0 {
		switch args[0] {
		case "--url":
			if len(args) < 2 || strings.TrimSpace(args[1]) == "" {
				return cliConfig{}, nil, errors.New("--url requires a value")
			}
			config.baseURL, args = args[1], args[2:]
		case "--token", "--token-file":
			if tokenOption {
				return cliConfig{}, nil, errors.New("specify only one --token or --token-file option")
			}
			if len(args) < 2 || strings.TrimSpace(args[1]) == "" {
				return cliConfig{}, nil, fmt.Errorf("%s requires a value", args[0])
			}
			tokenOption = true
			if args[0] == "--token-file" {
				value, err := readSecretFile(args[1])
				if err != nil {
					return cliConfig{}, nil, fmt.Errorf("--token-file: %w", err)
				}
				if strings.ContainsAny(value, "\r\n") {
					return cliConfig{}, nil, errors.New("token file must contain a single line")
				}
				config.token, args = strings.TrimSpace(value), args[2:]
				continue
			}
			config.token, args = args[1], args[2:]
		case "--help", "-h":
			return config, []string{"help"}, nil
		default:
			return config, args, nil
		}
	}
	return config, args, nil
}

func newAPIClient(config cliConfig) (*apiClient, error) {
	baseURL := strings.TrimRight(strings.TrimSpace(config.baseURL), "/")
	parsed, err := url.Parse(baseURL)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Hostname() == "" || parsed.User != nil || parsed.RawQuery != "" || parsed.ForceQuery || parsed.Fragment != "" {
		return nil, errors.New("Xallet URL must be an HTTP(S) address without credentials, query, or fragment")
	}
	if parsed.Scheme == "http" {
		ip := net.ParseIP(parsed.Hostname())
		if !strings.EqualFold(parsed.Hostname(), "localhost") && (ip == nil || !ip.IsLoopback()) {
			return nil, errors.New("remote Xallet connections require HTTPS")
		}
	}
	return &apiClient{baseURL: baseURL, token: strings.TrimSpace(config.token), http: &http.Client{
		Timeout:       requestTimeout,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}, nil
}

func (c *apiClient) request(ctx context.Context, method, path string, input any) (json.RawMessage, error) {
	var body io.Reader
	if input != nil {
		encoded, err := json.Marshal(input)
		if err != nil {
			return nil, fmt.Errorf("encode request: %w", err)
		}
		body = bytes.NewReader(encoded)
	}
	request, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, body)
	if err != nil {
		return nil, err
	}
	request.Header.Set("Accept", "application/json")
	if input != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	if c.token != "" {
		request.Header.Set("Authorization", "Bearer "+c.token)
	}
	response, err := c.http.Do(request)
	if err != nil {
		return nil, fmt.Errorf("reach xalletd at %s: %w", c.baseURL, err)
	}
	defer response.Body.Close()
	bodyBytes, err := io.ReadAll(io.LimitReader(response.Body, (4<<20)+1))
	if err != nil {
		return nil, fmt.Errorf("read response: %w", err)
	}
	if len(bodyBytes) > 4<<20 {
		return nil, errors.New("xalletd response exceeds 4 MiB")
	}
	var envelope responseEnvelope
	if len(bodyBytes) > 0 {
		_ = json.Unmarshal(bodyBytes, &envelope)
	}
	if response.StatusCode < http.StatusOK || response.StatusCode >= http.StatusMultipleChoices {
		message := strings.TrimSpace(string(bodyBytes))
		code := "http_error"
		if envelope.Error != nil {
			code, message = envelope.Error.Code, envelope.Error.Message
		}
		if message == "" {
			message = response.Status
		}
		return nil, &apiError{Status: response.StatusCode, Code: code, Message: message}
	}
	if len(envelope.Data) == 0 {
		return nil, errors.New("xalletd returned an invalid response without data")
	}
	return envelope.Data, nil
}

func commandStatus(ctx context.Context, client *apiClient, stdout io.Writer) error {
	return getAndWrite(ctx, client, "/v1/status", stdout)
}

func commandEntity(ctx context.Context, client *apiClient, args []string, stdout, stderr io.Writer) error {
	if len(args) == 0 || isHelp(args[0]) {
		writeEntityUsage(stdout)
		return nil
	}
	switch args[0] {
	case "show":
		if len(args) != 1 {
			return errors.New("usage: xallet entity show")
		}
		return getAndWrite(ctx, client, "/v1/entity", stdout)
	case "security":
		if len(args) != 1 {
			return errors.New("usage: xallet entity security")
		}
		return getAndWrite(ctx, client, "/v1/entity/security", stdout)
	case "create":
		options, err := parseNamedOptions(args[1:], map[string]bool{"--profile": true, "--identity": true, "--recovery-phrase": true, "--recovery-passphrase": true, "--recovery-phrase-file": true, "--recovery-passphrase-file": true})
		if err != nil {
			return err
		}
		for _, name := range []string{"--recovery-phrase", "--recovery-passphrase"} {
			if path := options[name+"-file"]; path != "" {
				if options[name] != "" {
					return fmt.Errorf("%s and %s-file are mutually exclusive", name, name)
				}
				value, err := readRecoveryFile(path)
				if err != nil {
					return fmt.Errorf("%s-file: %w", name, err)
				}
				options[name] = value
			}
		}
		passphrase := options["--recovery-passphrase"]
		if passphrase == "" {
			passphrase = strings.TrimSpace(os.Getenv("XALLET_RECOVERY_PASSPHRASE"))
		}
		input := map[string]any{
			"profile":  map[string]any{"displayName": options["--profile"]},
			"identity": map[string]any{"kind": "person", "label": options["--identity"]},
		}
		security := map[string]string{}
		if value := options["--recovery-phrase"]; value != "" {
			security["recoveryPhrase"] = value
		}
		if passphrase != "" {
			security["recoveryPassphrase"] = passphrase
		}
		if len(security) > 0 {
			input["security"] = security
		}
		value, err := client.request(ctx, http.MethodPut, "/v1/entity", input)
		if err != nil {
			return err
		}
		if err := writeRawJSON(stdout, value); err != nil {
			return err
		}
		if bytes.Contains(value, []byte(`"recoverySeed"`)) {
			fmt.Fprintln(stderr, "IMPORTANT: save the recovery phrase offline now. Xallet will not return it again.")
		}
		return nil
	default:
		return fmt.Errorf("unknown entity command %q", args[0])
	}
}

func commandComputers(ctx context.Context, client *apiClient, args []string, stdout io.Writer) error {
	if len(args) == 0 || isHelp(args[0]) {
		writeComputersUsage(stdout)
		return nil
	}
	switch args[0] {
	case "list":
		if len(args) != 1 {
			return errors.New("usage: xallet computers list")
		}
		return getAndWrite(ctx, client, "/v1/computers", stdout)
	case "show":
		if len(args) != 2 {
			return errors.New("usage: xallet computers show COMPUTER_ID")
		}
		return getAndWrite(ctx, client, "/v1/computers/"+url.PathEscape(args[1]), stdout)
	case "refresh":
		if len(args) != 2 {
			return errors.New("usage: xallet computers refresh COMPUTER_ID")
		}
		return actionAndWrite(ctx, client, "/v1/computers/"+url.PathEscape(args[1])+"/actions", "refresh", nil, stdout)
	default:
		return fmt.Errorf("unknown computers command %q", args[0])
	}
}

func commandPackages(ctx context.Context, client *apiClient, args []string, stdout io.Writer) error {
	if len(args) == 0 || isHelp(args[0]) {
		writePackagesUsage(stdout)
		return nil
	}
	switch args[0] {
	case "list":
		if len(args) == 2 {
			return packagesForComputer(ctx, client, args[1], stdout)
		}
		if len(args) != 1 {
			return errors.New("usage: xallet packages list [COMPUTER_ID]")
		}
		computers, err := client.request(ctx, http.MethodGet, "/v1/computers", nil)
		if err != nil {
			return err
		}
		var values []struct {
			NodeID string `json:"nodeId"`
		}
		if err := json.Unmarshal(computers, &values); err != nil {
			return fmt.Errorf("decode Computers: %w", err)
		}
		result := make([]json.RawMessage, 0, len(values))
		for _, computer := range values {
			if strings.TrimSpace(computer.NodeID) == "" {
				continue
			}
			value, err := client.request(ctx, http.MethodGet, "/v1/computers/"+url.PathEscape(computer.NodeID)+"/packages", nil)
			if err != nil {
				return err
			}
			encoded, err := json.Marshal(map[string]any{"computerId": computer.NodeID, "packages": json.RawMessage(value)})
			if err != nil {
				return err
			}
			result = append(result, encoded)
		}
		return writeJSON(stdout, result)
	default:
		return fmt.Errorf("unknown packages command %q", args[0])
	}
}

func packagesForComputer(ctx context.Context, client *apiClient, computerID string, stdout io.Writer) error {
	value, err := client.request(ctx, http.MethodGet, "/v1/computers/"+url.PathEscape(computerID)+"/packages", nil)
	if err != nil {
		return err
	}
	return writeJSON(stdout, map[string]any{"computerId": computerID, "packages": json.RawMessage(value)})
}

func commandCapabilities(ctx context.Context, client *apiClient, args []string, stdout io.Writer) error {
	if len(args) == 0 || isHelp(args[0]) {
		fmt.Fprintln(stdout, "Usage: xallet capabilities list | xallet capabilities explain CAPABILITY_ID")
		return nil
	}
	switch args[0] {
	case "list":
		if len(args) != 1 {
			return errors.New("usage: xallet capabilities list")
		}
		return getAndWrite(ctx, client, "/v1/capabilities", stdout)
	case "explain":
		if len(args) != 2 {
			return errors.New("usage: xallet capabilities explain CAPABILITY_ID")
		}
		return getAndWrite(ctx, client, "/v1/capabilities/explain?id="+url.QueryEscape(args[1]), stdout)
	default:
		return fmt.Errorf("unknown capabilities command %q", args[0])
	}
}

func commandPockets(ctx context.Context, client *apiClient, args []string, stdout io.Writer) error {
	if len(args) == 0 || isHelp(args[0]) {
		writePocketsUsage(stdout)
		return nil
	}
	switch args[0] {
	case "list":
		if len(args) != 1 {
			return errors.New("usage: xallet pockets list")
		}
		return getAndWrite(ctx, client, "/v1/pockets", stdout)
	case "show":
		if len(args) != 2 {
			return errors.New("usage: xallet pockets show POCKET_ID")
		}
		return getAndWrite(ctx, client, "/v1/pockets/"+url.PathEscape(args[1]), stdout)
	case "apply":
		if len(args) != 2 {
			return errors.New("usage: xallet pockets apply POCKET.json|POCKET.yaml")
		}
		input, err := readPocketDocument(args[1])
		if err != nil {
			return err
		}
		value, err := client.request(ctx, http.MethodPost, "/v1/pockets", input)
		if err != nil {
			return err
		}
		return writeRawJSON(stdout, value)
	case "start", "stop":
		if len(args) != 2 {
			return fmt.Errorf("usage: xallet pockets %s POCKET_ID", args[0])
		}
		return actionAndWrite(ctx, client, "/v1/pockets/"+url.PathEscape(args[1])+"/actions", args[0], nil, stdout)
	default:
		return fmt.Errorf("unknown pockets command %q", args[0])
	}
}

func commandLoads(ctx context.Context, client *apiClient, args []string, stdout io.Writer) error {
	if len(args) == 0 || isHelp(args[0]) {
		writeLoadsUsage(stdout)
		return nil
	}
	switch args[0] {
	case "list":
		if len(args) != 1 {
			return errors.New("usage: xallet loads list")
		}
		return getAndWrite(ctx, client, "/v1/loads", stdout)
	case "show":
		if len(args) != 2 {
			return errors.New("usage: xallet loads show LOAD_ID")
		}
		return getAndWrite(ctx, client, "/v1/loads/"+url.PathEscape(args[1]), stdout)
	case "start", "stop", "restart", "failover", "scale":
		if len(args) < 2 {
			return fmt.Errorf("usage: xallet loads %s LOAD_ID [--input JSON]", args[0])
		}
		input, err := actionInputOption(args[2:])
		if err != nil {
			return err
		}
		return actionAndWrite(ctx, client, "/v1/loads/"+url.PathEscape(args[1])+"/actions", args[0], input, stdout)
	default:
		return fmt.Errorf("unknown loads command %q", args[0])
	}
}

func commandOperations(ctx context.Context, client *apiClient, args []string, stdout io.Writer) error {
	if len(args) == 0 || isHelp(args[0]) {
		writeOperationsUsage(stdout)
		return nil
	}
	if len(args) == 2 && args[0] == "show" {
		return getAndWrite(ctx, client, "/v1/operations/"+url.PathEscape(args[1]), stdout)
	}
	if args[0] != "wait" || (len(args) != 2 && len(args) != 4) {
		return errors.New("usage: xallet operations show OPERATION_ID | wait OPERATION_ID [--timeout 5m]")
	}
	timeout := 5 * time.Minute
	if len(args) == 4 {
		if args[2] != "--timeout" {
			return errors.New("operations wait accepts --timeout DURATION")
		}
		var err error
		timeout, err = time.ParseDuration(args[3])
		if err != nil || timeout <= 0 {
			return errors.New("operation timeout must be a positive duration")
		}
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	return waitOperation(ctx, client, args[1], stdout, time.Second)
}

func waitOperation(ctx context.Context, client *apiClient, id string, stdout io.Writer, interval time.Duration) error {
	for {
		value, err := client.request(ctx, http.MethodGet, "/v1/operations/"+url.PathEscape(id), nil)
		if err != nil {
			return err
		}
		var operation struct {
			Status string `json:"status"`
		}
		if err := json.Unmarshal(value, &operation); err != nil {
			return fmt.Errorf("decode Operation: %w", err)
		}
		switch operation.Status {
		case "accepted", "running":
		case "completed", "blocked", "requires_approval", "failed", "cancelled":
			if err := writeRawJSON(stdout, value); err != nil {
				return err
			}
			if operation.Status != "completed" {
				return fmt.Errorf("operation %s is %s", id, operation.Status)
			}
			return nil
		default:
			return fmt.Errorf("operation has unsupported status %q", operation.Status)
		}
		timer := time.NewTimer(interval)
		select {
		case <-ctx.Done():
			timer.Stop()
			return fmt.Errorf("wait for operation %s: %w", id, ctx.Err())
		case <-timer.C:
		}
	}
}

func writeOperationsUsage(writer io.Writer) {
	fmt.Fprintln(writer, "Usage:\n  xallet operations show OPERATION_ID\n  xallet operations wait OPERATION_ID [--timeout 5m]")
}

func commandActivity(ctx context.Context, client *apiClient, args []string, stdout io.Writer) error {
	if len(args) != 1 || args[0] != "list" {
		fmt.Fprintln(stdout, "Usage: xallet activity list")
		return nil
	}
	return getAndWrite(ctx, client, "/v1/activity", stdout)
}

func getAndWrite(ctx context.Context, client *apiClient, path string, stdout io.Writer) error {
	value, err := client.request(ctx, http.MethodGet, path, nil)
	if err != nil {
		return err
	}
	return writeRawJSON(stdout, value)
}

func actionAndWrite(ctx context.Context, client *apiClient, path, action string, input json.RawMessage, stdout io.Writer) error {
	payload := map[string]any{"action": action}
	if len(input) > 0 {
		payload["input"] = json.RawMessage(input)
	}
	value, err := client.request(ctx, http.MethodPost, path, payload)
	if err != nil {
		return err
	}
	return writeRawJSON(stdout, value)
}

func actionInputOption(args []string) (json.RawMessage, error) {
	if len(args) == 0 {
		return nil, nil
	}
	if len(args) != 2 || args[0] != "--input" {
		return nil, errors.New("action input must be --input '{\"key\":\"value\"}'")
	}
	value := json.RawMessage(args[1])
	if !json.Valid(value) || !isJSONObject(value) {
		return nil, errors.New("--input must be a JSON object")
	}
	return value, nil
}

func parseNamedOptions(args []string, allowed map[string]bool) (map[string]string, error) {
	values := make(map[string]string, len(allowed))
	for len(args) > 0 {
		name := args[0]
		if !allowed[name] {
			return nil, fmt.Errorf("unknown option %q", name)
		}
		if len(args) < 2 {
			return nil, fmt.Errorf("%s requires a value", name)
		}
		if _, exists := values[name]; exists {
			return nil, fmt.Errorf("%s can only be given once", name)
		}
		values[name] = args[1]
		args = args[2:]
	}
	return values, nil
}

func readPocketDocument(path string) (json.RawMessage, error) {
	contents, err := os.ReadFile(filepath.Clean(path))
	if err != nil {
		return nil, fmt.Errorf("read Pocket file: %w", err)
	}
	value := json.RawMessage(contents)
	if json.Valid(value) {
		if !isJSONObject(value) {
			return nil, errors.New("Pocket file must contain one JSON object")
		}
		return normalizePocketDocument(value)
	}
	var document any
	decoder := yaml.NewDecoder(bytes.NewReader(contents))
	if err := decoder.Decode(&document); err != nil {
		return nil, fmt.Errorf("decode Pocket YAML: %w", err)
	}
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		return nil, errors.New("Pocket file must contain exactly one document")
	}
	encoded, err := json.Marshal(document)
	if err != nil {
		return nil, fmt.Errorf("convert Pocket YAML to JSON: %w", err)
	}
	value = json.RawMessage(encoded)
	if !isJSONObject(value) {
		return nil, errors.New("Pocket file must contain one JSON or YAML object")
	}
	return normalizePocketDocument(value)
}

// Translate the authoring envelope without interpreting Item/provider schemas.
// The daemon remains responsible for validating the resulting Pocket intent.
func normalizePocketDocument(value json.RawMessage) (json.RawMessage, error) {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(value, &fields); err != nil {
		return nil, err
	}
	if _, versioned := fields["apiVersion"]; !versioned {
		return value, nil
	}
	var document struct {
		APIVersion string `json:"apiVersion"`
		Kind       string `json:"kind"`
		Metadata   struct {
			ID   string `json:"id,omitempty"`
			Name string `json:"name"`
		} `json:"metadata"`
		Spec struct {
			Composition json.RawMessage   `json:"composition,omitempty"`
			Items       []json.RawMessage `json:"items"`
		} `json:"spec"`
	}
	decoder := json.NewDecoder(bytes.NewReader(value))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&document); err != nil {
		return nil, fmt.Errorf("decode Pocket document: %w", err)
	}
	if document.APIVersion != "xallet.io/v1alpha1" || document.Kind != "Pocket" {
		return nil, errors.New("Pocket document requires apiVersion xallet.io/v1alpha1 and kind Pocket")
	}
	if strings.TrimSpace(document.Metadata.Name) == "" {
		return nil, errors.New("Pocket metadata.name is required")
	}
	input := map[string]any{"name": strings.TrimSpace(document.Metadata.Name), "items": document.Spec.Items}
	if document.Metadata.ID != "" {
		input["id"] = strings.TrimSpace(document.Metadata.ID)
	}
	if len(document.Spec.Composition) > 0 {
		input["composition"] = document.Spec.Composition
	}
	return json.Marshal(input)
}

func isJSONObject(value []byte) bool {
	return len(bytes.TrimSpace(value)) > 0 && bytes.TrimSpace(value)[0] == '{'
}

func writeRawJSON(writer io.Writer, value json.RawMessage) error {
	var decoded any
	if err := json.Unmarshal(value, &decoded); err != nil {
		return fmt.Errorf("decode response: %w", err)
	}
	return writeJSON(writer, decoded)
}

func writeJSON(writer io.Writer, value any) error {
	encoder := json.NewEncoder(writer)
	encoder.SetIndent("", "  ")
	return encoder.Encode(value)
}

func isHelp(value string) bool { return value == "--help" || value == "-h" || value == "help" }

func writeUsage(writer io.Writer) {
	fmt.Fprint(writer, `Xallet headless client

Usage:
  xallet [--url URL] [--token TOKEN | --token-file PATH] COMMAND

Commands:
  status                                  Read the local Xallet's product status
  entity show|security|create              Establish or inspect Entity ownership
  computers list|show|refresh              Inspect or refresh trusted Computers
  packages list                            Inspect observed Package hierarchies
  capabilities list|explain                Inspect available or blocked abilities
  pockets list|show|apply|start|stop       Declare and control Pocket intent
  loads list|show|start|stop|restart       Inspect and control live work
  operations show|wait                     Inspect or await a durable action
  permissions list|show|approve|reject     Inspect and decide permission requests
  activity list                            Read the safe Activity timeline
  service install|upgrade|status|start|stop|uninstall
                                          Manage the backend-owned runtime service
  service render|prepare|register          Render or register a service definition
  service cleanup-legacy                   Remove the old development registration

Run `+"`xallet COMMAND --help`"+` for the command's arguments.

The client uses XALLET_URL and XALLET_TOKEN when set. XALLET_ADMIN_TOKEN is
also accepted for a protected remote daemon. All output is JSON.
`)
}

func writeEntityUsage(writer io.Writer) {
	fmt.Fprint(writer, `Usage:
  xallet entity show
  xallet entity security
  xallet entity create [--profile NAME] [--identity LABEL]
                       [--recovery-phrase PHRASE]
                       [--recovery-passphrase PASSPHRASE]
                       [--recovery-phrase-file PATH]
                       [--recovery-passphrase-file PATH]

Omit --profile to create the default "Your Profile". Omit --recovery-phrase
to create a new Xallet recovery phrase. Prefer the file options to placing
recovery material in shell history or process arguments. Keep those files
private and offline when not in use. A file option cannot be combined with
its corresponding literal option; explicit files override environment values.
`)
}

func writeComputersUsage(writer io.Writer) {
	fmt.Fprint(writer, "Usage:\n  xallet computers list\n  xallet computers show COMPUTER_ID\n  xallet computers refresh COMPUTER_ID\n")
}

func writePackagesUsage(writer io.Writer) {
	fmt.Fprint(writer, "Usage:\n  xallet packages list [COMPUTER_ID]\n\nEach Package includes its installation evidence, live Workers, and Manager-created Containers.\n")
}

func writePocketsUsage(writer io.Writer) {
	fmt.Fprint(writer, "Usage:\n  xallet pockets list\n  xallet pockets show POCKET_ID\n  xallet pockets apply POCKET.json|POCKET.yaml\n  xallet pockets start POCKET_ID\n  xallet pockets stop POCKET_ID\n")
}

func writeLoadsUsage(writer io.Writer) {
	fmt.Fprint(writer, "Usage:\n  xallet loads list\n  xallet loads show LOAD_ID\n  xallet loads start|stop|restart|failover LOAD_ID\n  xallet loads scale LOAD_ID --input '{\"replicas\":2}'\n\nActions return an Operation. Use `xallet operations show OPERATION_ID` to follow it.\n")
}

func writeCommandHelp(command string, writer io.Writer) error {
	switch command {
	case "entity":
		writeEntityUsage(writer)
	case "computers":
		writeComputersUsage(writer)
	case "packages":
		writePackagesUsage(writer)
	case "pockets":
		writePocketsUsage(writer)
	case "loads":
		writeLoadsUsage(writer)
	case "capabilities":
		fmt.Fprintln(writer, "Usage: xallet capabilities list | xallet capabilities explain CAPABILITY_ID")
	case "operations":
		writeOperationsUsage(writer)
	case "permissions":
		writePermissionsUsage(writer)
	case "service":
		writeServiceUsage(writer)
	case "activity":
		fmt.Fprintln(writer, "Usage: xallet activity list")
	case "status":
		fmt.Fprintln(writer, "Usage: xallet status")
	default:
		return fmt.Errorf("unknown command %q; run xallet help", command)
	}
	return nil
}
