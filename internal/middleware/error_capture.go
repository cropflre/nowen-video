package middleware

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"runtime/debug"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/nowen-video/nowen-video/internal/model"
	"go.uber.org/zap"
)

const (
	maxCapturedRequestBodyBytes  = 8 * 1024
	maxCapturedResponseBodyBytes = 4 * 1024
)

// ErrorRecorder 解耦中间件与报错日志服务，避免包循环依赖
type ErrorRecorder interface {
	Record(entry *model.ErrorLog) string
}

// bodyCaptureWriter 仅缓存前 N 字节非流式响应体，用于 4xx/5xx 精准定位返回错误内容
type bodyCaptureWriter struct {
	gin.ResponseWriter
	buf       bytes.Buffer
	truncated bool
}

func (w *bodyCaptureWriter) Write(p []byte) (int, error) {
	if w.buf.Len() < maxCapturedResponseBodyBytes {
		ct := strings.ToLower(w.Header().Get("Content-Type"))
		if ct == "" || strings.Contains(ct, "json") || strings.Contains(ct, "text") || strings.Contains(ct, "xml") || strings.Contains(ct, "problem") {
			remain := maxCapturedResponseBodyBytes - w.buf.Len()
			if len(p) > remain {
				w.buf.Write(p[:remain])
				w.truncated = true
			} else {
				w.buf.Write(p)
			}
		}
	}
	return w.ResponseWriter.Write(p)
}

func (w *bodyCaptureWriter) WriteString(s string) (int, error) {
	return w.Write([]byte(s))
}

// ErrorRecovery 替代默认 gin.Recovery()，捕获 Panic 完整堆栈与请求上下文并写入报错日志
func ErrorRecovery(recorder ErrorRecorder, logger *zap.SugaredLogger) gin.HandlerFunc {
	return func(c *gin.Context) {
		defer func() {
			if recovered := recover(); recovered != nil {
				stack := string(debug.Stack())
				reqID, _ := c.Get("request_id")
				reqIDStr, _ := reqID.(string)

				entry := buildHTTPErrorEntry(c, http.StatusInternalServerError, 0, "", "")
				entry.Source = model.ErrorSourcePanic
				entry.Level = model.ErrorLevelFatal
				entry.ErrorCode = "HTTP_PANIC"
				entry.Title = fmt.Sprintf("服务端 Panic: %v", recovered)
				entry.Message = fmt.Sprintf("panic recovered on %s %s: %v", c.Request.Method, c.Request.URL.Path, recovered)
				entry.StackTrace = stack

				eventID := ""
				if recorder != nil {
					eventID = recorder.Record(entry)
				}
				if logger != nil {
					logger.Errorf("[PANIC] request_id=%s event_id=%s %s %s: %v\n%s",
						reqIDStr, eventID, c.Request.Method, c.Request.URL.Path, recovered, stack)
				}

				if !c.Writer.Written() {
					c.AbortWithStatusJSON(http.StatusInternalServerError, gin.H{
						"error":      "服务器内部发生未捕获异常",
						"request_id": reqIDStr,
						"error_id":   eventID,
					})
				} else {
					c.Abort()
				}
			}
		}()
		c.Next()
	}
}

// ErrorCapture 自动捕获所有 HTTP 4xx / 5xx 错误及 Gin 上下文错误，保留完整脱敏现场
func ErrorCapture(recorder ErrorRecorder) gin.HandlerFunc {
	return func(c *gin.Context) {
		if recorder == nil || shouldSkipErrorCapturePath(c.Request.URL.Path) {
			c.Next()
			return
		}

		start := time.Now()
		reqBody := peekCapturableRequestBody(c.Request)

		writer := &bodyCaptureWriter{ResponseWriter: c.Writer}
		c.Writer = writer

		c.Next()

		status := c.Writer.Status()
		if status < http.StatusBadRequest && len(c.Errors) == 0 {
			return
		}
		// 忽略浏览器常见的非 API 静态资源探测 404（如 /favicon.ico）
		if status == http.StatusNotFound && !strings.HasPrefix(c.Request.URL.Path, "/api/") && !strings.HasPrefix(c.Request.URL.Path, "/emby/") && !strings.HasPrefix(c.Request.URL.Path, "/Users/") {
			return
		}

		latencyMs := time.Since(start).Milliseconds()
		respBody := strings.TrimSpace(writer.buf.String())

		entry := buildHTTPErrorEntry(c, status, latencyMs, reqBody, respBody)
		recorder.Record(entry)
	}
}

func shouldSkipErrorCapturePath(path string) bool {
	return path == "/api/error-logs/report" || path == "/api/ws"
}

func peekCapturableRequestBody(req *http.Request) string {
	if req == nil || req.Body == nil {
		return ""
	}
	method := req.Method
	if method != http.MethodPost && method != http.MethodPut && method != http.MethodPatch && method != http.MethodDelete {
		return ""
	}
	ct := strings.ToLower(req.Header.Get("Content-Type"))
	if strings.Contains(ct, "multipart/form-data") || strings.Contains(ct, "octet-stream") {
		return fmt.Sprintf("[binary/multipart content-type=%s content-length=%d]", ct, req.ContentLength)
	}
	if req.ContentLength > maxCapturedRequestBodyBytes*4 {
		return fmt.Sprintf("[body omitted: content-length=%d]", req.ContentLength)
	}
	raw, err := io.ReadAll(io.LimitReader(req.Body, maxCapturedRequestBodyBytes+1))
	if err != nil {
		return ""
	}
	// 无损恢复 Request.Body 供下游处理器正常读取
	if len(raw) <= maxCapturedRequestBodyBytes {
		req.Body = io.NopCloser(bytes.NewReader(raw))
		return strings.TrimSpace(string(raw))
	}
	req.Body = io.NopCloser(io.MultiReader(bytes.NewReader(raw), req.Body))
	return strings.TrimSpace(string(raw[:maxCapturedRequestBodyBytes])) + "...(truncated)"
}

func buildHTTPErrorEntry(c *gin.Context, status int, latencyMs int64, reqBody, respBody string) *model.ErrorLog {
	level := model.ErrorLevelWarn
	if status >= http.StatusInternalServerError {
		level = model.ErrorLevelError
	}

	reqID, _ := c.Get("request_id")
	reqIDStr, _ := reqID.(string)
	userID, _ := c.Get("user_id")
	userIDStr, _ := userID.(string)
	username, _ := c.Get("username")
	usernameStr, _ := username.(string)
	userRole, _ := c.Get("role")
	userRoleStr, _ := userRole.(string)
	sessionID, _ := c.Get("device_session_id")
	sessionIDStr, _ := sessionID.(string)

	errSummary, errCode := extractErrorFromResponse(respBody)
	if len(c.Errors) > 0 {
		ginErrs := c.Errors.String()
		if errSummary == "" {
			errSummary = ginErrs
		} else {
			errSummary = errSummary + " | gin_errors: " + ginErrs
		}
	}
	if errSummary == "" {
		errSummary = fmt.Sprintf("HTTP %d %s (%s %s)", status, http.StatusText(status), c.Request.Method, c.Request.URL.Path)
	}
	if errCode == "" {
		errCode = fmt.Sprintf("HTTP_%d", status)
	}

	mediaID := firstNonEmpty(c.Param("mediaId"), c.Query("media_id"))
	if mediaID == "" && (strings.Contains(c.FullPath(), "/media/:id") || strings.Contains(c.FullPath(), "/stream/:id") || strings.Contains(c.FullPath(), "/subtitle/:id")) {
		mediaID = c.Param("id")
	}
	libraryID := firstNonEmpty(c.Param("libraryId"), c.Query("library_id"))
	if libraryID == "" && strings.Contains(c.FullPath(), "/libraries/:id") {
		libraryID = c.Param("id")
	}

	headersJSON := collectSafeRequestHeaders(c.Request.Header)

	ctxMap := map[string]any{
		"http_status_text": http.StatusText(status),
		"host":             c.Request.Host,
		"proto":            c.Request.Proto,
		"remote_addr":      c.Request.RemoteAddr,
		"content_length":   c.Request.ContentLength,
	}
	if len(c.Errors) > 0 {
		ctxMap["gin_errors"] = c.Errors.Errors()
	}
	ctxBytes, _ := json.Marshal(ctxMap)

	title := fmt.Sprintf("HTTP %d %s %s — %s", status, c.Request.Method, c.Request.URL.Path, errSummary)

	return &model.ErrorLog{
		Source:         model.ErrorSourceHTTP,
		Level:          level,
		ErrorCode:      errCode,
		Title:          title,
		Message:        errSummary,
		RequestID:      reqIDStr,
		SessionID:      sessionIDStr,
		Method:         c.Request.Method,
		Path:           c.Request.URL.Path,
		Route:          c.FullPath(),
		Query:          c.Request.URL.RawQuery,
		StatusCode:     status,
		LatencyMs:      latencyMs,
		RequestHeaders: headersJSON,
		RequestBody:    reqBody,
		ResponseBody:   respBody,
		UserID:         userIDStr,
		Username:       usernameStr,
		UserRole:       userRoleStr,
		ClientIP:       c.ClientIP(),
		UserAgent:      c.Request.UserAgent(),
		MediaID:        mediaID,
		LibraryID:      libraryID,
		ContextJSON:    string(ctxBytes),
	}
}

func extractErrorFromResponse(respBody string) (msg, code string) {
	if respBody == "" || !strings.HasPrefix(respBody, "{") {
		return "", ""
	}
	var payload map[string]any
	if err := json.Unmarshal([]byte(respBody), &payload); err != nil {
		return "", ""
	}
	if v, ok := payload["error"].(string); ok && strings.TrimSpace(v) != "" {
		msg = strings.TrimSpace(v)
	} else if v, ok := payload["message"].(string); ok && strings.TrimSpace(v) != "" {
		msg = strings.TrimSpace(v)
	}
	if v, ok := payload["code"].(string); ok && strings.TrimSpace(v) != "" {
		code = strings.TrimSpace(v)
	}
	return msg, code
}

func collectSafeRequestHeaders(h http.Header) string {
	allowed := []string{
		"Accept", "Accept-Language", "Content-Type", "Origin", "Referer",
		"Range", "User-Agent", "X-Forwarded-For", "X-Real-Ip", "X-Request-Id",
		"X-Client-Version", "X-Client-Platform", "Sec-Ch-Ua", "Sec-Ch-Ua-Platform",
	}
	result := make(map[string]string, len(allowed))
	for _, key := range allowed {
		if val := strings.TrimSpace(h.Get(key)); val != "" {
			result[key] = val
		}
	}
	raw, _ := json.Marshal(result)
	return string(raw)
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if s := strings.TrimSpace(v); s != "" {
			return s
		}
	}
	return ""
}
