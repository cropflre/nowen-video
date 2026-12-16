package service

import (
	"context"
	"errors"
	"fmt"
	"html"
	"io"
	"math/rand"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

// ==================== 统一错误分类 ====================

const (
	JavErrUnrecognized     = "unrecognized"
	JavErrIdentityMismatch = "identity_mismatch"
	JavErrNotFound         = "not_found"
	JavErrAuthRequired     = "auth_required"
	JavErrRateLimited      = "rate_limited"
	JavErrTimeout          = "timeout"
	JavErrParseChanged     = "parse_changed"
	JavErrAssetFailed      = "asset_failed"
	JavErrWriteFailed      = "write_failed"
	JavErrDisabled         = "disabled"
	JavErrNetwork          = "network_error"
)

// JavScrapeError 结构化刮削错误，便于准确提示和按错重试
type JavScrapeError struct {
	Code       string        `json:"code"`
	Source     string        `json:"source,omitempty"`
	Message    string        `json:"message"`
	StatusCode int           `json:"status_code,omitempty"`
	RetryAfter time.Duration `json:"retry_after,omitempty"`
	Err        error         `json:"-"`
}

func (e *JavScrapeError) Error() string {
	if e.Source != "" {
		return fmt.Sprintf("[%s:%s] %s", e.Source, e.Code, e.Message)
	}
	return fmt.Sprintf("[%s] %s", e.Code, e.Message)
}

func (e *JavScrapeError) Unwrap() error { return e.Err }

func newJavError(code, source, msg string, err error) *JavScrapeError {
	return &JavScrapeError{Code: code, Source: source, Message: msg, Err: err}
}

// ClassifyJavError 从任意 error 提取标准错误码
func ClassifyJavError(err error) string {
	if err == nil {
		return ""
	}
	var je *JavScrapeError
	if errors.As(err, &je) && je.Code != "" {
		return je.Code
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return JavErrTimeout
	}
	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		return JavErrTimeout
	}
	msg := strings.ToLower(err.Error())
	switch {
	case strings.Contains(msg, "429") || strings.Contains(msg, "rate limit"):
		return JavErrRateLimited
	case strings.Contains(msg, "401") || strings.Contains(msg, "403") || strings.Contains(msg, "login") || strings.Contains(msg, "cloudflare"):
		return JavErrAuthRequired
	case strings.Contains(msg, "404") || strings.Contains(msg, "未找到"):
		return JavErrNotFound
	case strings.Contains(msg, "timeout") || strings.Contains(msg, "deadline"):
		return JavErrTimeout
	default:
		return JavErrNetwork
	}
}

// ==================== 数据源能力声明与单源测试 ====================

// JavSourceDescriptor 数据源能力声明
type JavSourceDescriptor struct {
	ID                  string   `json:"id"`
	Name                string   `json:"name"`
	SupportedCodeTypes  []string `json:"supported_code_types"`
	SupportedFields     []string `json:"supported_fields"`
	SupportsActorLookup bool     `json:"supports_actor_lookup"`
	RequiresCookie      bool     `json:"requires_cookie"`
	Enabled             bool     `json:"enabled"`
	CircuitOpen         bool     `json:"circuit_open"`
	DefaultURL          string   `json:"default_url"`
	ActiveURL           string   `json:"active_url"`
	Status              string   `json:"status"` // ready / disabled / circuit_open / unconfigured
}

// JavSourceTestResult 单源四项诊断结果（连通、身份匹配、字段解析、图片访问）
type JavSourceTestResult struct {
	Source          string   `json:"source"`
	Code            string   `json:"code"`
	URL             string   `json:"url"`
	ConnectivityOK  bool     `json:"connectivity_ok"`
	IdentityMatchOK bool     `json:"identity_match_ok"`
	ParseOK         bool     `json:"parse_ok"`
	ImageAccessOK   bool     `json:"image_access_ok"`
	ActualCode      string   `json:"actual_code,omitempty"`
	Title           string   `json:"title,omitempty"`
	CoverURL        string   `json:"cover_url,omitempty"`
	ParsedFields    []string `json:"parsed_fields,omitempty"`
	ErrorCode       string   `json:"error_code,omitempty"`
	ErrorMessage    string   `json:"error_message,omitempty"`
	ElapsedMs       int64    `json:"elapsed_ms"`
}

// ListSourceDescriptors 返回所有数据源的能力声明与当前状态
func (s *AdultScraperService) ListSourceDescriptors() []JavSourceDescriptor {
	ac := s.cfg.AdultScraper
	resolve := func(id, custom, def string) (string, bool) {
		if strings.TrimSpace(custom) != "" {
			return strings.TrimRight(strings.TrimSpace(custom), "/"), false
		}
		if s.proxy != nil {
			u := s.proxy.PreferredURL(id)
			if u != "" {
				return strings.TrimRight(u, "/"), s.isSourceCircuitOpen(id)
			}
		}
		return def, s.isSourceCircuitOpen(id)
	}

	build := func(id, name string, enabled bool, custom, def string, codeTypes, fields []string, actorLookup, reqCookie bool) JavSourceDescriptor {
		activeURL, open := resolve(id, custom, def)
		status := "disabled"
		if enabled {
			if open {
				status = "circuit_open"
			} else {
				status = "ready"
			}
		}
		return JavSourceDescriptor{
			ID:                  id,
			Name:                name,
			SupportedCodeTypes:  codeTypes,
			SupportedFields:     fields,
			SupportsActorLookup: actorLookup,
			RequiresCookie:      reqCookie,
			Enabled:             enabled,
			CircuitOpen:         open,
			DefaultURL:          def,
			ActiveURL:           activeURL,
			Status:              status,
		}
	}

	return []JavSourceDescriptor{
		build("javbus", "JavBus", ac.EnableJavBus, ac.JavBusURL, "https://www.javbus.com",
			[]string{"standard", "uncensored", "heyzo", "suren"},
			[]string{"code", "title", "cover", "release_date", "duration", "studio", "label", "series", "director", "actresses", "actor_photos", "genres", "extra_fanart"},
			true, false),
		build("javdb", "JavDB", ac.EnableJavDB, ac.JavDBURL, "https://javdb.com",
			[]string{"standard", "fc2", "uncensored", "heyzo", "suren", "numeric"},
			[]string{"code", "title", "cover", "rating", "release_date", "duration", "studio", "label", "series", "director", "actresses", "actor_photos", "genres", "extra_fanart", "trailer"},
			true, true),
		build("fanza", "FANZA (DMM)", ac.EnableFanza, ac.FanzaURL, "https://www.dmm.co.jp",
			[]string{"standard"},
			[]string{"code", "title", "plot", "cover", "thumb", "rating", "release_date", "duration", "studio", "label", "series", "director", "actresses", "genres", "extra_fanart", "trailer"},
			true, false),
		build("mgstage", "MGStage", ac.EnableMGStage, ac.MGStageURL, "https://www.mgstage.com",
			[]string{"suren", "standard"},
			[]string{"code", "title", "plot", "cover", "thumb", "release_date", "duration", "studio", "label", "series", "actresses", "genres", "extra_fanart", "trailer"},
			false, false),
		build("fc2hub", "FC2Hub", ac.EnableFC2Hub, ac.FC2HubURL, "https://fc2hub.com",
			[]string{"fc2"},
			[]string{"code", "title", "plot", "cover", "release_date", "duration", "studio", "actresses", "genres", "extra_fanart"},
			false, false),
		build("jav321", "JAV321", ac.EnableJav321, ac.Jav321URL, "https://www.jav321.com",
			[]string{"standard", "suren"},
			[]string{"code", "title", "plot", "cover", "rating", "release_date", "duration", "studio", "label", "series", "director", "actresses", "genres", "extra_fanart", "trailer"},
			false, false),
		build("freejavbt", "Freejavbt", ac.EnableFreejavbt, ac.FreejavbtURL, "https://freejavbt.com",
			[]string{"standard", "uncensored", "suren"},
			[]string{"code", "title", "plot", "cover", "rating", "release_date", "duration", "studio", "label", "series", "director", "actresses", "actor_photos", "genres", "extra_fanart", "trailer"},
			false, false),
	}
}

// ==================== 每源限速、并发单飞与安全网络请求 ====================

const (
	maxJavHTMLBytes  = 8 * 1024 * 1024  // 8MB HTML 上限
	maxJavImageBytes = 20 * 1024 * 1024 // 20MB 图片上限
)

type javSourceLimiter struct {
	mu          sync.Mutex
	lastReq     map[string]time.Time
	sourceLocks map[string]*sync.Mutex
}

func newJavSourceLimiter() *javSourceLimiter {
	return &javSourceLimiter{
		lastReq:     make(map[string]time.Time),
		sourceLocks: make(map[string]*sync.Mutex),
	}
}

func (l *javSourceLimiter) lockSource(source string) *sync.Mutex {
	l.mu.Lock()
	defer l.mu.Unlock()
	m, ok := l.sourceLocks[source]
	if !ok {
		m = &sync.Mutex{}
		l.sourceLocks[source] = m
	}
	return m
}

// Acquire 确保每源同时仅 1 个请求且满足最小请求间隔，同时响应 ctx.Done()
func (l *javSourceLimiter) Acquire(ctx context.Context, source string, minIntervalMs, maxIntervalMs int) (func(), error) {
	if minIntervalMs <= 0 {
		minIntervalMs = 0
	}
	if maxIntervalMs < minIntervalMs {
		maxIntervalMs = minIntervalMs
	}
	srcMu := l.lockSource(source)
	srcMu.Lock()

	l.mu.Lock()
	prev := l.lastReq[source]
	l.mu.Unlock()

	if !prev.IsZero() && minIntervalMs > 0 {
		delayMs := minIntervalMs
		if maxIntervalMs > minIntervalMs {
			delayMs += rand.Intn(maxIntervalMs - minIntervalMs + 1)
		}
		waitUntil := prev.Add(time.Duration(delayMs) * time.Millisecond)
		if wait := time.Until(waitUntil); wait > 0 {
			timer := time.NewTimer(wait)
			select {
			case <-ctx.Done():
				timer.Stop()
				srcMu.Unlock()
				return nil, newJavError(JavErrTimeout, source, "请求在限速等待时被取消", ctx.Err())
			case <-timer.C:
			}
		}
	}

	release := func() {
		l.mu.Lock()
		l.lastReq[source] = time.Now()
		l.mu.Unlock()
		srcMu.Unlock()
	}
	return release, nil
}

// javSingleflight 合并相同键的并发查询
type javFlightCall struct {
	done chan struct{}
	val  *AdultMetadata
	err  error
}

type javSingleflight struct {
	mu    sync.Mutex
	calls map[string]*javFlightCall
}

func newJavSingleflight() *javSingleflight {
	return &javSingleflight{calls: make(map[string]*javFlightCall)}
}

func (g *javSingleflight) Do(ctx context.Context, key string, fn func(context.Context) (*AdultMetadata, error)) (*AdultMetadata, error) {
	g.mu.Lock()
	if c, ok := g.calls[key]; ok {
		g.mu.Unlock()
		select {
		case <-c.done:
			return cloneAdultMetadata(c.val), c.err
		case <-ctx.Done():
			return nil, newJavError(JavErrTimeout, "", "并发合并查询被取消", ctx.Err())
		}
	}
	c := &javFlightCall{done: make(chan struct{})}
	g.calls[key] = c
	g.mu.Unlock()

	defer func() {
		g.mu.Lock()
		delete(g.calls, key)
		g.mu.Unlock()
		close(c.done)
	}()

	c.val, c.err = fn(ctx)
	return cloneAdultMetadata(c.val), c.err
}

// sleepWithContext 可取消的睡眠
func sleepWithContext(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return nil
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// parseRetryAfter 解析 HTTP Retry-After 响应头
func parseRetryAfter(header string) time.Duration {
	header = strings.TrimSpace(header)
	if header == "" {
		return 0
	}
	if secs, err := strconv.Atoi(header); err == nil && secs > 0 {
		if secs > 60 {
			secs = 60
		}
		return time.Duration(secs) * time.Second
	}
	if t, err := http.ParseTime(header); err == nil {
		if d := time.Until(t); d > 0 {
			if d > 60*time.Second {
				return 60 * time.Second
			}
			return d
		}
	}
	return 0
}

// validateExternalURL 校验目标 URL 合法性（禁止非 http/https 协议，支持配置或测试地址）
func validateExternalURL(rawURL string) (*url.URL, error) {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return nil, fmt.Errorf("无效 URL: %w", err)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return nil, fmt.Errorf("不支持的协议: %s", u.Scheme)
	}
	if u.Host == "" {
		return nil, fmt.Errorf("URL 缺少主机名")
	}
	return u, nil
}

// isLoginOrChallengeHTML 识别登录页、年龄校验失败页或 Cloudflare 质询页
func isLoginOrChallengeHTML(body string) bool {
	lower := strings.ToLower(body)
	if strings.Contains(lower, "cf-browser-verification") ||
		strings.Contains(lower, "challenges.cloudflare.com") ||
		strings.Contains(lower, "just a moment...") && strings.Contains(lower, "cloudflare") {
		return true
	}
	if strings.Contains(lower, "需要登入") || strings.Contains(lower, "請先登入") ||
		strings.Contains(lower, "please sign in") || strings.Contains(lower, "member login") {
		if !strings.Contains(lower, "video-cover") && !strings.Contains(lower, "bigimage") {
			return true
		}
	}
	return false
}

// getEffectiveHTTPClient 返回应用当前超时与代理配置的 HTTP 客户端，且禁止跨域转发 Cookie。
// 代理优先级：1) 番号刮削专用 ProxyURL -> 2) 系统已配 TMDbNetworkProxy -> 3) 环境变量 HTTP_PROXY/HTTPS_PROXY/ALL_PROXY。
func (s *AdultScraperService) getEffectiveHTTPClient() *http.Client {
	timeoutSec := s.cfg.AdultScraper.RequestTimeout
	if timeoutSec <= 0 {
		timeoutSec = 15
	}
	proxyMode := s.cfg.GetNetworkProxyMode()
	proxyStr := strings.TrimSpace(s.cfg.AdultScraper.ProxyURL)
	useEnvProxy := true
	if proxyStr == "" {
		switch proxyMode {
		case "none":
			useEnvProxy = false
		case "auto":
			useEnvProxy = true
		default:
			proxyStr = strings.TrimSpace(s.cfg.GetTMDbNetworkProxy())
			useEnvProxy = proxyMode != "manual"
		}
	}
	proxyCacheKey := proxyStr
	if proxyCacheKey == "" {
		if useEnvProxy {
			proxyCacheKey = "__env__"
		} else {
			proxyCacheKey = "__direct__"
		}
	}

	s.httpMu.Lock()
	defer s.httpMu.Unlock()

	if s.client != nil && s.clientProxyURL == proxyCacheKey && s.clientTimeout == timeoutSec {
		return s.client
	}

	transport := &http.Transport{
		MaxIdleConns:        16,
		MaxIdleConnsPerHost: 4,
		IdleConnTimeout:     60 * time.Second,
	}
	if proxyStr != "" {
		if pu, err := url.Parse(proxyStr); err == nil && (pu.Scheme == "http" || pu.Scheme == "https" || pu.Scheme == "socks5" || pu.Scheme == "socks5h") {
			transport.Proxy = http.ProxyURL(pu)
		}
	} else if useEnvProxy {
		transport.Proxy = http.ProxyFromEnvironment
	}

	client := &http.Client{
		Timeout:   time.Duration(timeoutSec) * time.Second,
		Transport: transport,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 5 {
				return errors.New("too many redirects")
			}
			// 禁止跨域转发 Cookie，防止凭据泄漏
			if len(via) > 0 && !strings.EqualFold(via[0].URL.Host, req.URL.Host) {
				req.Header.Del("Cookie")
			}
			return nil
		},
	}
	s.client = client
	s.clientProxyURL = proxyCacheKey
	s.clientTimeout = timeoutSec
	return client
}

// isSourceCircuitOpen 检查数据源是否因所有镜像连续失败而处于暂停状态
func (s *AdultScraperService) isSourceCircuitOpen(source string) bool {
	if s.proxy == nil {
		return false
	}
	mirrors := s.proxy.AllMirrors(source)
	if len(mirrors) == 0 {
		return false
	}
	now := time.Now()
	for _, st := range mirrors {
		if st.Healthy && (st.CooldownTo.IsZero() || now.After(st.CooldownTo)) {
			return false
		}
	}
	return true
}

// resolveSourceBaseURL 返回当前源的目标根地址（优先用户配置，其次 AdultProxyManager 健康镜像，最后默认地址）
func (s *AdultScraperService) resolveSourceBaseURL(source, customURL, fallback string) string {
	if u := strings.TrimSpace(customURL); u != "" {
		return strings.TrimRight(u, "/")
	}
	if s.proxy != nil {
		if u := strings.TrimSpace(s.proxy.PreferredURL(source)); u != "" {
			return strings.TrimRight(u, "/")
		}
	}
	return strings.TrimRight(fallback, "/")
}

// doSourceRequest 执行带 ctx、重试（暂时性错误最多额外 2 次）、Retry-After 与安全响应上限的 HTTP 请求
func (s *AdultScraperService) doSourceRequest(ctx context.Context, source string, buildReq func() (*http.Request, error)) (string, int, error) {
	maxRetries := s.cfg.AdultScraper.MaxRetries
	if maxRetries < 0 {
		maxRetries = 0
	}
	if maxRetries > 3 {
		maxRetries = 3
	}
	client := s.getEffectiveHTTPClient()
	var lastErr error
	var lastStatus int

	for attempt := 0; attempt <= maxRetries; attempt++ {
		if err := ctx.Err(); err != nil {
			return "", 0, newJavError(JavErrTimeout, source, "请求已取消或超时", err)
		}

		var release func()
		if s.limiter != nil {
			var err error
			release, err = s.limiter.Acquire(ctx, source, s.cfg.AdultScraper.MinRequestInterval, s.cfg.AdultScraper.MaxRequestInterval)
			if err != nil {
				return "", 0, err
			}
		}

		req, err := buildReq()
		if err != nil {
			if release != nil {
				release()
			}
			return "", 0, newJavError(JavErrNetwork, source, "构造请求失败: "+err.Error(), err)
		}
		if _, err := validateExternalURL(req.URL.String()); err != nil {
			if release != nil {
				release()
			}
			return "", 0, newJavError(JavErrNetwork, source, err.Error(), err)
		}

		req = req.WithContext(ctx)
		resp, err := client.Do(req)
		if release != nil {
			release()
		}

		if err != nil {
			code := JavErrNetwork
			if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
				code = JavErrTimeout
			} else {
				var ne net.Error
				if errors.As(err, &ne) && ne.Timeout() {
					code = JavErrTimeout
				}
			}
			lastErr = newJavError(code, source, "网络请求失败: "+err.Error(), err)
			if errors.Is(ctx.Err(), context.Canceled) {
				return "", 0, lastErr
			}
			if attempt < maxRetries {
				_ = sleepWithContext(ctx, time.Duration(attempt+1)*time.Second)
				continue
			}
			if s.proxy != nil {
				s.proxy.MarkFailure(source, req.URL.Scheme+"://"+req.URL.Host)
			}
			return "", 0, lastErr
		}

		lastStatus = resp.StatusCode
		bodyBytes, readErr := io.ReadAll(io.LimitReader(resp.Body, maxJavHTMLBytes))
		_ = resp.Body.Close()

		if readErr != nil {
			lastErr = newJavError(JavErrNetwork, source, "读取响应失败: "+readErr.Error(), readErr)
			if attempt < maxRetries {
				_ = sleepWithContext(ctx, time.Duration(attempt+1)*time.Second)
				continue
			}
			return "", lastStatus, lastErr
		}

		body := string(bodyBytes)
		switch {
		case resp.StatusCode == http.StatusNotFound:
			return "", resp.StatusCode, newJavError(JavErrNotFound, source, "目标页面不存在 (404)", nil)
		case resp.StatusCode == http.StatusTooManyRequests:
			ra := parseRetryAfter(resp.Header.Get("Retry-After"))
			if ra <= 0 {
				ra = time.Duration(attempt+1) * 2 * time.Second
			}
			je := &JavScrapeError{Code: JavErrRateLimited, Source: source, Message: "触发数据源限流 (429)", StatusCode: 429, RetryAfter: ra}
			if attempt < maxRetries {
				if err := sleepWithContext(ctx, ra); err != nil {
					return "", 429, newJavError(JavErrTimeout, source, "限流退避被取消", err)
				}
				lastErr = je
				continue
			}
			if s.proxy != nil {
				s.proxy.MarkFailure(source, req.URL.Scheme+"://"+req.URL.Host)
			}
			return "", 429, je
		case resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden:
			return "", resp.StatusCode, &JavScrapeError{Code: JavErrAuthRequired, Source: source, Message: fmt.Sprintf("访问受限或需要登录 Cookie (HTTP %d)", resp.StatusCode), StatusCode: resp.StatusCode}
		case resp.StatusCode >= 500:
			lastErr = &JavScrapeError{Code: JavErrNetwork, Source: source, Message: fmt.Sprintf("远端服务暂时不可用 (HTTP %d)", resp.StatusCode), StatusCode: resp.StatusCode}
			if attempt < maxRetries {
				_ = sleepWithContext(ctx, time.Duration(attempt+1)*time.Second)
				continue
			}
			if s.proxy != nil {
				s.proxy.MarkFailure(source, req.URL.Scheme+"://"+req.URL.Host)
			}
			return "", resp.StatusCode, lastErr
		case resp.StatusCode != http.StatusOK:
			return "", resp.StatusCode, &JavScrapeError{Code: JavErrNetwork, Source: source, Message: fmt.Sprintf("返回异常状态码: HTTP %d", resp.StatusCode), StatusCode: resp.StatusCode}
		}

		if isLoginOrChallengeHTML(body) {
			return "", resp.StatusCode, &JavScrapeError{Code: JavErrAuthRequired, Source: source, Message: "目标站点返回登录页或访问验证页", StatusCode: resp.StatusCode}
		}

		if s.proxy != nil {
			s.proxy.MarkSuccess(source, req.URL.Scheme+"://"+req.URL.Host, 0)
		}
		return body, resp.StatusCode, nil
	}

	if lastErr == nil {
		lastErr = newJavError(JavErrNetwork, source, "请求失败", nil)
	}
	return "", lastStatus, lastErr
}

// ==================== 页面实际番号独立提取与身份校验 ====================

var (
	reJavBusActualCode  = regexp.MustCompile(`(?is)識別碼:</span>\s*<span[^>]*>([^<]+)</span>`)
	reJavDBActualCode   = regexp.MustCompile(`(?is)番號[：:]\s*</strong>\s*<span[^>]*class="value"[^>]*>([\s\S]*?)</span>`)
	reJavDBSearchCode   = regexp.MustCompile(`(?is)<div[^>]*class="video-title"[^>]*>[\s\S]*?<strong>([^<]+)</strong>`)
	reJavDBSearchItem   = regexp.MustCompile(`(?is)<a\s+[^>]*href="(/v/[^"]+)"[^>]*class="box"[^>]*>([\s\S]*?)</a>|<a\s+[^>]*class="box"[^>]*href="(/v/[^"]+)"[^>]*>([\s\S]*?)</a>`)
	reFreejavbtItem     = regexp.MustCompile(`(?is)<a[^>]+class="box"[^>]+href="([^"]+)"[^>]*>([\s\S]*?)</a>|<a[^>]+href="([^"]+)"[^>]+class="box"[^>]*>([\s\S]*?)</a>`)
	reFreejavbtCode     = regexp.MustCompile(`(?is)<strong>番号:</strong>\s*<span[^>]*>([^<]+)</span>`)
	reMGStageCode       = regexp.MustCompile(`(?is)<th[^>]*>品番[：:]?\s*</th>\s*<td[^>]*>([^<]+)</td>`)
	reJav321Code        = regexp.MustCompile(`(?is)<b>(?:品番|番号)</b>\s*[:：]\s*([^<\s]+)`)
	reFC2HubItem        = regexp.MustCompile(`(?is)<a[^>]+href="(/article/\d+[^"]*)"[^>]*>([\s\S]*?)</a>`)
)

// verifySourceIdentity 核验页面独立提取的番号是否与查询番号等价；绝不拿查询词回填充当证据！
func verifySourceIdentity(source, expectedCode, extractedCode string) error {
	extractedCode = strings.TrimSpace(stripHTMLTags(extractedCode))
	if extractedCode == "" {
		return newJavError(JavErrParseChanged, source, "页面未提供可验证的番号标识（可能页面结构变化或非详情页）", nil)
	}
	if !CodesEquivalent(expectedCode, extractedCode) {
		return newJavError(JavErrIdentityMismatch, source, fmt.Sprintf("目标番号 %s 与页面实际番号 %s 不一致，已拒绝自动绑定", expectedCode, extractedCode), nil)
	}
	return nil
}

// extractCleanText 解码 HTML 实体并作为纯文本处理，防止第三方脚本或标签注入
func extractCleanText(raw string) string {
	return strings.TrimSpace(html.UnescapeString(stripHTMLTags(raw)))
}

// selectSourcesForCode 根据番号类型选择适配且已启用的数据源顺序
func (s *AdultScraperService) selectSourcesForCode(code string) []string {
	ac := s.cfg.AdultScraper
	info := ParseCodeDetailed(code, JavParseOptions{})
	codeType := info.CodeType

	var order []string
	switch codeType {
	case "fc2":
		order = []string{"fc2hub", "javdb", "javbus", "freejavbt"}
	case "suren":
		order = []string{"mgstage", "javdb", "javbus", "jav321", "freejavbt", "fanza"}
	case "heyzo", "uncensored", "numeric":
		order = []string{"javbus", "javdb", "freejavbt"}
	default:
		order = []string{"javbus", "javdb", "fanza", "jav321", "freejavbt", "mgstage"}
	}

	isEnabled := func(src string) bool {
		switch src {
		case "javbus":
			return ac.EnableJavBus
		case "javdb":
			return ac.EnableJavDB
		case "fanza":
			return ac.EnableFanza
		case "mgstage":
			return ac.EnableMGStage
		case "fc2hub":
			return ac.EnableFC2Hub
		case "jav321":
			return ac.EnableJav321
		case "freejavbt":
			return ac.EnableFreejavbt
		default:
			return false
		}
	}

	out := make([]string, 0, len(order))
	for _, src := range order {
		if isEnabled(src) {
			out = append(out, src)
		}
	}
	return out
}

// scrapeSingleSourceCtx 按名称调用单个数据源（带 ctx、缓存键、身份校验）
func (s *AdultScraperService) scrapeSingleSourceCtx(ctx context.Context, source, code string, bypassCache bool) (*AdultMetadata, error) {
	normCode := NormalizeJavCode(code)
	if normCode == "" {
		return nil, newJavError(JavErrUnrecognized, source, "无效番号", nil)
	}

	configVer := fmt.Sprintf("tr=%t", s.cfg.AdultScraper.EnableTranslate)
	cacheKey := BuildJavCacheKey("jav", source, normCode, "zh", configVer)

	if !bypassCache && s.cache != nil {
		if meta, isNeg, hit := s.cache.GetEntry(cacheKey); hit {
			if isNeg {
				return nil, newJavError(JavErrNotFound, source, "缓存命中：未找到该番号", nil)
			}
			if meta != nil {
				return meta, nil
			}
		}
	}

	run := func(runCtx context.Context) (*AdultMetadata, error) {
		var (
			meta *AdultMetadata
			err  error
		)
		switch source {
		case "javbus":
			meta, err = s.scrapeJavBusCtx(runCtx, normCode)
		case "javdb":
			meta, err = s.scrapeJavDBCtx(runCtx, normCode)
		case "fanza":
			meta, err = s.scrapeFanzaCtx(runCtx, normCode)
		case "mgstage":
			meta, err = s.scrapeMGStageCtx(runCtx, normCode)
		case "fc2hub":
			meta, err = s.scrapeFC2HubCtx(runCtx, normCode)
		case "jav321":
			meta, err = s.scrapeJav321Ctx(runCtx, normCode)
		case "freejavbt":
			meta, err = s.scrapeFreejavbtCtx(runCtx, normCode)
		case "python":
			meta, err = s.scrapePythonServiceCtx(runCtx, normCode)
		default:
			return nil, newJavError(JavErrNotFound, source, "未知数据源: "+source, nil)
		}
		if err != nil {
			// 仅对确定的 not_found 写短 TTL 负缓存；超时、限流、登录失效绝不记为永久无结果
			if s.cache != nil && ClassifyJavError(err) == JavErrNotFound {
				s.cache.PutNegative(cacheKey, defaultNegativeTTL)
			}
			return nil, err
		}
		if meta != nil {
			populateFieldSources(meta, source)
			if s.cache != nil {
				s.cache.Put(cacheKey, meta)
			}
		}
		return meta, nil
	}

	if s.flight != nil && !bypassCache {
		return s.flight.Do(ctx, cacheKey, run)
	}
	return run(ctx)
}

func populateFieldSources(meta *AdultMetadata, source string) {
	if meta == nil {
		return
	}
	if meta.FieldSources == nil {
		meta.FieldSources = make(map[string]string)
	}
	set := func(k string, present bool) {
		if present && meta.FieldSources[k] == "" {
			meta.FieldSources[k] = source
		}
	}
	set("code", meta.Code != "")
	set("title", meta.Title != "")
	set("original_title", meta.OriginalTitle != "")
	set("plot", meta.Plot != "")
	set("cover", meta.Cover != "")
	set("thumb", meta.Thumb != "")
	set("studio", meta.Studio != "")
	set("label", meta.Label != "")
	set("series", meta.Series != "")
	set("director", meta.Director != "")
	set("release_date", meta.ReleaseDate != "")
	set("duration", meta.Duration > 0)
	set("rating", meta.Rating > 0)
	set("actresses", len(meta.Actresses) > 0)
	set("genres", len(meta.Genres) > 0)
	set("extra_fanart", len(meta.ExtraFanart) > 0)
	set("trailer", meta.Trailer != "")
}

// TestSource 对单个数据源执行连通性、身份匹配、字段解析、图片访问四项诊断测试
func (s *AdultScraperService) TestSource(ctx context.Context, source, code string) *JavSourceTestResult {
	start := time.Now()
	source = strings.ToLower(strings.TrimSpace(source))
	if strings.TrimSpace(code) == "" {
		code = "SSIS-001"
	}
	res := &JavSourceTestResult{
		Source: source,
		Code:   NormalizeJavCode(code),
	}
	for _, d := range s.ListSourceDescriptors() {
		if d.ID == source {
			res.URL = d.ActiveURL
			break
		}
	}

	meta, err := s.scrapeSingleSourceCtx(ctx, source, res.Code, true)
	res.ElapsedMs = time.Since(start).Milliseconds()
	if err != nil {
		errCode := ClassifyJavError(err)
		res.ErrorCode = errCode
		res.ErrorMessage = err.Error()
		// 如果返回了 identity_mismatch / parse_changed / not_found / auth_required，说明网络层已连通
		if errCode == JavErrIdentityMismatch || errCode == JavErrParseChanged || errCode == JavErrNotFound || errCode == JavErrAuthRequired {
			res.ConnectivityOK = true
		}
		return res
	}

	res.ConnectivityOK = true
	res.ActualCode = meta.ActualCode
	res.IdentityMatchOK = CodesEquivalent(res.Code, meta.ActualCode)
	res.Title = meta.Title
	res.CoverURL = meta.Cover
	res.ParseOK = meta.Title != ""

	fields := make([]string, 0, len(meta.FieldSources))
	for k := range meta.FieldSources {
		fields = append(fields, k)
	}
	res.ParsedFields = fields

	if meta.Cover != "" {
		coverURL := cleanURL(meta.Cover)
		if _, err := validateExternalURL(coverURL); err == nil {
			req, reqErr := http.NewRequestWithContext(ctx, http.MethodHead, coverURL, nil)
			if reqErr == nil {
				s.applyBrowserHeaders(req)
				req.Header.Set("Referer", inferRefererFromSource(source))
				resp, doErr := s.getEffectiveHTTPClient().Do(req)
				if doErr == nil {
					_ = resp.Body.Close()
					if resp.StatusCode == http.StatusOK || resp.StatusCode == http.StatusPartialContent {
						res.ImageAccessOK = true
					}
				}
			}
		}
	}
	res.ElapsedMs = time.Since(start).Milliseconds()
	return res
}
