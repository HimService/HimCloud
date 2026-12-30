package control

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math/rand"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/websocket"
	"github.com/mycloud/mycloud/internal/node/service"
	"github.com/mycloud/mycloud/internal/shared/config"
	"github.com/mycloud/mycloud/internal/shared/protocol"
	"github.com/mycloud/mycloud/internal/shared/security"
)

const (
	metaKeyNodeID         = "node_id"
	metaKeyNodeSecret     = "node_secret"
	metaKeySigningSecret  = "node_signing_secret"
	metaKeyConfigSnapshot = "node_config_snapshot"
	metaKeyLastEnrollHash = "last_enrollment_token_hash"
)

// Client 負責讓獨立 Node 主動透過 WebSocket (WS/WSS) 回連 Panel 控制通道。
// 支援指數退避重連、首次 Enrollment 註冊憑證與設定快照持久化、代理/TLS/Cloudflare 連線與執行期設定熱更新。
type Client struct {
	cfg       config.NodeConfig
	svc       *service.Service
	logger    *slog.Logger
	writeMu   sync.Mutex
	connected atomic.Bool
}

// IsConnected 回傳目前是否與 Panel 維持活躍的控制通道連線。
func (c *Client) IsConnected() bool {
	return c.connected.Load()
}

// NewClient 建立 Node 控制通道客戶端。
func NewClient(cfg config.NodeConfig, svc *service.Service, logger *slog.Logger) *Client {
	return &Client{
		cfg:    cfg,
		svc:    svc,
		logger: logger,
	}
}

// Run 持續維護與 Panel 的 WSS 連線，斷線時採指數退避 + 隨機延遲自動重連。
func (c *Client) Run(ctx context.Context) {
	backoff := protocol.ReconnectInitialDelay

	for {
		if ctx.Err() != nil {
			return
		}

		err := c.connectAndServe(ctx)
		if ctx.Err() != nil {
			return
		}

		if err != nil {
			c.logger.Warn("與 Panel 控制通道連線中斷，準備重連", "error", err, "retry_in", backoff.String())
		}

		// 加入 0~25% 隨機抖動，避免多台 Node 同時重連造成尖峰。
		jitter := time.Duration(rand.Int63n(int64(backoff/4) + 1))
		timer := time.NewTimer(backoff + jitter)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}

		backoff *= 2
		if backoff > protocol.ReconnectMaxDelay {
			backoff = protocol.ReconnectMaxDelay
		}
	}
}

func (c *Client) buildWSURL() (string, error) {
	parsed, err := url.Parse(strings.TrimSpace(c.cfg.PanelURL))
	if err != nil {
		return "", fmt.Errorf("無效的 PANEL_URL: %w", err)
	}
	switch parsed.Scheme {
	case "https":
		parsed.Scheme = "wss"
	case "http":
		parsed.Scheme = "ws"
	case "ws", "wss":
	default:
		return "", fmt.Errorf("不支援的 PANEL_URL 協定: %s", parsed.Scheme)
	}
	parsed.Path = strings.TrimRight(parsed.Path, "/") + "/ws/node/v1"
	return parsed.String(), nil
}

func (c *Client) buildDialerAndHeaders() (*websocket.Dialer, http.Header, error) {
	dialer := &websocket.Dialer{
		HandshakeTimeout: 15 * time.Second,
		Proxy:            http.ProxyFromEnvironment,
	}

	if proxyStr := strings.TrimSpace(c.cfg.PanelProxyURL); proxyStr != "" {
		proxyURL, err := url.Parse(proxyStr)
		if err != nil {
			return nil, nil, fmt.Errorf("無效的 PANEL_PROXY_URL: %w", err)
		}
		dialer.Proxy = http.ProxyURL(proxyURL)
	}

	if c.cfg.PanelTLSInsecure || strings.TrimSpace(c.cfg.PanelCACert) != "" {
		tlsCfg := &tls.Config{
			InsecureSkipVerify: c.cfg.PanelTLSInsecure,
		}
		if caPath := strings.TrimSpace(c.cfg.PanelCACert); caPath != "" {
			pemBytes, err := os.ReadFile(caPath)
			if err != nil {
				return nil, nil, fmt.Errorf("讀取 PANEL_CA_CERT 失敗 (%s): %w", caPath, err)
			}
			pool, err := x509.SystemCertPool()
			if err != nil || pool == nil {
				pool = x509.NewCertPool()
			}
			if !pool.AppendCertsFromPEM(pemBytes) {
				return nil, nil, fmt.Errorf("解析 PANEL_CA_CERT PEM 內容失敗 (%s)", caPath)
			}
			tlsCfg.RootCAs = pool
		}
		dialer.TLSClientConfig = tlsCfg
	}

	headers := http.Header{}
	for k, v := range c.cfg.PanelExtraHeaders {
		if strings.TrimSpace(k) != "" && strings.TrimSpace(v) != "" {
			headers.Set(k, v)
		}
	}
	return dialer, headers, nil
}

// loadCredentials 實作「node.db 憑證優先」原則：
// 1. 若 node.db 已有 node_id + node_secret，重啟時預設忽略設定檔/環境變數中殘留的舊 enrollment_token；
// 2. 僅當尚未綁定、明確開啟 re_enroll、或提供了一組與上次不同的新 enrollment_token 時，才改走 Enrollment 註冊流程。
func (c *Client) loadCredentials(ctx context.Context) (nodeID, nodeSecret, enrollmentToken string, cachedCfgVersion int, err error) {
	nodeID = strings.TrimSpace(c.cfg.ID)
	nodeSecret = strings.TrimSpace(c.cfg.Secret)
	cfgEnroll := strings.TrimSpace(c.cfg.EnrollmentToken)

	if nodeID == "" {
		if savedID, ok, err := c.svc.Store().GetMeta(ctx, metaKeyNodeID); err == nil && ok {
			nodeID = savedID
		}
	}
	if nodeSecret == "" {
		if savedSecret, ok, err := c.svc.Store().GetMeta(ctx, metaKeyNodeSecret); err == nil && ok {
			nodeSecret = savedSecret
		}
	}
	if rawSnap, ok, err := c.svc.Store().GetMeta(ctx, metaKeyConfigSnapshot); err == nil && ok && rawSnap != "" {
		var snap protocol.NodeConfigSnapshot
		if json.Unmarshal([]byte(rawSnap), &snap) == nil {
			cachedCfgVersion = snap.ConfigVersion
		}
	}

	lastEnrollHash, _, _ := c.svc.Store().GetMeta(ctx, metaKeyLastEnrollHash)
	isNewEnrollToken := cfgEnroll != "" && security.SHA256Hex(cfgEnroll) != lastEnrollHash

	if nodeSecret == "" || c.cfg.ReEnroll || isNewEnrollToken {
		if cfgEnroll != "" {
			// 走首次綁定或主動換綁，不送舊 secret 以免混淆
			return nodeID, "", cfgEnroll, cachedCfgVersion, nil
		}
	}

	if nodeSecret == "" {
		return "", "", "", 0, errors.New("缺少節點憑證：請設定 NODE_ENROLLMENT_TOKEN（由 Panel 後台新增節點產生）或 NODE_SECRET")
	}
	return nodeID, nodeSecret, "", cachedCfgVersion, nil
}

func (c *Client) connectAndServe(ctx context.Context) error {
	wsURL, err := c.buildWSURL()
	if err != nil {
		return err
	}

	nodeID, nodeSecret, enrollmentToken, cachedCfgVersion, err := c.loadCredentials(ctx)
	if err != nil {
		return err
	}

	dialer, headers, err := c.buildDialerAndHeaders()
	if err != nil {
		return err
	}
	conn, _, err := dialer.DialContext(ctx, wsURL, headers)
	if err != nil {
		return fmt.Errorf("連線至 Panel 失敗: %w", err)
	}
	defer conn.Close()
	conn.SetReadLimit(protocol.WSControlMaxMessageBytes)

	// 1. 送出節點認證訊息
	authPayload, _ := json.Marshal(protocol.AuthPayload{
		NodeID:          nodeID,
		NodeSecret:      nodeSecret,
		EnrollmentToken: enrollmentToken,
		NodeName:        c.cfg.Name,
		Region:          c.cfg.Region,
		PublicURL:       c.cfg.PublicURL,
		Version:         service.AppVersion,
		ConfigVersion:   cachedCfgVersion,
	})
	if err := c.sendEnvelope(conn, protocol.Envelope{
		ID:              uuid.NewString(),
		ProtocolVersion: protocol.ProtocolVersion,
		Type:            protocol.MsgTypeAuth,
		NodeID:          nodeID,
		Timestamp:       time.Now().UTC().Unix(),
		Payload:         authPayload,
	}); err != nil {
		return fmt.Errorf("傳送認證訊息失敗: %w", err)
	}

	// 2. 等待認證回覆
	_ = conn.SetReadDeadline(time.Now().Add(15 * time.Second))
	var ackEnv protocol.Envelope
	if err := conn.ReadJSON(&ackEnv); err != nil {
		return fmt.Errorf("讀取認證回覆失敗: %w", err)
	}
	_ = conn.SetReadDeadline(time.Time{})

	if ackEnv.Type != protocol.MsgTypeAuthAck {
		return fmt.Errorf("非預期的認證回覆類型: %s", ackEnv.Type)
	}
	var ack protocol.AuthAckPayload
	if err := json.Unmarshal(ackEnv.Payload, &ack); err != nil {
		return fmt.Errorf("解析認證回覆失敗: %w", err)
	}
	if !ack.Accepted {
		return fmt.Errorf("Panel 拒絕節點連線: %s", ack.Message)
	}

	// 首次註冊、憑證輪替或重連同步時，持久化至 node.db 並即時套用至記憶體服務
	if ack.NodeID != "" {
		c.svc.SetNodeID(ack.NodeID)
		_ = c.svc.Store().SetMeta(ctx, metaKeyNodeID, ack.NodeID)
	}
	if ack.NodeSecret != "" {
		_ = c.svc.Store().SetMeta(ctx, metaKeyNodeSecret, ack.NodeSecret)
	}
	if enrollmentToken != "" {
		_ = c.svc.Store().SetMeta(ctx, metaKeyLastEnrollHash, security.SHA256Hex(enrollmentToken))
	}
	if ack.SigningSecret != "" {
		_ = c.svc.Store().SetMeta(ctx, metaKeySigningSecret, ack.SigningSecret)
		if signer, err := security.NewNodeTokenSigner(ack.SigningSecret); err == nil {
			c.svc.SetSigner(signer)
		}
	}
	if ack.Config != nil {
		c.persistAndApplyConfig(ctx, ack.Config)
	}

	c.connected.Store(true)
	defer c.connected.Store(false)

	// 註冊背景校驗完成回呼，讓遠端 Node 完成大檔校驗後立即透過 WSS 同步給 Panel
	c.svc.SetCallbacks(func(uploadID, objectID, sha256Hex string, sizeBytes int64, verifyErr error) {
		p := protocol.UploadCompletedPayload{
			UploadID:  uploadID,
			ObjectID:  objectID,
			SHA256:    sha256Hex,
			SizeBytes: sizeBytes,
		}
		if verifyErr != nil {
			p.Error = verifyErr.Error()
		}
		raw, _ := json.Marshal(p)
		_ = c.sendEnvelope(conn, protocol.Envelope{
			ID:              uuid.NewString(),
			ProtocolVersion: protocol.ProtocolVersion,
			Type:            protocol.MsgTypeUploadCompleted,
			NodeID:          c.svc.NodeID(),
			Timestamp:       time.Now().UTC().Unix(),
			Payload:         raw,
		})
	}, nil)

	c.logger.Info("已成功連線至 Panel 控制通道", "node_id", c.svc.NodeID(), "panel_url", c.cfg.PanelURL)

	// 3. 啟動心跳與資源監控背景迴圈，並在 ctx 取消時主動關閉 conn 以解除 ReadJSON 阻塞（確保優雅關機）
	loopCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	go func() {
		<-loopCtx.Done()
		_ = conn.Close()
	}()
	go c.runHeartbeats(loopCtx, conn)
	go c.runStatsReporter(loopCtx, conn)

	// 4. 持續接收 Panel 管理指令
	for {
		var env protocol.Envelope
		if err := conn.ReadJSON(&env); err != nil {
			return err
		}
		if env.Type == protocol.MsgTypeCommand {
			go c.handleCommand(loopCtx, conn, env)
		}
	}
}

func (c *Client) persistAndApplyConfig(ctx context.Context, snap *protocol.NodeConfigSnapshot) {
	if snap == nil {
		return
	}
	if raw, err := json.Marshal(snap); err == nil {
		_ = c.svc.Store().SetMeta(ctx, metaKeyConfigSnapshot, string(raw))
	}
	c.svc.ApplyConfig(snap, c.cfg.StorageReservedGB*1024*1024*1024)
}

func (c *Client) runHeartbeats(ctx context.Context, conn *websocket.Conn) {
	interval := protocol.HeartbeatInterval
	if c.cfg.PanelViaCloudflare {
		interval = protocol.CloudflareHeartbeatInterval
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			_ = c.sendEnvelope(conn, protocol.Envelope{
				ID:              uuid.NewString(),
				ProtocolVersion: protocol.ProtocolVersion,
				Type:            protocol.MsgTypeHeartbeat,
				NodeID:          c.svc.NodeID(),
				Timestamp:       time.Now().UTC().Unix(),
			})
		}
	}
}

func (c *Client) runStatsReporter(ctx context.Context, conn *websocket.Conn) {
	sendOnce := func() {
		stats, err := c.svc.GetStats(ctx)
		if err != nil {
			c.logger.Warn("收集節點統計失敗", "error", err)
			return
		}
		raw, _ := json.Marshal(stats)
		_ = c.sendEnvelope(conn, protocol.Envelope{
			ID:              uuid.NewString(),
			ProtocolVersion: protocol.ProtocolVersion,
			Type:            protocol.MsgTypeStatsReport,
			NodeID:          c.svc.NodeID(),
			Timestamp:       time.Now().UTC().Unix(),
			Payload:         raw,
		})
	}

	sendOnce()
	ticker := time.NewTicker(protocol.StatsReportInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			sendOnce()
		}
	}
}

func (c *Client) handleCommand(ctx context.Context, conn *websocket.Conn, env protocol.Envelope) {
	var cmd protocol.CommandPayload
	if err := json.Unmarshal(env.Payload, &cmd); err != nil {
		c.logger.Warn("解析管理指令失敗", "error", err)
		return
	}

	isNew, err := c.svc.Store().RecordCommandIfNew(ctx, cmd.CommandID, cmd.Action)
	if err != nil {
		c.logger.Error("記錄管理指令失敗", "command_id", cmd.CommandID, "error", err)
		return
	}

	ackStatus := "accepted"
	if !isNew {
		ackStatus = "duplicate"
	}
	ackRaw, _ := json.Marshal(protocol.CommandAckPayload{
		CommandID: cmd.CommandID,
		Status:    ackStatus,
	})
	_ = c.sendEnvelope(conn, protocol.Envelope{
		ID:              uuid.NewString(),
		ProtocolVersion: protocol.ProtocolVersion,
		Type:            protocol.MsgTypeCommandAck,
		NodeID:          c.svc.NodeID(),
		Timestamp:       time.Now().UTC().Unix(),
		Payload:         ackRaw,
	})

	if !isNew {
		return
	}

	var resultData json.RawMessage
	var execErr error

	switch cmd.Action {
	case protocol.CmdGetStats:
		stats, err := c.svc.GetStats(ctx)
		if err != nil {
			execErr = err
		} else {
			resultData, _ = json.Marshal(stats)
		}
	case protocol.CmdCreateUpload, protocol.CmdMirror:
		var req protocol.UploadRequest
		if err := json.Unmarshal(cmd.Data, &req); err != nil {
			execErr = err
		} else {
			execErr = c.svc.CreateUpload(ctx, req)
		}
	case protocol.CmdCreateArchive:
		var req protocol.ArchiveRequest
		if err := json.Unmarshal(cmd.Data, &req); err != nil {
			execErr = err
		} else {
			execErr = c.svc.CreateArchive(ctx, req)
		}
	case protocol.CmdSaveInlineObject:
		var req protocol.SaveInlineObjectRequest
		if err := json.Unmarshal(cmd.Data, &req); err != nil {
			execErr = err
		} else {
			res, err := c.svc.SaveInline(ctx, req)
			if err != nil {
				execErr = err
			} else {
				resultData, _ = json.Marshal(res)
			}
		}
	case protocol.CmdDeleteObject:
		var payload struct {
			ObjectID string `json:"object_id"`
		}
		if err := json.Unmarshal(cmd.Data, &payload); err != nil {
			execErr = err
		} else {
			execErr = c.svc.DeleteObject(ctx, payload.ObjectID)
		}
	case protocol.CmdVerifyObject:
		var payload struct {
			ObjectID string `json:"object_id"`
		}
		if err := json.Unmarshal(cmd.Data, &payload); err != nil {
			execErr = err
		} else {
			execErr = c.svc.VerifyObject(ctx, payload.ObjectID)
		}
	case protocol.CmdCancelJob:
		var payload struct {
			JobID string `json:"job_id"`
		}
		if err := json.Unmarshal(cmd.Data, &payload); err != nil {
			execErr = err
		} else {
			execErr = c.svc.CancelJob(ctx, payload.JobID)
		}
	case protocol.CmdVault:
		var req protocol.VaultRequest
		if err := json.Unmarshal(cmd.Data, &req); err != nil {
			execErr = err
		} else {
			var n int64
			n, execErr = c.svc.Vault(ctx, req)
			resultData, _ = json.Marshal(n)
		}
	case protocol.CmdPullObject:
		var req protocol.PullObjectRequest
		if err := json.Unmarshal(cmd.Data, &req); err != nil {
			execErr = err
		} else {
			execErr = c.svc.PullObject(ctx, req)
		}
	case protocol.CmdSyncConfig:
		var snap protocol.NodeConfigSnapshot
		if err := json.Unmarshal(cmd.Data, &snap); err != nil {
			execErr = err
		} else {
			c.persistAndApplyConfig(ctx, &snap)
		}
	default:
		execErr = fmt.Errorf("不支援的管理指令類型: %s", cmd.Action)
	}

	resPayload := protocol.CommandResultPayload{
		CommandID: cmd.CommandID,
		Success:   execErr == nil,
		Data:      resultData,
	}
	if execErr != nil {
		resPayload.Error = execErr.Error()
		_ = c.svc.Store().UpdateCommandStatus(ctx, cmd.CommandID, "failed", "", execErr.Error())
	} else {
		_ = c.svc.Store().UpdateCommandStatus(ctx, cmd.CommandID, "completed", string(resultData), "")
	}

	resRaw, _ := json.Marshal(resPayload)
	_ = c.sendEnvelope(conn, protocol.Envelope{
		ID:              uuid.NewString(),
		ProtocolVersion: protocol.ProtocolVersion,
		Type:            protocol.MsgTypeCommandRes,
		NodeID:          c.svc.NodeID(),
		Timestamp:       time.Now().UTC().Unix(),
		Payload:         resRaw,
	})
}

func (c *Client) sendEnvelope(conn *websocket.Conn, env protocol.Envelope) error {
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	_ = conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
	return conn.WriteJSON(env)
}
