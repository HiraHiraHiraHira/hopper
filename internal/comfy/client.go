package comfy

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha1"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// ProgressEvent reports real-time ComfyUI WebSocket step progress and optional preview images.
type ProgressEvent struct {
	Stage      string `json:"stage"`
	NodeID     string `json:"node_id,omitempty"`
	NodeType   string `json:"node_type,omitempty"`
	Step       int    `json:"step,omitempty"`
	MaxSteps   int    `json:"max_steps,omitempty"`
	Percent    int    `json:"percent"`
	PreviewURI string `json:"preview_uri,omitempty"` // data:image/jpeg;base64,...
}

// RunResult summarizes a completed ComfyUI execution.
type RunResult struct {
	PromptID   string   `json:"prompt_id"`
	Outputs    []string `json:"outputs"`
	ElapsedSec float64  `json:"elapsed_sec"`
}

// Client talks directly to ComfyUI's native HTTP & WebSocket API (zero Python middleman).
type Client struct {
	BaseURL      string
	HTTP         *http.Client
	DownloadHTTP *http.Client
}

func NewClient(baseURL string) *Client {
	if strings.TrimSpace(baseURL) == "" {
		baseURL = "http://127.0.0.1:8188"
	}
	return &Client{
		BaseURL:      strings.TrimRight(baseURL, "/"),
		HTTP:         &http.Client{Timeout: 60 * time.Second},
		DownloadHTTP: &http.Client{Timeout: 5 * time.Minute},
	}
}

// NodeInputSpec describes one ComfyUI node input definition returned by /object_info.
type NodeInputSpec struct {
	Type    string   `json:"type,omitempty"`
	Options []string `json:"options,omitempty"`
}

// NodeInfo describes a registered ComfyUI node class and its enumerated inputs.
type NodeInfo struct {
	Name   string                   `json:"name"`
	Inputs map[string]NodeInputSpec `json:"inputs"`
}

// ObjectInfo holds parsed ComfyUI /object_info data for live form hydration & preflight checks.
type ObjectInfo struct {
	Online bool                `json:"online"`
	Nodes  map[string]NodeInfo `json:"nodes"`
}

func (oi ObjectInfo) HasNode(classType string) bool {
	if !oi.Online || oi.Nodes == nil {
		return false
	}
	_, ok := oi.Nodes[classType]
	return ok
}

func (oi ObjectInfo) InputOptions(classType, inputKey string) []string {
	if !oi.Online || oi.Nodes == nil {
		return nil
	}
	ni, ok := oi.Nodes[classType]
	if !ok {
		return nil
	}
	spec, ok := ni.Inputs[inputKey]
	if !ok || len(spec.Options) == 0 {
		return nil
	}
	out := make([]string, len(spec.Options))
	copy(out, spec.Options)
	return out
}

// FetchObjectInfo queries ComfyUI's /object_info endpoint to retrieve installed nodes and model lists.
func (c *Client) FetchObjectInfo(ctx context.Context) (ObjectInfo, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.BaseURL+"/object_info", nil)
	if err != nil {
		return ObjectInfo{}, err
	}
	cli := &http.Client{Timeout: 5 * time.Second}
	resp, err := cli.Do(req)
	if err != nil {
		return ObjectInfo{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return ObjectInfo{}, fmt.Errorf("object_info HTTP %d", resp.StatusCode)
	}
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return ObjectInfo{}, err
	}
	return parseObjectInfo(raw)
}

func parseObjectInfo(raw []byte) (ObjectInfo, error) {
	var doc map[string]struct {
		Input struct {
			Required map[string][]json.RawMessage `json:"required"`
			Optional map[string][]json.RawMessage `json:"optional"`
		} `json:"input"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		return ObjectInfo{}, err
	}
	oi := ObjectInfo{
		Online: true,
		Nodes:  make(map[string]NodeInfo, len(doc)),
	}
	for className, entry := range doc {
		ni := NodeInfo{
			Name:   className,
			Inputs: map[string]NodeInputSpec{},
		}
		parseGroup := func(group map[string][]json.RawMessage) {
			for k, arr := range group {
				if len(arr) == 0 {
					continue
				}
				spec := parseNodeInputTuple(arr)
				if spec.Type != "" || len(spec.Options) > 0 {
					ni.Inputs[k] = spec
				}
			}
		}
		parseGroup(entry.Input.Required)
		parseGroup(entry.Input.Optional)
		oi.Nodes[className] = ni
	}
	return oi, nil
}

func parseNodeInputTuple(arr []json.RawMessage) NodeInputSpec {
	var spec NodeInputSpec
	if len(arr) == 0 {
		return spec
	}
	// Classic ComfyUI format: [["a.safetensors", "b.safetensors"], {...}]
	var list []string
	if json.Unmarshal(arr[0], &list) == nil && len(list) > 0 {
		spec.Type = "COMBO"
		spec.Options = list
		return spec
	}
	// Scalar type name: ["STRING", {...}] or ComfyUI v3 ["COMBO", {"options": ["a", "b"]}]
	var typeName string
	if json.Unmarshal(arr[0], &typeName) == nil {
		spec.Type = typeName
		if len(arr) >= 2 {
			var meta struct {
				Options []string `json:"options"`
			}
			if json.Unmarshal(arr[1], &meta) == nil && len(meta.Options) > 0 {
				spec.Options = meta.Options
			}
		}
	}
	return spec
}

func (c *Client) Ping() bool {
	cli := &http.Client{Timeout: 1500 * time.Millisecond}
	resp, err := cli.Get(c.BaseURL + "/system_stats")
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	return resp.StatusCode == 200
}

func (c *Client) Interrupt() error {
	req, err := http.NewRequest(http.MethodPost, c.BaseURL+"/interrupt", nil)
	if err != nil {
		return err
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	return nil
}

func (c *Client) FreeMemory() error {
	body := bytes.NewBufferString(`{"unload_models":true,"free_memory":true}`)
	resp, err := c.HTTP.Post(c.BaseURL+"/free", "application/json", body)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	return nil
}

// UploadImage uploads a local image to ComfyUI's /upload/image endpoint.
func (c *Client) UploadImage(localPath string) (string, error) {
	f, err := os.Open(localPath)
	if err != nil {
		return "", fmt.Errorf("open image %s: %w", localPath, err)
	}
	defer f.Close()

	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	part, err := mw.CreateFormFile("image", filepath.Base(localPath))
	if err != nil {
		return "", err
	}
	if _, err := io.Copy(part, f); err != nil {
		return "", err
	}
	_ = mw.WriteField("overwrite", "true")
	_ = mw.Close()

	req, err := http.NewRequest(http.MethodPost, c.BaseURL+"/upload/image", &buf)
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", mw.FormDataContentType())
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != 200 {
		return "", fmt.Errorf("upload failed (%d): %s", resp.StatusCode, string(raw))
	}
	var parsed struct {
		Name string `json:"name"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil || parsed.Name == "" {
		return "", fmt.Errorf("unexpected upload response: %s", string(raw))
	}
	return parsed.Name, nil
}

// Execute submits a workflow graph, streams real-time WebSocket progress/previews, and downloads outputs.
func (c *Client) Execute(
	ctx context.Context,
	graph map[string]any,
	destDir string,
	mediaKind string,
	onProgress func(ProgressEvent),
) (RunResult, error) {
	t0 := time.Now()
	clientID := randomHex(12)

	// Open WebSocket BEFORE posting /prompt so we never miss early events
	wsConn, wsReader, wsErr := dialComfyWS(c.BaseURL, clientID)
	if wsConn != nil {
		defer wsConn.Close()
	}

	payload, _ := json.Marshal(map[string]any{
		"prompt":    graph,
		"client_id": clientID,
	})
	resp, err := c.HTTP.Post(c.BaseURL+"/prompt", "application/json", bytes.NewReader(payload))
	if err != nil {
		return RunResult{}, fmt.Errorf("submit to ComfyUI failed: %w", err)
	}
	raw, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 200 {
		return RunResult{}, fmt.Errorf("ComfyUI rejected workflow (%d): %s", resp.StatusCode, truncate(string(raw), 600))
	}
	var queued struct {
		PromptID string `json:"prompt_id"`
	}
	if err := json.Unmarshal(raw, &queued); err != nil || queued.PromptID == "" {
		return RunResult{}, fmt.Errorf("invalid prompt response: %s", string(raw))
	}

	if onProgress != nil {
		onProgress(ProgressEvent{Stage: "已提交至 ComfyUI，准备加载模型...", Percent: 6})
	}

	// Build nodeID -> class_type lookup for human-readable stage text
	nodeTypes := make(map[string]string, len(graph))
	for nid, rawNode := range graph {
		if m, ok := rawNode.(map[string]any); ok {
			if ct, ok := m["class_type"].(string); ok {
				nodeTypes[nid] = ct
			}
		}
	}

	if wsErr == nil && wsConn != nil {
		doneCh := make(chan error, 1)
		stopWatch := make(chan struct{})
		go func() {
			select {
			case <-ctx.Done():
				_ = wsConn.Close()
			case <-stopWatch:
			}
		}()
		go func() {
			doneCh <- streamWSEvents(ctx, wsConn, wsReader, queued.PromptID, nodeTypes, onProgress)
		}()
		select {
		case <-ctx.Done():
			close(stopWatch)
			_ = wsConn.Close()
			_ = c.Interrupt()
			return RunResult{}, ctx.Err()
		case streamErr := <-doneCh:
			close(stopWatch)
			if streamErr != nil {
				// If WS reported an explicit execution_error, fail fast; otherwise fall back to history poll
				if strings.HasPrefix(streamErr.Error(), "ComfyUI execution error:") {
					return RunResult{}, streamErr
				}
			}
		}
	}

	// Fetch final history & download output artifacts via /view
	files, err := c.pollAndDownload(ctx, queued.PromptID, destDir, mediaKind)
	if err != nil {
		return RunResult{}, err
	}
	if onProgress != nil {
		onProgress(ProgressEvent{Stage: "已完成", Percent: 100})
	}
	return RunResult{
		PromptID:   queued.PromptID,
		Outputs:    files,
		ElapsedSec: float64(int(time.Since(t0).Seconds()*100)) / 100.0,
	}, nil
}

type historyFileItem struct {
	Filename  string `json:"filename"`
	Subfolder string `json:"subfolder"`
	Type      string `json:"type"`
}

// parseHistoryOutputFiles extracts output artifacts from ComfyUI's /history/<prompt_id> JSON.
// ComfyUI output nodes such as SaveVideo, VHS_VideoCombine, SaveAudio, and ShowText emit
// heterogeneous keys (e.g. "animated": [true] or "text": ["..."]) alongside file arrays,
// so each node output value must be decoded via json.RawMessage.
func parseHistoryOutputFiles(raw []byte, promptID, mediaKind string) (found bool, files []historyFileItem, execErr error) {
	var hist map[string]struct {
		Status struct {
			StatusStr string `json:"status_str"`
			Messages  []any  `json:"messages"`
		} `json:"status"`
		Outputs map[string]map[string]json.RawMessage `json:"outputs"`
	}
	if err := json.Unmarshal(raw, &hist); err != nil {
		return false, nil, nil
	}
	entry, ok := hist[promptID]
	if !ok {
		return false, nil, nil
	}
	if entry.Status.StatusStr == "error" {
		return true, nil, fmt.Errorf("ComfyUI execution error: %v", entry.Status.Messages)
	}

	keys := []string{"images"}
	switch mediaKind {
	case "video":
		keys = []string{"videos", "gifs", "images"}
	case "audio":
		keys = []string{"audio", "gifs", "images"}
	}

	seen := map[string]bool{}
	for _, nodeOut := range entry.Outputs {
		for _, k := range keys {
			rawVal, exists := nodeOut[k]
			if !exists || len(rawVal) == 0 {
				continue
			}
			var items []historyFileItem
			if err := json.Unmarshal(rawVal, &items); err != nil {
				continue
			}
			for _, item := range items {
				if item.Filename == "" {
					continue
				}
				if mediaKind == "video" && !hasExt(item.Filename, ".mp4", ".webm", ".mov", ".mkv", ".gif") {
					continue
				}
				if mediaKind == "audio" && k != "audio" && !hasExt(item.Filename, ".flac", ".wav", ".mp3", ".ogg", ".opus", ".m4a") {
					continue
				}
				dedup := item.Type + "|" + item.Subfolder + "|" + item.Filename
				if !seen[dedup] {
					seen[dedup] = true
					files = append(files, item)
				}
			}
		}
	}
	return true, files, nil
}

func (c *Client) pollAndDownload(ctx context.Context, promptID, destDir, mediaKind string) ([]string, error) {
	if err := os.MkdirAll(destDir, 0o755); err != nil {
		return nil, err
	}
	deadline := time.Now().Add(25 * time.Minute)
	for time.Now().Before(deadline) {
		select {
		case <-ctx.Done():
			_ = c.Interrupt()
			return nil, ctx.Err()
		default:
		}
		resp, err := c.HTTP.Get(c.BaseURL + "/history/" + promptID)
		if err == nil && resp.StatusCode == 200 {
			raw, _ := io.ReadAll(resp.Body)
			resp.Body.Close()
			found, items, execErr := parseHistoryOutputFiles(raw, promptID, mediaKind)
			if execErr != nil {
				return nil, execErr
			}
			if found {
				saved := make([]string, 0, len(items))
				for _, item := range items {
					outPath, err := c.downloadViewFile(item.Filename, item.Subfolder, item.Type, destDir)
					if err == nil && outPath != "" {
						saved = append(saved, outPath)
					}
				}
				if len(saved) > 0 {
					return saved, nil
				}
				return nil, fmt.Errorf("ComfyUI finished without producing %s outputs", mediaKind)
			}
		} else if resp != nil {
			resp.Body.Close()
		}
		time.Sleep(1200 * time.Millisecond)
	}
	return nil, fmt.Errorf("timed out waiting for ComfyUI prompt %s", promptID)
}

func (c *Client) downloadViewFile(filename, subfolder, ftype, destDir string) (string, error) {
	if ftype == "" {
		ftype = "output"
	}
	q := url.Values{}
	q.Set("filename", filename)
	if subfolder != "" {
		q.Set("subfolder", subfolder)
	}
	q.Set("type", ftype)
	dlCli := c.DownloadHTTP
	if dlCli == nil {
		dlCli = c.HTTP
	}
	resp, err := dlCli.Get(c.BaseURL + "/view?" + q.Encode())
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return "", fmt.Errorf("view HTTP %d", resp.StatusCode)
	}
	base := filepath.Base(filename)
	dst := filepath.Join(destDir, base)
	if _, err := os.Stat(dst); err == nil {
		ext := filepath.Ext(base)
		stem := strings.TrimSuffix(base, ext)
		dst = filepath.Join(destDir, fmt.Sprintf("%s_%d%s", stem, time.Now().UnixMilli()%100000, ext))
	}
	f, err := os.Create(dst)
	if err != nil {
		return "", err
	}
	defer f.Close()
	if _, err := io.Copy(f, resp.Body); err != nil {
		return "", err
	}
	return dst, nil
}

// --- Zero-dependency RFC 6455 WebSocket Client for Local ComfyUI Streaming ---

func dialComfyWS(baseURL, clientID string) (net.Conn, *bufio.Reader, error) {
	u, err := url.Parse(baseURL)
	if err != nil {
		return nil, nil, err
	}
	host := u.Host
	if !strings.Contains(host, ":") {
		host += ":80"
	}
	conn, err := net.DialTimeout("tcp", host, 3*time.Second)
	if err != nil {
		return nil, nil, err
	}
	keyBytes := make([]byte, 16)
	_, _ = rand.Read(keyBytes)
	wsKey := base64.StdEncoding.EncodeToString(keyBytes)

	path := "/ws?clientId=" + url.QueryEscape(clientID)
	req := fmt.Sprintf(
		"GET %s HTTP/1.1\r\nHost: %s\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Key: %s\r\nSec-WebSocket-Version: 13\r\n\r\n",
		path, host, wsKey,
	)
	if _, err := conn.Write([]byte(req)); err != nil {
		conn.Close()
		return nil, nil, err
	}
	br := bufio.NewReaderSize(conn, 64*1024)
	statusLine, err := br.ReadString('\n')
	if err != nil || !strings.Contains(statusLine, "101") {
		conn.Close()
		return nil, nil, fmt.Errorf("ws handshake failed: %s", strings.TrimSpace(statusLine))
	}
	expectedAccept := computeWSAccept(wsKey)
	gotAccept := ""
	for {
		line, err := br.ReadString('\n')
		if err != nil {
			conn.Close()
			return nil, nil, err
		}
		line = strings.TrimSpace(line)
		if line == "" {
			break
		}
		if strings.HasPrefix(strings.ToLower(line), "sec-websocket-accept:") {
			gotAccept = strings.TrimSpace(line[len("sec-websocket-accept:"):])
		}
	}
	if gotAccept != "" && gotAccept != expectedAccept {
		conn.Close()
		return nil, nil, fmt.Errorf("ws accept mismatch")
	}
	return conn, br, nil
}

func computeWSAccept(key string) string {
	h := sha1.Sum([]byte(key + "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"))
	return base64.StdEncoding.EncodeToString(h[:])
}

func readWSFrame(conn net.Conn, br *bufio.Reader) (byte, []byte, error) {
	// Heavy 14B-22B model loads and video VAE decodes on 8 GB VRAM can pause WS traffic for several minutes.
	_ = conn.SetReadDeadline(time.Now().Add(10 * time.Minute))
	var hdr [2]byte
	if _, err := io.ReadFull(br, hdr[:]); err != nil {
		return 0, nil, err
	}
	opcode := hdr[0] & 0x0F
	masked := (hdr[1] & 0x80) != 0
	length := uint64(hdr[1] & 0x7F)
	switch length {
	case 126:
		var ext [2]byte
		if _, err := io.ReadFull(br, ext[:]); err != nil {
			return 0, nil, err
		}
		length = uint64(binary.BigEndian.Uint16(ext[:]))
	case 127:
		var ext [8]byte
		if _, err := io.ReadFull(br, ext[:]); err != nil {
			return 0, nil, err
		}
		length = binary.BigEndian.Uint64(ext[:])
	}
	if length > 16*1024*1024 {
		return 0, nil, fmt.Errorf("ws frame too large")
	}
	var maskKey [4]byte
	if masked {
		if _, err := io.ReadFull(br, maskKey[:]); err != nil {
			return 0, nil, err
		}
	}
	payload := make([]byte, length)
	if _, err := io.ReadFull(br, payload); err != nil {
		return 0, nil, err
	}
	if masked {
		for i := range payload {
			payload[i] ^= maskKey[i%4]
		}
	}
	return opcode, payload, nil
}

func streamWSEvents(
	ctx context.Context,
	conn net.Conn,
	br *bufio.Reader,
	promptID string,
	nodeTypes map[string]string,
	onProgress func(ProgressEvent),
) error {
	var curNode, curType string
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		default:
		}
		op, payload, err := readWSFrame(conn, br)
		if err != nil {
			return err
		}
		switch op {
		case 0x8: // close
			return nil
		case 0x9: // ping -> send masked pong
			_, _ = conn.Write([]byte{0x8A, 0x80, 0, 0, 0, 0})
			continue
		case 0x2: // binary preview image (ComfyUI header: 4B eventType=1 + 4B format: 1=JPEG,2=PNG)
			if len(payload) > 8 && binary.BigEndian.Uint32(payload[0:4]) == 1 && onProgress != nil {
				imgFmt := binary.BigEndian.Uint32(payload[4:8])
				mime := "image/jpeg"
				if imgFmt == 2 {
					mime = "image/png"
				}
				uri := "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(payload[8:])
				onProgress(ProgressEvent{
					Stage:      "实时预览更新中",
					NodeID:     curNode,
					NodeType:   curType,
					PreviewURI: uri,
				})
			}
		case 0x1: // text JSON event
			var msg struct {
				Type string         `json:"type"`
				Data map[string]any `json:"data"`
			}
			if json.Unmarshal(payload, &msg) != nil {
				continue
			}
			pid, _ := msg.Data["prompt_id"].(string)
			if pid != "" && pid != promptID {
				continue
			}
			switch msg.Type {
			case "executing":
				nodeVal := msg.Data["node"]
				if nodeVal == nil {
					// node == null signals execution completed for this prompt_id!
					return nil
				}
				curNode = fmt.Sprint(nodeVal)
				curType = nodeTypes[curNode]
				if onProgress != nil {
					label := curType
					if label == "" {
						label = "Node " + curNode
					}
					onProgress(ProgressEvent{
						Stage:    "执行节点：" + label,
						NodeID:   curNode,
						NodeType: curType,
						Percent:  15,
					})
				}
			case "progress":
				val, _ := msg.Data["value"].(float64)
				maxVal, _ := msg.Data["max"].(float64)
				if maxVal > 0 && onProgress != nil {
					pct := 18 + int((val/maxVal)*76.0)
					if pct > 95 {
						pct = 95
					}
					onProgress(ProgressEvent{
						Stage:    fmt.Sprintf("采样步数 %d / %d", int(val), int(maxVal)),
						NodeID:   curNode,
						NodeType: curType,
						Step:     int(val),
						MaxSteps: int(maxVal),
						Percent:  pct,
					})
				}
			case "execution_success":
				return nil
			case "execution_error":
				em, _ := msg.Data["exception_message"].(string)
				nt, _ := msg.Data["node_type"].(string)
				return fmt.Errorf("ComfyUI execution error: %s (%s)", em, nt)
			}
		}
	}
}

func randomHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	const hex = "0123456789abcdef"
	out := make([]byte, n*2)
	for i, v := range b {
		out[i*2] = hex[v>>4]
		out[i*2+1] = hex[v&0x0F]
	}
	return string(out)
}

func hasExt(name string, exts ...string) bool {
	low := strings.ToLower(name)
	for _, e := range exts {
		if strings.HasSuffix(low, e) {
			return true
		}
	}
	return false
}

func truncate(s string, max int) string {
	if len(s) <= max {
		return s
	}
	return s[:max] + "..."
}
