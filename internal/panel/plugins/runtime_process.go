package plugins

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"sync"
	"sync/atomic"
	"time"

	"github.com/mycloud/mycloud/internal/shared/pluginrpc"
)

const (
	rpcMaxLineBytes       = 4 * 1024 * 1024 // 單則 JSON-RPC 訊息上限 4 MiB
	rpcShutdownGrace      = 3 * time.Second
	rpcHostCallbackTimout = 10 * time.Second
)

// ProcessRuntime 以獨立作業系統子行程執行插件，並透過 stdin/stdout 進行 NDJSON JSON-RPC 2.0 雙向通訊。
// 優點：零 CGO、跨平台支援 Windows/Linux、不限開發語言，且插件崩潰完全隔離不影響主程式。
type ProcessRuntime struct {
	opts      RuntimeOptions
	logger    *slog.Logger
	cmd       *exec.Cmd
	stdin     io.WriteCloser
	writeMu   sync.Mutex
	pendingMu sync.Mutex
	pending   map[string]chan pluginrpc.Message
	nextID    atomic.Uint64
	alive     atomic.Bool
	stopping  atomic.Bool
	done      chan struct{}
	closeOnce sync.Once
}

// NewProcessRuntime 建立獨立子行程插件執行期。
func NewProcessRuntime(opts RuntimeOptions, logger *slog.Logger) (*ProcessRuntime, error) {
	if opts.Manifest == nil {
		return nil, errors.New("缺少插件 Manifest")
	}
	if logger == nil {
		logger = slog.Default()
	}
	return &ProcessRuntime{
		opts:    opts,
		logger:  logger.With("plugin_id", opts.PluginID),
		pending: make(map[string]chan pluginrpc.Message),
		done:    make(chan struct{}),
	}, nil
}

// Start 啟動插件子行程並建立 NDJSON 讀寫迴圈。
func (r *ProcessRuntime) Start(_ context.Context) error {
	binPath, err := r.opts.Manifest.ResolveEntrypoint(r.opts.PluginDir)
	if err != nil {
		return err
	}

	cmd := exec.Command(binPath, r.opts.Manifest.Args...)
	cmd.Dir = r.opts.PluginDir
	configureProcessAttrs(cmd)
	// 僅傳遞最小必要環境變數，避免將 Panel 進程內的敏感金鑰（如 SIGNING_SECRET）洩漏給第三方插件
	cmd.Env = buildSafePluginEnv(r.opts.PluginID, r.opts.PluginDir)

	stdin, err := cmd.StdinPipe()
	if err != nil {
		return fmt.Errorf("建立插件 stdin 管線失敗: %w", err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return fmt.Errorf("建立插件 stdout 管線失敗: %w", err)
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return fmt.Errorf("建立插件 stderr 管線失敗: %w", err)
	}

	if err := cmd.Start(); err != nil {
		return fmt.Errorf("啟動插件子行程失敗: %w", err)
	}

	r.cmd = cmd
	r.stdin = stdin
	r.alive.Store(true)

	// 遵循 Go os/exec 規範：等待 stdout/stderr pipe 讀取完成後再呼叫 cmd.Wait()，避免 pipe 競爭
	var ioWG sync.WaitGroup
	ioWG.Add(2)
	go func() {
		defer ioWG.Done()
		r.readStdoutLoop(stdout)
	}()
	go func() {
		defer ioWG.Done()
		r.readStderrLoop(stderr)
	}()
	go r.waitProcess(&ioWG)

	return nil
}

// Call 向插件發送 JSON-RPC 2.0 請求並等待回應（受 ctx 逾時保護）。
func (r *ProcessRuntime) Call(ctx context.Context, method string, params any, result any) error {
	if !r.alive.Load() {
		return errors.New("插件行程未處於執行中狀態")
	}

	var rawParams json.RawMessage
	if params != nil {
		b, err := json.Marshal(params)
		if err != nil {
			return fmt.Errorf("序列化 RPC 參數失敗: %w", err)
		}
		rawParams = b
	}

	reqID := fmt.Sprintf("host-%d", r.nextID.Add(1))
	ch := make(chan pluginrpc.Message, 1)

	r.pendingMu.Lock()
	r.pending[reqID] = ch
	r.pendingMu.Unlock()

	defer func() {
		r.pendingMu.Lock()
		delete(r.pending, reqID)
		r.pendingMu.Unlock()
	}()

	if err := r.writeMessage(pluginrpc.Message{
		JSONRPC: pluginrpc.JSONRPCVersion,
		ID:      reqID,
		Method:  method,
		Params:  rawParams,
	}); err != nil {
		return err
	}

	select {
	case <-ctx.Done():
		return fmt.Errorf("呼叫插件方法 %s 逾時或已取消: %w", method, ctx.Err())
	case <-r.done:
		return fmt.Errorf("呼叫插件方法 %s 期間插件行程異常結束", method)
	case resp := <-ch:
		if resp.Error != nil {
			return resp.Error
		}
		if result != nil && len(resp.Result) > 0 {
			if err := json.Unmarshal(resp.Result, result); err != nil {
				return fmt.Errorf("解析插件回傳結果失敗: %w", err)
			}
		}
		return nil
	}
}

// Stop 優雅關閉插件：先發送 plugin.shutdown，逾時未結束再強制終止子行程。
func (r *ProcessRuntime) Stop(ctx context.Context) error {
	r.stopping.Store(true)
	if r.alive.Load() {
		shutCtx, cancel := context.WithTimeout(ctx, rpcShutdownGrace)
		_ = r.Call(shutCtx, pluginrpc.MethodPluginShutdown, map[string]any{}, nil)
		cancel()
	}

	r.writeMu.Lock()
	if r.stdin != nil {
		_ = r.stdin.Close()
	}
	r.writeMu.Unlock()

	select {
	case <-r.done:
		return nil
	case <-time.After(rpcShutdownGrace):
		if r.cmd != nil && r.cmd.Process != nil {
			_ = r.cmd.Process.Kill()
		}
		<-r.done
		return nil
	}
}

// Alive 回報插件子行程是否仍在執行。
func (r *ProcessRuntime) Alive() bool {
	return r.alive.Load()
}

func (r *ProcessRuntime) writeMessage(msg pluginrpc.Message) error {
	payload, err := json.Marshal(msg)
	if err != nil {
		return err
	}
	payload = append(payload, '\n')

	r.writeMu.Lock()
	defer r.writeMu.Unlock()
	if r.stdin == nil {
		return errors.New("插件 stdin 已關閉")
	}
	_, err = r.stdin.Write(payload)
	return err
}

func (r *ProcessRuntime) readStdoutLoop(stdout io.Reader) {
	scanner := bufio.NewScanner(stdout)
	scanner.Buffer(make([]byte, 64*1024), rpcMaxLineBytes)

	for scanner.Scan() {
		line := scanner.Bytes()
		if len(line) == 0 {
			continue
		}
		var msg pluginrpc.Message
		if err := json.Unmarshal(line, &msg); err != nil {
			r.logger.Warn("忽略無法解析的插件 stdout 訊息", "error", err)
			continue
		}

		// 若帶有 Method，代表這是插件反呼 Host 的 Request 或 Notification
		if msg.Method != "" {
			go r.handleIncomingCall(msg)
			continue
		}

		// 否則為 Host 請求的 Response
		if msg.ID != "" {
			r.pendingMu.Lock()
			ch, ok := r.pending[msg.ID]
			r.pendingMu.Unlock()
			if ok {
				select {
				case ch <- msg:
				default:
				}
			}
		}
	}
}

func (r *ProcessRuntime) handleIncomingCall(msg pluginrpc.Message) {
	if r.opts.Callback == nil {
		if msg.ID != "" {
			_ = r.writeMessage(pluginrpc.Message{
				JSONRPC: pluginrpc.JSONRPCVersion,
				ID:      msg.ID,
				Error:   &pluginrpc.RPCError{Code: pluginrpc.ErrCodeMethodNotFound, Message: "Host 未提供回呼服務"},
			})
		}
		return
	}

	ctx, cancel := context.WithTimeout(context.Background(), rpcHostCallbackTimout)
	defer cancel()

	res, err := r.opts.Callback(ctx, msg.Method, msg.Params)
	if msg.ID == "" {
		// Notification 不需回覆
		return
	}

	resp := pluginrpc.Message{
		JSONRPC: pluginrpc.JSONRPCVersion,
		ID:      msg.ID,
	}
	if err != nil {
		var rpcErr *pluginrpc.RPCError
		if errors.As(err, &rpcErr) {
			resp.Error = rpcErr
		} else {
			resp.Error = &pluginrpc.RPCError{
				Code:    pluginrpc.ErrCodeInternalError,
				Message: err.Error(),
			}
		}
	} else {
		raw, mErr := json.Marshal(res)
		if mErr != nil {
			resp.Error = &pluginrpc.RPCError{Code: pluginrpc.ErrCodeInternalError, Message: mErr.Error()}
		} else {
			resp.Result = raw
		}
	}
	_ = r.writeMessage(resp)
}

func (r *ProcessRuntime) readStderrLoop(stderr io.Reader) {
	scanner := bufio.NewScanner(stderr)
	scanner.Buffer(make([]byte, 16*1024), 256*1024)
	for scanner.Scan() {
		line := scanner.Text()
		r.logger.Info("plugin stderr", "output", line)
		if r.opts.OnStderr != nil {
			r.opts.OnStderr(line)
		}
	}
}

func (r *ProcessRuntime) waitProcess(ioWG *sync.WaitGroup) {
	if ioWG != nil {
		ioWG.Wait()
	}
	err := r.cmd.Wait()
	r.alive.Store(false)
	r.closeOnce.Do(func() {
		close(r.done)
	})
	if !r.stopping.Load() && r.opts.OnExit != nil {
		r.opts.OnExit(err)
	}
}

// buildSafePluginEnv 建立受限環境變數，僅保留基本系統路徑與插件專屬變數，防止主程序密鑰洩漏。
func buildSafePluginEnv(pluginID, pluginDir string) []string {
	allowKeys := []string{"PATH", "SYSTEMROOT", "TEMP", "TMP", "HOME", "USERPROFILE", "LANG", "LC_ALL", "TZ"}
	env := make([]string, 0, len(allowKeys)+2)
	for _, k := range allowKeys {
		if v := os.Getenv(k); v != "" {
			env = append(env, k+"="+v)
		}
	}
	env = append(env,
		"MYCLOUD_PLUGIN_ID="+pluginID,
		"MYCLOUD_PLUGIN_DIR="+pluginDir,
	)
	return env
}
