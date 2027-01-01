package updater

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/mycloud/mycloud/internal/panel/domain"
	"github.com/mycloud/mycloud/internal/shared/config"
	"github.com/mycloud/mycloud/internal/shared/security"
	"github.com/mycloud/mycloud/internal/shared/version"
)

var (
	repoPattern = regexp.MustCompile(`^[A-Za-z0-9._-]+/[A-Za-z0-9._-]+$`)
	tagPattern  = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)
)

// Service 管理系統版本檢查、GitHub Release 下載實裝、回滾與外部 Webhook 觸發。
type Service struct {
	store          domain.Store
	cfg            *config.Config
	logger         *slog.Logger
	updateRoot     string
	apiBaseURL     string
	targetOS         string
	targetArch       string
	currentVersion   string
	currentCommit    string
	currentBuildTime string
	httpClient       *http.Client

	mu           sync.RWMutex
	onRestart    func()
	state        RunState
	progress     int
	stageMessage string
	targetTag    string
	lastError    string
	lastChecked  *time.Time
	releases     []ReleaseInfo
	logs         []LogEntry
	running      bool
}

// NewService 建立系統更新管理器。
func NewService(store domain.Store, cfg *config.Config, logger *slog.Logger) *Service {
	if logger == nil {
		logger = slog.Default()
	}
	return &Service{
		store:          store,
		cfg:            cfg,
		logger:         logger,
		updateRoot:     resolveUpdateRoot(cfg),
		apiBaseURL:     "https://api.github.com",
		targetOS:         runtime.GOOS,
		targetArch:       runtime.GOARCH,
		currentVersion:   version.Version,
		currentCommit:    version.Commit,
		currentBuildTime: version.BuildTime,
		httpClient:       newGitHubHTTPClient(),
		state:          StateIdle,
		stageMessage:   "尚未執行更新作業",
		logs:           make([]LogEntry, 0, MaxLogEntries),
	}
}

// SetRestartHandler 註冊系統套用更新或回滾完成後的平滑重啟回呼。
func (s *Service) SetRestartHandler(fn func()) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.onRestart = fn
}

func resolveUpdateRoot(cfg *config.Config) string {
	if envRoot := strings.TrimSpace(os.Getenv("UPDATE_ROOT")); envRoot != "" {
		return envRoot
	}
	// Pterodactyl / Docker 容器預設掛載可寫入目錄為 /home/container
	if info, err := os.Stat("/home/container"); err == nil && info.IsDir() {
		return "/home/container/updates"
	}
	if cfg != nil && strings.TrimSpace(cfg.App.DataDir) != "" {
		return filepath.Join(cfg.App.DataDir, "updates")
	}
	return filepath.Join("data", "updates")
}

func newGitHubHTTPClient() *http.Client {
	return &http.Client{
		Timeout: 10 * time.Minute,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 10 {
				return errors.New("重導向次數過多")
			}
			// 僅允許重導向至 HTTPS 的 GitHub 官方下載網域
			if req.URL.Scheme != "https" {
				return errors.New("拒絕重導向至非 HTTPS 位址")
			}
			host := strings.ToLower(req.URL.Hostname())
			if host != "github.com" &&
				host != "api.github.com" &&
				!strings.HasSuffix(host, ".githubusercontent.com") &&
				!strings.HasSuffix(host, ".github.com") {
				return fmt.Errorf("拒絕重導向至非受信任網域: %s", host)
			}
			return nil
		},
	}
}

// GetSettings 讀取並正規化系統更新設定。
func (s *Service) GetSettings(ctx context.Context) Settings {
	settings := DefaultSettings()
	if s.store != nil {
		if raw, ok, err := s.store.GetSetting(ctx, SettingKey); err == nil && ok && strings.TrimSpace(raw) != "" {
			_ = json.Unmarshal([]byte(raw), &settings)
		}
	}
	if strings.TrimSpace(settings.Repo) == "" {
		settings.Repo = DefaultRepo
	}
	if settings.Channel != "main" && settings.Channel != "release" {
		settings.Channel = DefaultChannel
	}
	if settings.WebhookMethod != "GET" && settings.WebhookMethod != "POST" {
		settings.WebhookMethod = "POST"
	}
	return settings
}

// SaveSettings 驗證並持久化系統更新設定；空白憑證欄位沿用既有值，除非顯式指定清除。
func (s *Service) SaveSettings(ctx context.Context, input Settings, clearGitHubToken, clearWebhookAuth bool) (Settings, error) {
	prev := s.GetSettings(ctx)

	repo := strings.TrimSpace(input.Repo)
	if repo == "" {
		repo = DefaultRepo
	}
	if !repoPattern.MatchString(repo) {
		return Settings{}, errors.New("GitHub Repository 格式須為 owner/repo（例如 HimService/HimCloud）")
	}

	channel := strings.ToLower(strings.TrimSpace(input.Channel))
	if channel == "" {
		channel = DefaultChannel
	}
	if channel != "main" && channel != "release" {
		return Settings{}, errors.New("更新通道僅支援 main（自動主線建置）或 release（正式版本）")
	}

	method := strings.ToUpper(strings.TrimSpace(input.WebhookMethod))
	if method == "" {
		method = "POST"
	}
	if method != "POST" && method != "GET" {
		return Settings{}, errors.New("Webhook HTTP 方法僅支援 POST 或 GET")
	}

	webhookURL := strings.TrimSpace(input.WebhookURL)
	if webhookURL != "" {
		u, err := url.Parse(webhookURL)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" {
			return Settings{}, errors.New("Webhook 網址必須為有效的 http:// 或 https:// 位址")
		}
	}

	saved := Settings{
		Repo:                repo,
		Channel:             channel,
		AllowPrerelease:     input.AllowPrerelease,
		GitHubToken:         prev.GitHubToken,
		WebhookURL:          webhookURL,
		WebhookMethod:       method,
		WebhookAuthHeader:   strings.TrimSpace(input.WebhookAuthHeader),
		WebhookAuthValue:    prev.WebhookAuthValue,
		AllowPrivateWebhook: input.AllowPrivateWebhook,
	}

	if clearGitHubToken {
		saved.GitHubToken = ""
	} else if strings.TrimSpace(input.GitHubToken) != "" {
		saved.GitHubToken = strings.TrimSpace(input.GitHubToken)
	}

	if clearWebhookAuth {
		saved.WebhookAuthValue = ""
	} else if strings.TrimSpace(input.WebhookAuthValue) != "" {
		saved.WebhookAuthValue = strings.TrimSpace(input.WebhookAuthValue)
	}

	if s.store != nil {
		raw, err := json.Marshal(saved)
		if err != nil {
			return Settings{}, fmt.Errorf("序列化設定失敗: %w", err)
		}
		if err := s.store.SetSetting(ctx, SettingKey, string(raw)); err != nil {
			return Settings{}, fmt.Errorf("寫入更新設定失敗: %w", err)
		}
	}
	return saved, nil
}

// Status 回傳目前系統版本、環境偵測、進度、本機已安裝版本與遮罩設定。
func (s *Service) Status(ctx context.Context) StatusSnapshot {
	settings := s.GetSettings(ctx)
	env := s.detectEnvironment()
	installed := s.listInstalledReleases(env.ActiveReleaseTag, env.PreviousReleaseTag)
	installedSet := make(map[string]struct{}, len(installed))
	for _, item := range installed {
		installedSet[item.TagName] = struct{}{}
	}

	s.mu.RLock()
	releasesCopy := make([]ReleaseInfo, len(s.releases))
	copy(releasesCopy, s.releases)
	logsCopy := make([]LogEntry, len(s.logs))
	copy(logsCopy, s.logs)
	snap := StatusSnapshot{
		CurrentVersion:    s.currentVersion,
		CurrentCommit:     shortCommit(s.currentCommit),
		CurrentBuildTime:  s.currentBuildTime,
		State:             s.state,
		ProgressPercent:   s.progress,
		StageMessage:      s.stageMessage,
		TargetTag:         s.targetTag,
		LastError:         s.lastError,
		LastCheckedAt:     s.lastChecked,
		InstalledReleases: installed,
		Environment:       env,
		Settings:          settings.Masked(),
		Logs:              logsCopy,
	}
	s.mu.RUnlock()

	var latest *ReleaseInfo
	for i := range releasesCopy {
		key := releasesCopy[i].InstallKey
		if key == "" {
			key = releasesCopy[i].TagName
		}
		_, ok := installedSet[key]
		releasesCopy[i].IsInstalled = ok
		if latest == nil {
			cp := releasesCopy[i]
			latest = &cp
		}
	}
	snap.Releases = releasesCopy
	snap.LatestRelease = latest
	if latest != nil {
		snap.HasUpdate = latest.IsNewer
	}
	return snap
}

func (s *Service) detectEnvironment() EnvironmentInfo {
	mode := "host"
	if os.Getenv("P_SERVER_UUID") != "" || os.Getenv("STARTUP") != "" {
		mode = "pterodactyl"
	} else if _, err := os.Stat("/.dockerenv"); err == nil {
		mode = "docker"
	}

	activeTag := readPointerFile(filepath.Join(s.updateRoot, "current.txt"))
	prevTag := readPointerFile(filepath.Join(s.updateRoot, "previous.txt"))

	// 檢查更新目錄是否可寫入（判斷是否支援容器內/本機 Overlay 更新）
	overlaySupported := false
	if err := os.MkdirAll(s.updateRoot, 0o755); err == nil {
		probe := filepath.Join(s.updateRoot, ".write-probe")
		if f, err := os.Create(probe); err == nil {
			_ = f.Close()
			_ = os.Remove(probe)
			overlaySupported = true
		}
	}

	s.mu.RLock()
	canRestart := s.onRestart != nil
	s.mu.RUnlock()

	return EnvironmentInfo{
		OS:                 s.targetOS,
		Arch:               s.targetArch,
		ExpectedAsset:      ExpectedAssetName(s.targetOS, s.targetArch),
		DeploymentMode:     mode,
		UpdateRoot:         s.updateRoot,
		OverlaySupported:   overlaySupported,
		OverlayActive:      activeTag != "",
		ActiveReleaseTag:   activeTag,
		PreviousReleaseTag: prevTag,
		CanSelfRestart:     canRestart,
	}
}

func readPointerFile(path string) string {
	b, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

func (s *Service) listInstalledReleases(activeTag, prevTag string) []InstalledRelease {
	releasesDir := filepath.Join(s.updateRoot, "releases")
	entries, err := os.ReadDir(releasesDir)
	if err != nil {
		return []InstalledRelease{}
	}
	binName := "mycloud"
	if s.targetOS == "windows" {
		binName = "mycloud.exe"
	}
	out := make([]InstalledRelease, 0, len(entries))
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		tag := entry.Name()
		tagDir := filepath.Join(releasesDir, tag)
		binPath := filepath.Join(tagDir, binName)
		info, err := os.Stat(binPath)
		if err != nil || info.IsDir() {
			continue
		}
		out = append(out, InstalledRelease{
			TagName:     tag,
			InstalledAt: info.ModTime().UTC(),
			IsCurrent:   tag == activeTag,
			IsPrevious:  tag == prevTag,
			BinaryPath:  binPath,
			SizeBytes:   calculateDirSize(tagDir),
		})
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].InstalledAt.After(out[j].InstalledAt)
	})
	return out
}

func (s *Service) appendLog(level, msg string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.logs = append(s.logs, LogEntry{
		Timestamp: time.Now().UTC(),
		Level:     level,
		Message:   msg,
	})
	if len(s.logs) > MaxLogEntries {
		s.logs = s.logs[len(s.logs)-MaxLogEntries:]
	}
}

func (s *Service) setProgress(state RunState, progress int, msg string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.state = state
	s.progress = progress
	s.stageMessage = msg
}

func shortCommit(sha string) string {
	s := strings.TrimSpace(sha)
	if len(s) > 7 {
		return s[:7]
	}
	return s
}

type githubReleasePayload struct {
	TagName     string    `json:"tag_name"`
	Name        string    `json:"name"`
	Body        string    `json:"body"`
	HTMLURL     string    `json:"html_url"`
	Draft       bool      `json:"draft"`
	Prerelease  bool      `json:"prerelease"`
	PublishedAt time.Time `json:"published_at"`
	Assets      []struct {
		Name               string `json:"name"`
		BrowserDownloadURL string `json:"browser_download_url"`
		Size               int64  `json:"size"`
	} `json:"assets"`
}

type rollingManifestPayload struct {
	Channel       string `json:"channel"`
	Commit        string `json:"commit"`
	ShortSHA      string `json:"short_sha"`
	CommitMessage string `json:"commit_message"`
	BuiltAt       string `json:"built_at"`
}

// CheckUpdates 依據所選更新通道（main 主線自動建置 或 release 正式版）查詢最新可用版本並更新快取。
func (s *Service) CheckUpdates(ctx context.Context) (StatusSnapshot, error) {
	settings := s.GetSettings(ctx)

	s.mu.Lock()
	if s.running {
		s.mu.Unlock()
		return s.Status(ctx), errors.New("目前已有更新任務正在執行中，請稍候")
	}
	s.state = StateChecking
	if settings.Channel == "main" {
		s.stageMessage = fmt.Sprintf("正在從 GitHub (%s) 檢查主線自動建置版本...", settings.Repo)
	} else {
		s.stageMessage = fmt.Sprintf("正在從 GitHub (%s) 檢查正式 Release 版本...", settings.Repo)
	}
	s.lastError = ""
	s.mu.Unlock()

	if settings.Channel == "main" {
		return s.checkMainChannel(ctx, settings)
	}
	return s.checkReleaseChannel(ctx, settings)
}

func (s *Service) checkMainChannel(ctx context.Context, settings Settings) (StatusSnapshot, error) {
	endpoint := fmt.Sprintf("%s/repos/%s/releases/tags/%s", strings.TrimRight(s.apiBaseURL, "/"), settings.Repo, RollingReleaseTag)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return s.failCheck(ctx, fmt.Errorf("建立 GitHub API 請求失敗: %w", err))
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "MyCloud-Updater/"+s.currentVersion)
	if settings.GitHubToken != "" {
		req.Header.Set("Authorization", "Bearer "+settings.GitHubToken)
	}

	resp, err := s.httpClient.Do(req)
	if err != nil {
		return s.failCheck(ctx, fmt.Errorf("連線 GitHub 失敗: %w", err))
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusNotFound {
		return s.failCheck(ctx, fmt.Errorf("尚未找到主線自動建置包（%s），請確認 GitHub Actions 的 rolling-bundle 已執行完成", settings.Repo))
	}
	if resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusTooManyRequests {
		return s.failCheck(ctx, errors.New("GitHub API 存取受限或達速率上限，請稍後重試或於下方填入 GitHub Token"))
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return s.failCheck(ctx, fmt.Errorf("GitHub API 回傳異常狀態碼 (%d)", resp.StatusCode))
	}

	var r githubReleasePayload
	if err := json.NewDecoder(io.LimitReader(resp.Body, 2<<20)).Decode(&r); err != nil {
		return s.failCheck(ctx, fmt.Errorf("解析主線更新資訊失敗: %w", err))
	}

	expectedAsset := ExpectedAssetName(s.targetOS, s.targetArch)
	var manifestURL string
	info := ReleaseInfo{
		TagName:     RollingReleaseTag,
		Name:        strings.TrimSpace(r.Name),
		Body:        r.Body,
		HTMLURL:     r.HTMLURL,
		Prerelease:  true,
		PublishedAt: r.PublishedAt,
	}
	for _, asset := range r.Assets {
		if strings.EqualFold(asset.Name, "manifest.json") {
			manifestURL = asset.BrowserDownloadURL
		}
		if strings.EqualFold(asset.Name, expectedAsset) {
			info.AssetName = asset.Name
			info.AssetURL = asset.BrowserDownloadURL
			info.AssetSize = asset.Size
			info.Compatible = true
		}
	}

	remoteShort := ""
	if manifestURL != "" {
		if manifest, mErr := s.fetchRollingManifest(ctx, manifestURL, settings.GitHubToken); mErr == nil && manifest != nil {
			info.CommitSHA = manifest.Commit
			remoteShort = shortCommit(manifest.ShortSHA)
			if remoteShort == "" {
				remoteShort = shortCommit(manifest.Commit)
			}
			if manifest.CommitMessage != "" {
				info.Name = fmt.Sprintf("main @ %s — %s", remoteShort, manifest.CommitMessage)
			}
			if t, tErr := time.Parse(time.RFC3339, manifest.BuiltAt); tErr == nil {
				info.PublishedAt = t
			}
		}
	}

	if remoteShort == "" {
		remoteShort = r.PublishedAt.UTC().Format("200601021504")
	}
	info.InstallKey = "main-" + remoteShort
	if info.Name == "" {
		info.Name = fmt.Sprintf("主線自動建置 (%s)", info.InstallKey)
	}

	localShort := strings.ToLower(shortCommit(s.currentCommit))
	activeTag := readPointerFile(filepath.Join(s.updateRoot, "current.txt"))
	isSameCommit := (localShort != "" && localShort != "dev" && strings.EqualFold(localShort, remoteShort)) ||
		strings.EqualFold(activeTag, info.InstallKey)
	info.IsCurrent = isSameCommit
	info.IsNewer = !isSameCommit

	parsed := []ReleaseInfo{info}
	now := time.Now().UTC()
	s.mu.Lock()
	s.releases = parsed
	s.lastChecked = &now
	s.state = StateIdle
	s.progress = 0
	if info.IsNewer {
		s.stageMessage = fmt.Sprintf("偵測到主線最新建置（%s），可一鍵下載並實裝", info.InstallKey)
	} else {
		s.stageMessage = fmt.Sprintf("目前已是主線最新建置（%s）", info.InstallKey)
	}
	s.mu.Unlock()

	s.appendLog("info", fmt.Sprintf("檢查主線自動建置完成（最新=%s、目前=%s）", info.InstallKey, localShort))
	return s.Status(ctx), nil
}

func (s *Service) fetchRollingManifest(ctx context.Context, manifestURL, token string) (*rollingManifestPayload, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, manifestURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "MyCloud-Updater/"+s.currentVersion)
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := s.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("manifest HTTP %d", resp.StatusCode)
	}
	var m rollingManifestPayload
	if err := json.NewDecoder(io.LimitReader(resp.Body, 64*1024)).Decode(&m); err != nil {
		return nil, err
	}
	return &m, nil
}

func (s *Service) checkReleaseChannel(ctx context.Context, settings Settings) (StatusSnapshot, error) {
	endpoint := fmt.Sprintf("%s/repos/%s/releases?per_page=10", strings.TrimRight(s.apiBaseURL, "/"), settings.Repo)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return s.failCheck(ctx, fmt.Errorf("建立 GitHub API 請求失敗: %w", err))
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "MyCloud-Updater/"+s.currentVersion)
	if settings.GitHubToken != "" {
		req.Header.Set("Authorization", "Bearer "+settings.GitHubToken)
	}

	resp, err := s.httpClient.Do(req)
	if err != nil {
		return s.failCheck(ctx, fmt.Errorf("連線 GitHub Releases 失敗: %w", err))
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusNotFound {
		return s.failCheck(ctx, fmt.Errorf("找不到儲存庫或尚無任何 Release（%s）", settings.Repo))
	}
	if resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusTooManyRequests {
		return s.failCheck(ctx, errors.New("GitHub API 存取受限或達速率上限，請稍後重試或於下方填入 GitHub Token"))
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return s.failCheck(ctx, fmt.Errorf("GitHub API 回傳異常狀態碼 (%d)", resp.StatusCode))
	}

	var rawReleases []githubReleasePayload
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&rawReleases); err != nil {
		return s.failCheck(ctx, fmt.Errorf("解析 GitHub Releases 回應失敗: %w", err))
	}

	expectedAsset := ExpectedAssetName(s.targetOS, s.targetArch)
	parsed := make([]ReleaseInfo, 0, len(rawReleases))
	for _, r := range rawReleases {
		tag := strings.TrimSpace(r.TagName)
		if r.Draft || strings.EqualFold(tag, RollingReleaseTag) {
			continue
		}
		if r.Prerelease && !settings.AllowPrerelease {
			continue
		}
		info := ReleaseInfo{
			TagName:     tag,
			InstallKey:  tag,
			Name:        strings.TrimSpace(r.Name),
			Body:        r.Body,
			HTMLURL:     r.HTMLURL,
			Prerelease:  r.Prerelease,
			PublishedAt: r.PublishedAt,
			IsNewer:     CompareSemver(tag, s.currentVersion) > 0,
			IsCurrent:   CompareSemver(tag, s.currentVersion) == 0,
		}
		if info.Name == "" {
			info.Name = info.TagName
		}
		for _, asset := range r.Assets {
			if strings.EqualFold(asset.Name, expectedAsset) {
				info.AssetName = asset.Name
				info.AssetURL = asset.BrowserDownloadURL
				info.AssetSize = asset.Size
				info.Compatible = true
				break
			}
		}
		parsed = append(parsed, info)
	}

	now := time.Now().UTC()
	s.mu.Lock()
	s.releases = parsed
	s.lastChecked = &now
	s.state = StateIdle
	s.progress = 0
	if len(parsed) == 0 {
		s.stageMessage = "尚未在 GitHub Releases 找到正式發布版本（可切換至「主線自動建置」通道免手動發 Release）"
	} else if parsed[0].IsNewer {
		s.stageMessage = fmt.Sprintf("偵測到新版本 %s，可一鍵下載並實裝", parsed[0].TagName)
	} else {
		s.stageMessage = fmt.Sprintf("目前已是最新版本（%s）", s.currentVersion)
	}
	s.mu.Unlock()

	s.appendLog("info", fmt.Sprintf("檢查正式 Release 完成，共取得 %d 筆紀錄", len(parsed)))
	return s.Status(ctx), nil
}

func (s *Service) failCheck(ctx context.Context, err error) (StatusSnapshot, error) {
	s.mu.Lock()
	s.state = StateError
	s.lastError = err.Error()
	s.stageMessage = "檢查更新失敗"
	s.mu.Unlock()
	s.appendLog("error", err.Error())
	return s.Status(ctx), err
}

// StartApplyRelease 啟動背景非同步下載、解壓、切換 Overlay 並平滑重啟的完整流程。
func (s *Service) StartApplyRelease(ctx context.Context, tag string) error {
	tag = strings.TrimSpace(tag)
	if tag != "" && (!tagPattern.MatchString(tag) || strings.Contains(tag, "..")) {
		return errors.New("無效的版本標籤格式")
	}

	// 若尚未檢查過版本清單，先同步抓取一次
	s.mu.RLock()
	hasReleases := len(s.releases) > 0
	s.mu.RUnlock()
	if !hasReleases {
		if _, err := s.CheckUpdates(ctx); err != nil {
			return err
		}
	}

	s.mu.Lock()
	if s.running {
		s.mu.Unlock()
		return errors.New("已有更新作業正在進行中，請等待完成")
	}
	var chosen *ReleaseInfo
	if tag == "" {
		if len(s.releases) > 0 {
			cp := s.releases[0]
			chosen = &cp
		}
	} else {
		for _, r := range s.releases {
			if r.TagName == tag || r.InstallKey == tag {
				cp := r
				chosen = &cp
				break
			}
		}
	}
	if chosen == nil {
		s.mu.Unlock()
		return errors.New("找不到指定的 Release 版本，請先重新檢查更新")
	}
	if !chosen.Compatible || chosen.AssetURL == "" {
		s.mu.Unlock()
		return fmt.Errorf("版本 %s 未提供符合目前平台（%s/%s）的安裝包 %s",
			chosen.TagName, s.targetOS, s.targetArch, ExpectedAssetName(s.targetOS, s.targetArch))
	}

	s.running = true
	s.state = StateDownloading
	s.progress = 2
	s.targetTag = chosen.TagName
	s.lastError = ""
	s.stageMessage = fmt.Sprintf("準備下載版本 %s...", chosen.TagName)
	s.mu.Unlock()

	settings := s.GetSettings(ctx)
	go s.runApplyPipeline(*chosen, settings)
	return nil
}

func (s *Service) runApplyPipeline(rel ReleaseInfo, settings Settings) {
	defer func() {
		s.mu.Lock()
		s.running = false
		s.mu.Unlock()
	}()

	installKey := strings.TrimSpace(rel.InstallKey)
	if installKey == "" {
		installKey = rel.TagName
	}

	s.appendLog("info", fmt.Sprintf("開始安裝版本 %s（套件：%s）", installKey, rel.AssetName))

	tmpDir := filepath.Join(s.updateRoot, "tmp")
	releasesDir := filepath.Join(s.updateRoot, "releases")
	if err := os.MkdirAll(tmpDir, 0o755); err != nil {
		s.failApply(fmt.Errorf("建立暫存目錄失敗: %w", err))
		return
	}
	if err := os.MkdirAll(releasesDir, 0o755); err != nil {
		s.failApply(fmt.Errorf("建立版本目錄失敗: %w", err))
		return
	}

	archivePath := filepath.Join(tmpDir, installKey+"-"+rel.AssetName)
	defer os.Remove(archivePath)

	// 1. 下載壓縮包（0% -> 70%）
	if err := s.downloadAsset(rel.AssetURL, archivePath, rel.AssetSize, settings.GitHubToken); err != nil {
		s.failApply(err)
		return
	}

	// 2. 解壓並驗證二進位與前端（70% -> 90%）
	s.setProgress(StateExtracting, 75, fmt.Sprintf("正在解壓並驗證 %s...", rel.AssetName))
	s.appendLog("info", "下載完成，正在解壓並驗證執行檔與前端資源...")

	stagingDir := filepath.Join(tmpDir, "stage-"+installKey)
	_ = os.RemoveAll(stagingDir)
	defer os.RemoveAll(stagingDir)

	if _, err := ExtractReleaseArchive(archivePath, stagingDir, s.targetOS); err != nil {
		s.failApply(err)
		return
	}

	// 3. 原子移動至 releases/<installKey> 並切換 current 指標（90% -> 100%）
	s.setProgress(StateApplying, 90, fmt.Sprintf("正在切換系統版本至 %s...", installKey))
	targetDir := filepath.Join(releasesDir, installKey)
	if rmErr := os.RemoveAll(targetDir); rmErr != nil {
		// Windows 上若目前執行中的 .exe 位於同目錄，會遭作業系統鎖定；改用不衝突的新修訂目錄避免更新失敗
		installKey = fmt.Sprintf("%s-r%d", installKey, time.Now().UTC().Unix())
		targetDir = filepath.Join(releasesDir, installKey)
	}
	if err := os.Rename(stagingDir, targetDir); err != nil {
		s.failApply(fmt.Errorf("部署版本目錄失敗: %w", err))
		return
	}

	if err := s.activateReleaseDir(installKey); err != nil {
		s.failApply(err)
		return
	}

	// 自動清理過舊的本機版本（保留最近 N 版並永遠保護目前與上一版），避免磁碟空間與清單無限膨脹
	if pruned, pruneErr := s.pruneInstalledReleasesUnlocked(DefaultMaxRetainedReleases); pruneErr != nil {
		s.appendLog("warn", fmt.Sprintf("自動清理舊版本時發生部分錯誤（不影響本次更新）：%v", pruneErr))
	} else if len(pruned.DeletedTags) > 0 {
		s.appendLog("info", fmt.Sprintf("已自動清理 %d 個過舊本機版本（釋放 %.1f MB）", len(pruned.DeletedTags), float64(pruned.FreedBytes)/(1024*1024)))
	}

	s.appendLog("info", fmt.Sprintf("版本 %s 已就緒，正在觸發服務平滑重啟...", installKey))
	s.triggerGracefulRestart(fmt.Sprintf("已實裝 %s，服務正在重啟中，畫面將於數秒內自動重新連線...", installKey))
}

func (s *Service) downloadAsset(assetURL, destPath string, expectedSize int64, token string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()

	const maxDownloadAttempts = 4
	out, err := os.OpenFile(destPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return fmt.Errorf("建立暫存更新檔失敗: %w", err)
	}
	defer out.Close()

	buf := make([]byte, 64*1024)
	var downloaded int64
	total := expectedSize
	lastReport := time.Now()

	for attempt := 1; attempt <= maxDownloadAttempts; attempt++ {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, assetURL, nil)
		if err != nil {
			return fmt.Errorf("建立下載請求失敗: %w", err)
		}
		req.Header.Set("User-Agent", "MyCloud-Updater/"+s.currentVersion)
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		if downloaded > 0 {
			req.Header.Set("Range", fmt.Sprintf("bytes=%d-", downloaded))
		}

		resp, err := s.httpClient.Do(req)
		if err != nil {
			if attempt == maxDownloadAttempts {
				return fmt.Errorf("下載更新包失敗（已重試 %d 次）: %w", maxDownloadAttempts, err)
			}
			s.appendLog("warn", fmt.Sprintf("下載更新包中斷，將於 2 秒後從 %.1f MB 處自動續傳（第 %d/%d 次）", float64(downloaded)/(1024*1024), attempt, maxDownloadAttempts))
			time.Sleep(time.Duration(attempt) * time.Second)
			continue
		}

		if resp.StatusCode == http.StatusOK && downloaded > 0 {
			// 來源不支援 Range，清空後從頭重下
			if err := out.Truncate(0); err != nil {
				_ = resp.Body.Close()
				return fmt.Errorf("重置暫存檔失敗: %w", err)
			}
			if _, err := out.Seek(0, io.SeekStart); err != nil {
				_ = resp.Body.Close()
				return fmt.Errorf("重設暫存檔指標失敗: %w", err)
			}
			downloaded = 0
		}

		if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusPartialContent {
			statusCode := resp.StatusCode
			_ = resp.Body.Close()
			if (statusCode >= 500 || statusCode == http.StatusTooManyRequests) && attempt < maxDownloadAttempts {
				time.Sleep(time.Duration(attempt) * time.Second)
				continue
			}
			return fmt.Errorf("下載更新包失敗，HTTP 狀態碼：%d", statusCode)
		}

		if resp.StatusCode == http.StatusOK && resp.ContentLength > 0 {
			total = resp.ContentLength
		} else if resp.StatusCode == http.StatusPartialContent && resp.ContentLength > 0 && total <= 0 {
			total = downloaded + resp.ContentLength
		}
		if total > MaxArchiveBytes {
			_ = resp.Body.Close()
			return fmt.Errorf("更新包大小 (%d bytes) 超過系統安全上限", total)
		}

		var streamErr error
		for {
			n, readErr := resp.Body.Read(buf)
			if n > 0 {
				downloaded += int64(n)
				if downloaded > MaxArchiveBytes {
					_ = resp.Body.Close()
					return errors.New("下載大小超過系統安全上限，已中止")
				}
				if _, wErr := out.Write(buf[:n]); wErr != nil {
					_ = resp.Body.Close()
					return fmt.Errorf("寫入暫存檔失敗: %w", wErr)
				}
				if time.Since(lastReport) >= 200*time.Millisecond {
					lastReport = time.Now()
					pct := 35
					if total > 0 {
						pct = 5 + int((downloaded*65)/total)
						if pct > 70 {
							pct = 70
						}
					}
					s.setProgress(StateDownloading, pct, fmt.Sprintf("正在下載更新包（%.1f MB）...", float64(downloaded)/(1024*1024)))
				}
			}
			if errors.Is(readErr, io.EOF) {
				break
			}
			if readErr != nil {
				streamErr = readErr
				break
			}
		}
		_ = resp.Body.Close()

		if streamErr == nil {
			return nil
		}
		if attempt == maxDownloadAttempts {
			return fmt.Errorf("下載串流中斷（已重試 %d 次）: %w", maxDownloadAttempts, streamErr)
		}
		s.appendLog("warn", fmt.Sprintf("下載更新包串流中斷，自動從 %.1f MB 處續傳（第 %d/%d 次）", float64(downloaded)/(1024*1024), attempt, maxDownloadAttempts))
		time.Sleep(time.Duration(attempt) * time.Second)
	}
	return errors.New("下載更新包超過最大重試次數")
}

func (s *Service) activateReleaseDir(tag string) error {
	prevActive := readPointerFile(filepath.Join(s.updateRoot, "current.txt"))
	if prevActive != "" && prevActive != tag {
		_ = os.WriteFile(filepath.Join(s.updateRoot, "previous.txt"), []byte(prevActive+"\n"), 0o644)
	}

	// 在 Unix/容器環境使用原子 Symlink 切換 updates/current -> releases/<tag>
	linkPath := filepath.Join(s.updateRoot, "current")
	relTarget := filepath.Join("releases", tag)
	if runtime.GOOS != "windows" {
		tmpLink := filepath.Join(s.updateRoot, fmt.Sprintf(".current.tmp.%d", time.Now().UnixNano()))
		_ = os.Remove(tmpLink)
		if err := os.Symlink(relTarget, tmpLink); err != nil {
			return fmt.Errorf("建立版本符號連結失敗: %w", err)
		}
		if err := os.Rename(tmpLink, linkPath); err != nil {
			_ = os.Remove(tmpLink)
			return fmt.Errorf("切換版本符號連結失敗: %w", err)
		}
	}

	if err := os.WriteFile(filepath.Join(s.updateRoot, "current.txt"), []byte(tag+"\n"), 0o644); err != nil {
		return fmt.Errorf("寫入目前版本指標失敗: %w", err)
	}
	return nil
}

// Rollback 切換回上一版本、指定已安裝版本，或空字串代表還原至容器映像檔原始版本。
func (s *Service) Rollback(ctx context.Context, targetTag string, restoreBaseImage bool) error {
	s.mu.Lock()
	if s.running {
		s.mu.Unlock()
		return errors.New("目前有更新任務執行中，請稍後再執行回滾")
	}
	s.running = true
	s.lastError = ""
	s.mu.Unlock()

	defer func() {
		s.mu.Lock()
		s.running = false
		s.mu.Unlock()
	}()

	if restoreBaseImage {
		_ = os.Remove(filepath.Join(s.updateRoot, "current"))
		_ = os.Remove(filepath.Join(s.updateRoot, "current.txt"))
		s.appendLog("info", "已清除 Overlay 版本指標，將還原為容器映像檔原始版本")
		s.triggerGracefulRestart("正在還原至容器映像檔原始版本並重啟服務...")
		return nil
	}

	tag := strings.TrimSpace(targetTag)
	if tag == "" {
		tag = readPointerFile(filepath.Join(s.updateRoot, "previous.txt"))
	}
	if tag == "" || !tagPattern.MatchString(tag) || strings.Contains(tag, "..") {
		return errors.New("沒有可回滾的上一版本紀錄")
	}

	binName := "mycloud"
	if s.targetOS == "windows" {
		binName = "mycloud.exe"
	}
	binPath := filepath.Join(s.updateRoot, "releases", tag, binName)
	if info, err := os.Stat(binPath); err != nil || info.IsDir() {
		return fmt.Errorf("找不到版本 %s 的已安裝執行檔，無法回滾", tag)
	}

	if err := s.activateReleaseDir(tag); err != nil {
		return err
	}
	s.appendLog("info", fmt.Sprintf("已將版本回滾至 %s，正在觸發平滑重啟...", tag))
	s.triggerGracefulRestart(fmt.Sprintf("已切換回版本 %s，服務正在重啟中...", tag))
	return nil
}

// DeleteInstalledRelease 刪除指定的本機已安裝舊版本（禁止刪除目前使用中版本）。
func (s *Service) DeleteInstalledRelease(ctx context.Context, targetTag string) (int64, error) {
	tag := strings.TrimSpace(targetTag)
	if tag == "" || !tagPattern.MatchString(tag) || strings.Contains(tag, "..") {
		return 0, errors.New("無效的版本標籤格式")
	}

	s.mu.Lock()
	if s.running {
		s.mu.Unlock()
		return 0, errors.New("目前有更新任務執行中，請稍後再刪除版本")
	}
	s.running = true
	s.mu.Unlock()

	defer func() {
		s.mu.Lock()
		s.running = false
		s.mu.Unlock()
	}()

	activeTag := readPointerFile(filepath.Join(s.updateRoot, "current.txt"))
	if tag == activeTag {
		return 0, errors.New("無法刪除目前正在使用中的版本")
	}

	targetDir := filepath.Join(s.updateRoot, "releases", tag)
	info, err := os.Stat(targetDir)
	if err != nil || !info.IsDir() {
		return 0, fmt.Errorf("找不到已安裝版本 %s", tag)
	}

	freedBytes := calculateDirSize(targetDir)
	if err := os.RemoveAll(targetDir); err != nil {
		return 0, fmt.Errorf("刪除版本 %s 失敗: %w", tag, err)
	}

	// 若刪除的剛好是上一版指標，一併清除避免一鍵回滾指向不存在的目錄
	prevTag := readPointerFile(filepath.Join(s.updateRoot, "previous.txt"))
	if tag == prevTag {
		_ = os.Remove(filepath.Join(s.updateRoot, "previous.txt"))
	}

	s.appendLog("info", fmt.Sprintf("已刪除本機舊版本 %s（釋放 %.1f MB）", tag, float64(freedBytes)/(1024*1024)))
	return freedBytes, nil
}

// PruneInstalledReleases 清理過舊的本機版本，保留最新 keepCount 個版本並永遠保護目前與上一版。
func (s *Service) PruneInstalledReleases(ctx context.Context, keepCount int) (PruneResult, error) {
	s.mu.Lock()
	if s.running {
		s.mu.Unlock()
		return PruneResult{}, errors.New("目前有更新任務執行中，請稍後再執行清理")
	}
	s.running = true
	s.mu.Unlock()

	defer func() {
		s.mu.Lock()
		s.running = false
		s.mu.Unlock()
	}()

	res, err := s.pruneInstalledReleasesUnlocked(keepCount)
	if len(res.DeletedTags) > 0 {
		s.appendLog("info", fmt.Sprintf("已清理 %d 個過舊本機版本，保留 %d 個版本（釋放 %.1f MB）",
			len(res.DeletedTags), res.KeptCount, float64(res.FreedBytes)/(1024*1024)))
	}
	return res, err
}

func (s *Service) pruneInstalledReleasesUnlocked(keepCount int) (PruneResult, error) {
	if keepCount <= 0 {
		keepCount = DefaultMaxRetainedReleases
	}
	activeTag := readPointerFile(filepath.Join(s.updateRoot, "current.txt"))
	prevTag := readPointerFile(filepath.Join(s.updateRoot, "previous.txt"))
	installed := s.listInstalledReleases(activeTag, prevTag)

	res := PruneResult{
		DeletedTags: make([]string, 0),
	}
	var firstErr error
	for idx, item := range installed {
		// 永遠保護目前使用中版本、上一版，以及依時間排序最新的前 keepCount 個版本
		if item.IsCurrent || item.IsPrevious || idx < keepCount {
			res.KeptCount++
			continue
		}
		targetDir := filepath.Join(s.updateRoot, "releases", item.TagName)
		if err := os.RemoveAll(targetDir); err != nil {
			if firstErr == nil {
				firstErr = fmt.Errorf("刪除版本 %s 失敗: %w", item.TagName, err)
			}
			res.KeptCount++
			continue
		}
		res.DeletedTags = append(res.DeletedTags, item.TagName)
		res.FreedBytes += item.SizeBytes
	}
	return res, firstErr
}

// calculateDirSize 遞迴計算目錄內所有檔案總大小（bytes），遇到無法讀取項目則略過。
func calculateDirSize(root string) int64 {
	var total int64
	_ = filepath.WalkDir(root, func(_ string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		if info, statErr := d.Info(); statErr == nil {
			total += info.Size()
		}
		return nil
	})
	return total
}

func (s *Service) triggerGracefulRestart(msg string) {
	s.setProgress(StateRestarting, 100, msg)
	s.mu.RLock()
	fn := s.onRestart
	s.mu.RUnlock()
	if fn != nil {
		// 延遲 800ms 確保 HTTP 回應順利送回管理員瀏覽器，再平滑關閉伺服器並由入口腳本以新版本拉起
		go func() {
			time.Sleep(800 * time.Millisecond)
			fn()
		}()
	} else {
		s.appendLog("warn", "目前模式未掛載自動重啟鉤子，請手動重啟服務使新版本生效")
	}
}

func (s *Service) failApply(err error) {
	s.mu.Lock()
	s.state = StateError
	s.lastError = err.Error()
	s.stageMessage = "更新失敗：" + err.Error()
	s.mu.Unlock()
	s.appendLog("error", err.Error())
	s.logger.Error("system_update_failed", "error", err)
}

// TriggerWebhook 呼叫管理員設定的外部更新 Webhook（例如 Watchtower HTTP API / Portainer / 自訂腳本）。
func (s *Service) TriggerWebhook(ctx context.Context) (int, string, error) {
	settings := s.GetSettings(ctx)
	if strings.TrimSpace(settings.WebhookURL) == "" {
		return 0, "", errors.New("尚未設定外部更新 Webhook 網址，請先儲存設定")
	}

	client := security.NewSafeHTTPClient(30*time.Second, !settings.AllowPrivateWebhook)
	req, err := http.NewRequestWithContext(ctx, settings.WebhookMethod, settings.WebhookURL, nil)
	if err != nil {
		return 0, "", fmt.Errorf("建立 Webhook 請求失敗: %w", err)
	}
	req.Header.Set("User-Agent", "MyCloud-Updater/"+s.currentVersion)
	if settings.WebhookAuthHeader != "" && settings.WebhookAuthValue != "" {
		req.Header.Set(settings.WebhookAuthHeader, settings.WebhookAuthValue)
	}

	s.appendLog("info", fmt.Sprintf("正在觸發外部更新 Webhook (%s %s)...", settings.WebhookMethod, settings.WebhookURL))
	resp, err := client.Do(req)
	if err != nil {
		s.appendLog("error", "呼叫 Webhook 失敗: "+err.Error())
		return 0, "", fmt.Errorf("呼叫外部 Webhook 失敗: %w", err)
	}
	defer resp.Body.Close()

	bodyBytes, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	summary := strings.TrimSpace(string(bodyBytes))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		msg := fmt.Sprintf("Webhook 回傳非成功狀態碼 (%d): %s", resp.StatusCode, summary)
		s.appendLog("error", msg)
		return resp.StatusCode, summary, errors.New(msg)
	}

	s.setProgress(StateWebhookTriggered, 100, fmt.Sprintf("已成功觸發外部更新 Webhook（HTTP %d）", resp.StatusCode))
	s.appendLog("info", fmt.Sprintf("外部更新 Webhook 觸發成功（HTTP %d）", resp.StatusCode))
	return resp.StatusCode, summary, nil
}
