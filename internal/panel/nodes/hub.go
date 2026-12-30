package nodes

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/websocket"
	"github.com/mycloud/mycloud/internal/panel/domain"
	"github.com/mycloud/mycloud/internal/panel/events"
	"github.com/mycloud/mycloud/internal/shared/config"
	"github.com/mycloud/mycloud/internal/shared/protocol"
	"github.com/mycloud/mycloud/internal/shared/security"
	"github.com/mycloud/mycloud/internal/shared/version"
)

// Manager 統一管理 All-in-One 內建節點（LocalNodeClient）與所有外部 WSS 節點（RemoteNodeClient）。
type Manager struct {
	store              domain.Store
	broker             *events.Broker
	logger             *slog.Logger
	signingSecret      string
	globalTransferMode config.TransferMode

	mu                sync.RWMutex
	localNodeID       string
	localClient       protocol.NodeClient
	remoteConns       map[string]*remoteConn
	latestStats       map[string]protocol.NodeStats
	metricsHistory    map[string][]NodeMetricPoint
	alertCooldowns    map[string]time.Time
	onUploadCompleted func(uploadID, objectID, sha256Hex string, sizeBytes int64, err error)
	onAlert           func(ctx context.Context, title, description string) error
}

// SetGlobalTransferMode 設定 Panel 全域預設傳輸模式，供 transfer_mode=inherit 的節點解析有效模式。
func (m *Manager) SetGlobalTransferMode(mode config.TransferMode) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if mode != "" {
		m.globalTransferMode = mode
	}
}

// BuildConfigSnapshot 依 Panel 資料庫紀錄建構下發給 Node 的最新設定快照。
func (m *Manager) BuildConfigSnapshot(node *domain.Node) *protocol.NodeConfigSnapshot {
	if node == nil {
		return nil
	}
	m.mu.RLock()
	globalMode := m.globalTransferMode
	m.mu.RUnlock()
	if globalMode == "" {
		globalMode = config.TransferModeCloudflare
	}

	effectiveMode := string(globalMode)
	if node.TransferMode != "" && node.TransferMode != "inherit" {
		effectiveMode = node.TransferMode
	}

	var maxChunkBytes int64
	if effectiveMode == string(config.TransferModeCloudflare) {
		maxChunkBytes = 64 * 1024 * 1024 // Cloudflare 單片 64 MiB 安全上限
	}

	cfgVer := node.ConfigVersion
	if cfgVer <= 0 {
		cfgVer = 1
	}

	return &protocol.NodeConfigSnapshot{
		Name:                 node.Name,
		Region:               node.Region,
		PublicURL:            node.PublicURL,
		StorageLimitBytes:    node.StorageLimitBytes,
		StorageReservedBytes: node.StorageReservedBytes,
		TransferMode:         effectiveMode,
		MaxChunkBytes:        maxChunkBytes,
		ConfigVersion:        cfgVer,
	}
}

// SyncNodeConfig 主動透過 WSS 控制通道將最新節點設定快照熱推送至在線的外部節點。
func (m *Manager) SyncNodeConfig(ctx context.Context, node *domain.Node) error {
	if node == nil || node.IsLocal {
		return nil
	}
	m.mu.RLock()
	rc, online := m.remoteConns[node.ID]
	m.mu.RUnlock()
	if !online {
		return nil // 離線節點將於下次連線認證時透過 AuthAck 自動取得最新快照
	}
	snap := m.BuildConfigSnapshot(node)
	_, err := rc.sendCommand(ctx, protocol.CmdSyncConfig, snap)
	if err != nil {
		m.logger.Warn("熱推送節點設定失敗（節點下次重連將自動同步）", "node_id", node.ID, "error", err)
	}
	return err
}

// DisconnectNode 立即中斷指定外部節點的 WSS 連線（用於憑證輪替或停用節點時強制踢除舊連線）。
func (m *Manager) DisconnectNode(nodeID string) {
	m.mu.Lock()
	rc, ok := m.remoteConns[nodeID]
	if ok {
		delete(m.remoteConns, nodeID)
	}
	m.mu.Unlock()
	if ok && rc.conn != nil {
		_ = rc.conn.Close()
		m.logger.Info("已強制中斷外部節點控制通道連線", "node_id", nodeID)
	}
}

// CloseAll 關閉所有在線外部節點的 WSS 控制通道，供伺服器安全關機時釋放長連線資源。
func (m *Manager) CloseAll() {
	m.mu.Lock()
	conns := make([]*remoteConn, 0, len(m.remoteConns))
	for id, rc := range m.remoteConns {
		conns = append(conns, rc)
		delete(m.remoteConns, id)
	}
	m.mu.Unlock()

	for _, rc := range conns {
		if rc != nil && rc.conn != nil {
			_ = rc.conn.Close()
		}
	}
}

// SetUploadCompletedHandler 設定遠端 Node 背景校驗完成時的同步回呼。
func (m *Manager) SetUploadCompletedHandler(fn func(uploadID, objectID, sha256Hex string, sizeBytes int64, err error)) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.onUploadCompleted = fn
}

type remoteConn struct {
	nodeID  string
	conn    *websocket.Conn
	writeMu sync.Mutex

	pendingMu sync.Mutex
	pending   map[string]chan protocol.CommandResultPayload
}

// NewManager 建立節點管理與 WSS Hub。
func NewManager(store domain.Store, broker *events.Broker, signingSecret string, logger *slog.Logger) *Manager {
	return &Manager{
		store:              store,
		broker:             broker,
		logger:             logger,
		signingSecret:      signingSecret,
		globalTransferMode: config.TransferModeCloudflare,
		remoteConns:        make(map[string]*remoteConn),
		latestStats:        make(map[string]protocol.NodeStats),
		metricsHistory:     make(map[string][]NodeMetricPoint),
		alertCooldowns:     make(map[string]time.Time),
	}
}

// RegisterLocalNode 在 All-in-One 模式下掛載內建本機節點，並確保 panel.db 有對應紀錄。
func (m *Manager) RegisterLocalNode(ctx context.Context, name, region, publicURL string, limitGB int64, client protocol.NodeClient) (*domain.Node, error) {
	now := time.Now().UTC()
	local, err := m.store.GetLocalNode(ctx)
	if errors.Is(err, domain.ErrNotFound) {
		local = &domain.Node{
			ID:                uuid.NewString(),
			Name:              name,
			Region:            region,
			IsLocal:           true,
			PublicURL:         publicURL,
			Status:            domain.NodeStatusOnline,
			AllowNewDrives:    true,
			MaintenanceMode:   false,
			StorageLimitBytes: limitGB * 1024 * 1024 * 1024,
			Version:           version.Version,
			LastHeartbeatAt:   &now,
			CreatedAt:         now,
			UpdatedAt:         now,
		}
		if err := m.store.CreateNode(ctx, local); err != nil {
			return nil, fmt.Errorf("建立內建節點紀錄失敗: %w", err)
		}
	} else if err != nil {
		return nil, err
	} else {
		_ = m.store.UpdateNodeHeartbeat(ctx, local.ID, domain.NodeStatusOnline, version.Version, -1, now)
	}

	m.mu.Lock()
	m.localNodeID = local.ID
	m.localClient = client
	m.mu.Unlock()

	if stats, err := client.GetStats(ctx); err == nil {
		stats.NodeID = local.ID
		m.mu.Lock()
		m.latestStats[local.ID] = stats
		m.mu.Unlock()
	}

	return local, nil
}

// ClientForNode 依節點類型自動回傳 LocalNodeClient 或 RemoteNodeClient。
func (m *Manager) ClientForNode(nodeID string) (protocol.NodeClient, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	if m.localClient != nil && nodeID == m.localNodeID {
		return m.localClient, nil
	}
	if rc, ok := m.remoteConns[nodeID]; ok {
		return &remoteNodeClient{rc: rc}, nil
	}
	return nil, errors.New("目標儲存節點目前離線或未連線")
}

// EnrichNodes 將即時監控統計與即時連線狀態合併至節點清單。
func (m *Manager) EnrichNodes(ctx context.Context, list []domain.Node) []domain.Node {
	m.mu.RLock()
	localID := m.localNodeID
	localClient := m.localClient
	m.mu.RUnlock()

	if localClient != nil && localID != "" {
		if stats, err := localClient.GetStats(ctx); err == nil {
			stats.NodeID = localID
			m.mu.Lock()
			m.latestStats[localID] = stats
			m.mu.Unlock()
		}
	}

	m.mu.RLock()
	defer m.mu.RUnlock()
	for i := range list {
		if st, ok := m.latestStats[list[i].ID]; ok {
			copied := st
			list[i].Stats = &copied
			list[i].StorageUsedBytes = copied.Capacity.UsedBytes
		}
		if list[i].IsLocal && localClient != nil {
			if list[i].MaintenanceMode {
				list[i].Status = domain.NodeStatusMaintenance
			} else if list[i].Status != domain.NodeStatusDisabled {
				list[i].Status = domain.NodeStatusOnline
			}
		} else if _, online := m.remoteConns[list[i].ID]; online {
			if list[i].MaintenanceMode {
				list[i].Status = domain.NodeStatusMaintenance
			} else if list[i].Status != domain.NodeStatusDisabled {
				list[i].Status = domain.NodeStatusOnline
			}
		}
	}
	return list
}

// StartMonitor 啟動背景健康巡檢：定期更新內建節點心跳，並將逾時 60 秒的外部節點標記為離線。
func (m *Manager) StartMonitor(ctx context.Context) {
	ticker := time.NewTicker(15 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			m.checkNodes(ctx)
		}
	}
}

func (m *Manager) checkNodes(ctx context.Context) {
	now := time.Now().UTC()

	m.mu.RLock()
	localID := m.localNodeID
	localClient := m.localClient
	m.mu.RUnlock()

	if localClient != nil && localID != "" {
		start := time.Now()
		if stats, err := localClient.GetStats(ctx); err == nil {
			latMs := time.Since(start).Milliseconds()
			localNode, _ := m.store.GetNodeByID(ctx, localID)
			var limitBytes int64
			localName := "local-node"
			if localNode != nil {
				limitBytes = localNode.StorageLimitBytes
				localName = localNode.Name
			}
			m.RecordMetrics(ctx, localID, localName, limitBytes, stats, latMs)
			_ = m.store.UpdateNodeHeartbeat(ctx, localID, domain.NodeStatusOnline, stats.Version, stats.Capacity.UsedBytes, now)
		}
	}

	list, err := m.store.ListNodes(ctx)
	if err != nil {
		return
	}
	for _, n := range list {
		if n.IsLocal || n.Status == domain.NodeStatusPending || n.Status == domain.NodeStatusDisabled {
			continue
		}
		if n.LastHeartbeatAt != nil && now.Sub(*n.LastHeartbeatAt) > protocol.OfflineThreshold {
			if n.Status != domain.NodeStatusOffline {
				_ = m.store.UpdateNodeHeartbeat(ctx, n.ID, domain.NodeStatusOffline, n.Version, -1, *n.LastHeartbeatAt)
				if m.broker != nil {
					m.broker.PublishToAdmins("node.offline", map[string]any{"node_id": n.ID, "name": n.Name})
				}
				m.emitAlert(
					ctx,
					"offline:"+n.ID,
					"MyCloud 節點離線告警",
					fmt.Sprintf("外部儲存節點 **%s**（地區：%s）已超過 %s 未回報心跳，已標記為離線狀態。", n.Name, n.Region, protocol.OfflineThreshold),
				)
			}
		}
	}
}

var wsUpgrader = websocket.Upgrader{
	ReadBufferSize:  8192,
	WriteBufferSize: 8192,
	CheckOrigin:     func(r *http.Request) bool { return true }, // Node 連線走獨立憑證驗證而非瀏覽器 Cookie
}

// HandleWS 處理外部 Node 主動連線至 /ws/node/v1 的持久控制通道。
func (m *Manager) HandleWS(w http.ResponseWriter, r *http.Request) {
	conn, err := wsUpgrader.Upgrade(w, r, nil)
	if err != nil {
		m.logger.Warn("升級 Node WebSocket 連線失敗", "error", err)
		return
	}
	defer conn.Close()
	conn.SetReadLimit(protocol.WSControlMaxMessageBytes)

	// 1. 等待 Node 認證訊息（限時 15 秒）
	_ = conn.SetReadDeadline(time.Now().Add(15 * time.Second))
	var authEnv protocol.Envelope
	if err := conn.ReadJSON(&authEnv); err != nil {
		m.logger.Warn("讀取 Node 認證訊息失敗", "error", err)
		return
	}
	_ = conn.SetReadDeadline(time.Time{})

	if authEnv.Type != protocol.MsgTypeAuth {
		_ = m.sendAuthAck(conn, protocol.AuthAckPayload{Accepted: false, Message: "第一則訊息必須為 node.auth"})
		return
	}

	var authPayload protocol.AuthPayload
	if err := json.Unmarshal(authEnv.Payload, &authPayload); err != nil {
		_ = m.sendAuthAck(conn, protocol.AuthAckPayload{Accepted: false, Message: "無法解析認證格式"})
		return
	}

	node, newSecret, err := m.authenticateNode(r.Context(), authPayload)
	if err != nil {
		m.logger.Warn("Node 認證失敗", "node_id", authPayload.NodeID, "error", err)
		_ = m.sendAuthAck(conn, protocol.AuthAckPayload{Accepted: false, Message: err.Error()})
		return
	}

	if err := m.sendAuthAck(conn, protocol.AuthAckPayload{
		Accepted:      true,
		NodeID:        node.ID,
		NodeSecret:    newSecret,
		SigningSecret: security.DeriveNodeSecret(m.signingSecret, node.ID),
		Config:        m.BuildConfigSnapshot(node),
		Message:       "節點認證成功",
	}); err != nil {
		return
	}

	rc := &remoteConn{
		nodeID:  node.ID,
		conn:    conn,
		pending: make(map[string]chan protocol.CommandResultPayload),
	}

	m.mu.Lock()
	if old, exists := m.remoteConns[node.ID]; exists {
		_ = old.conn.Close()
	}
	m.remoteConns[node.ID] = rc
	m.mu.Unlock()

	m.logger.Info("外部儲存節點已連線", "node_id", node.ID, "name", node.Name)
	if m.broker != nil {
		m.broker.PublishToAdmins("node.online", map[string]any{"node_id": node.ID, "name": node.Name})
	}

	defer func() {
		m.mu.Lock()
		if cur, ok := m.remoteConns[node.ID]; ok && cur == rc {
			delete(m.remoteConns, node.ID)
		}
		m.mu.Unlock()
		_ = m.store.UpdateNodeHeartbeat(context.Background(), node.ID, domain.NodeStatusOffline, node.Version, -1, time.Now().UTC())
		m.logger.Info("外部儲存節點已離線", "node_id", node.ID, "name", node.Name)
		if m.broker != nil {
			m.broker.PublishToAdmins("node.offline", map[string]any{"node_id": node.ID, "name": node.Name})
		}
	}()

	// 2. 持續讀取心跳、監控指標與指令回報
	for {
		var env protocol.Envelope
		if err := conn.ReadJSON(&env); err != nil {
			return
		}
		now := time.Now().UTC()

		switch env.Type {
		case protocol.MsgTypeHeartbeat:
			_ = m.store.UpdateNodeHeartbeat(r.Context(), node.ID, domain.NodeStatusOnline, node.Version, -1, now)
		case protocol.MsgTypeStatsReport:
			var stats protocol.NodeStats
			if err := json.Unmarshal(env.Payload, &stats); err == nil {
				m.RecordMetrics(r.Context(), node.ID, node.Name, node.StorageLimitBytes, stats, 0)
				_ = m.store.UpdateNodeHeartbeat(r.Context(), node.ID, domain.NodeStatusOnline, stats.Version, stats.Capacity.UsedBytes, now)
			}
		case protocol.MsgTypeCommandAck:
			var ack protocol.CommandAckPayload
			if err := json.Unmarshal(env.Payload, &ack); err == nil {
				m.logger.Debug("收到節點指令 ACK", "node_id", node.ID, "command_id", ack.CommandID, "status", ack.Status)
			}
		case protocol.MsgTypeCommandRes:
			var res protocol.CommandResultPayload
			if err := json.Unmarshal(env.Payload, &res); err == nil {
				rc.deliverResult(res)
			}
		case protocol.MsgTypeUploadCompleted:
			var p protocol.UploadCompletedPayload
			if err := json.Unmarshal(env.Payload, &p); err == nil {
				m.mu.RLock()
				cb := m.onUploadCompleted
				m.mu.RUnlock()
				if cb != nil {
					var vErr error
					if p.Error != "" {
						vErr = errors.New(p.Error)
					}
					go cb(p.UploadID, p.ObjectID, p.SHA256, p.SizeBytes, vErr)
				}
			}
		}
	}
}

func (m *Manager) authenticateNode(ctx context.Context, p protocol.AuthPayload) (*domain.Node, string, error) {
	now := time.Now().UTC()

	// 方式 1：使用一次性 Enrollment Token 進行首次註冊或輪替重綁
	if p.EnrollmentToken != "" {
		tokenHash := security.SHA256Hex(p.EnrollmentToken)
		node, err := m.store.GetNodeByEnrollmentHash(ctx, tokenHash)
		if err != nil {
			return nil, "", errors.New("無效或已使用的節點註冊憑證")
		}
		if node.Status == domain.NodeStatusDisabled {
			return nil, "", errors.New("此節點已被停用")
		}
		if node.EnrollmentExpiresAt != nil && now.After(*node.EnrollmentExpiresAt) {
			return nil, "", errors.New("此註冊憑證已過期，請在 Panel 重新產生密鑰")
		}

		newSecret, err := security.GenerateRandomHex(32)
		if err != nil {
			return nil, "", err
		}
		if err := m.store.CompleteNodeEnrollment(ctx, node.ID, security.SHA256Hex(newSecret), p.PublicURL, p.Version, now); err != nil {
			return nil, "", err
		}
		if node.PublicURL == "" && p.PublicURL != "" {
			node.PublicURL = p.PublicURL
		}
		node.Status = domain.NodeStatusOnline
		node.Version = p.Version
		node.EnrollmentExpiresAt = nil
		return node, newSecret, nil
	}

	// 方式 2：已註冊節點使用 NodeID + NodeSecret 重新連線
	if p.NodeID == "" || p.NodeSecret == "" {
		return nil, "", errors.New("缺少節點身分憑證")
	}
	node, err := m.store.GetNodeByID(ctx, p.NodeID)
	if err != nil {
		return nil, "", errors.New("找不到對應的節點")
	}
	if node.Status == domain.NodeStatusDisabled {
		return nil, "", errors.New("此節點已被停用")
	}
	if node.NodeSecretHash == "" || !security.ConstantTimeEqual(security.SHA256Hex(p.NodeSecret), node.NodeSecretHash) {
		return nil, "", errors.New("節點金鑰驗證失敗")
	}

	_ = m.store.UpdateNodeHeartbeat(ctx, node.ID, domain.NodeStatusOnline, p.Version, -1, now)
	return node, "", nil
}

func (m *Manager) sendAuthAck(conn *websocket.Conn, payload protocol.AuthAckPayload) error {
	raw, _ := json.Marshal(payload)
	return conn.WriteJSON(protocol.Envelope{
		ID:              uuid.NewString(),
		ProtocolVersion: protocol.ProtocolVersion,
		Type:            protocol.MsgTypeAuthAck,
		Timestamp:       time.Now().UTC().Unix(),
		Payload:         raw,
	})
}

func (rc *remoteConn) sendCommand(ctx context.Context, action string, data any) (protocol.CommandResultPayload, error) {
	cmdID := uuid.NewString()
	var dataRaw json.RawMessage
	if data != nil {
		b, err := json.Marshal(data)
		if err != nil {
			return protocol.CommandResultPayload{}, err
		}
		dataRaw = b
	}

	cmdPayload, _ := json.Marshal(protocol.CommandPayload{
		CommandID: cmdID,
		Action:    action,
		Data:      dataRaw,
	})

	ch := make(chan protocol.CommandResultPayload, 1)
	rc.pendingMu.Lock()
	rc.pending[cmdID] = ch
	rc.pendingMu.Unlock()

	defer func() {
		rc.pendingMu.Lock()
		delete(rc.pending, cmdID)
		rc.pendingMu.Unlock()
	}()

	rc.writeMu.Lock()
	_ = rc.conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
	err := rc.conn.WriteJSON(protocol.Envelope{
		ID:              uuid.NewString(),
		ProtocolVersion: protocol.ProtocolVersion,
		Type:            protocol.MsgTypeCommand,
		NodeID:          rc.nodeID,
		Timestamp:       time.Now().UTC().Unix(),
		Payload:         cmdPayload,
	})
	rc.writeMu.Unlock()
	if err != nil {
		return protocol.CommandResultPayload{}, fmt.Errorf("下發指令至節點失敗: %w", err)
	}

	timeout := protocol.CommandDefaultTimeout
	if action == protocol.CmdVault || action == protocol.CmdPullObject {
		timeout = 24 * time.Hour
	}
	timeoutCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	select {
	case res := <-ch:
		if !res.Success {
			return res, errors.New(res.Error)
		}
		return res, nil
	case <-timeoutCtx.Done():
		return protocol.CommandResultPayload{}, errors.New("等待節點回覆指令逾時")
	}
}

func (rc *remoteConn) deliverResult(res protocol.CommandResultPayload) {
	rc.pendingMu.Lock()
	ch, ok := rc.pending[res.CommandID]
	rc.pendingMu.Unlock()
	if ok {
		select {
		case ch <- res:
		default:
		}
	}
}

// remoteNodeClient 實作 protocol.NodeClient，透過 WSS 控制通道派發指令給外部 Node。
type remoteNodeClient struct {
	rc *remoteConn
}

func (c *remoteNodeClient) CreateUpload(ctx context.Context, req protocol.UploadRequest) error {
	action := protocol.CmdCreateUpload
	if req.MirrorURL != "" {
		action = protocol.CmdMirror
	}
	_, err := c.rc.sendCommand(ctx, action, req)
	return err
}

func (c *remoteNodeClient) CreateArchive(ctx context.Context, req protocol.ArchiveRequest) error {
	_, err := c.rc.sendCommand(ctx, protocol.CmdCreateArchive, req)
	return err
}

func (c *remoteNodeClient) SaveInline(ctx context.Context, req protocol.SaveInlineObjectRequest) (protocol.SaveInlineObjectResult, error) {
	res, err := c.rc.sendCommand(ctx, protocol.CmdSaveInlineObject, req)
	if err != nil {
		return protocol.SaveInlineObjectResult{}, err
	}
	var out protocol.SaveInlineObjectResult
	if err := json.Unmarshal(res.Data, &out); err != nil {
		return protocol.SaveInlineObjectResult{}, err
	}
	return out, nil
}

func (c *remoteNodeClient) DeleteObject(ctx context.Context, objectID string) error {
	_, err := c.rc.sendCommand(ctx, protocol.CmdDeleteObject, map[string]string{"object_id": objectID})
	return err
}

func (c *remoteNodeClient) VerifyObject(ctx context.Context, objectID string) error {
	_, err := c.rc.sendCommand(ctx, protocol.CmdVerifyObject, map[string]string{"object_id": objectID})
	return err
}

func (c *remoteNodeClient) CancelJob(ctx context.Context, jobID string) error {
	_, err := c.rc.sendCommand(ctx, protocol.CmdCancelJob, map[string]string{"job_id": jobID})
	return err
}

func (c *remoteNodeClient) PullObject(ctx context.Context, req protocol.PullObjectRequest) error {
	_, err := c.rc.sendCommand(ctx, protocol.CmdPullObject, req)
	return err
}

func (c *remoteNodeClient) GetStats(ctx context.Context) (protocol.NodeStats, error) {
	res, err := c.rc.sendCommand(ctx, protocol.CmdGetStats, nil)
	if err != nil {
		return protocol.NodeStats{}, err
	}
	var stats protocol.NodeStats
	if err := json.Unmarshal(res.Data, &stats); err != nil {
		return protocol.NodeStats{}, err
	}
	return stats, nil
}

func (c *remoteNodeClient) Vault(ctx context.Context, req protocol.VaultRequest) (int64, error) {
	res, e := c.rc.sendCommand(ctx, protocol.CmdVault, req)
	if e != nil {
		return 0, e
	}
	var n int64
	e = json.Unmarshal(res.Data, &n)
	return n, e
}
