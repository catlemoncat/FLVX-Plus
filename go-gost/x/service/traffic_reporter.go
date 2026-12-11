package service

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/go-gost/core/observer/stats"
	"github.com/go-gost/x/config"
	"github.com/go-gost/x/internal/util/crypto"
	"github.com/go-gost/x/registry"
)

// NodeSecretHeader carries the node secret on every HTTP report. The legacy
// "?secret=" query form wrote the secret into every reverse proxy access log in
// front of the panel.
const NodeSecretHeader = "X-Node-Secret"

const (
	flowUploadPath = "/flow/upload"
	flowConfigPath = "/flow/config"
)

var (
	reportMu             sync.RWMutex
	reportHost           string // host[:port] of the panel, no scheme or path
	reportExplicitScheme string // scheme given in the configured address, or ""
	reportSecret         string
	httpAESCrypto        *crypto.AESCrypto // HTTP 上报加密器
)

var reportDo = func(ctx context.Context, req *http.Request, timeout time.Duration) (*http.Response, error) {
	client := &http.Client{
		Timeout: timeout,
	}
	return client.Do(req.WithContext(ctx))
}

// TrafficReportItem 流量报告项（压缩格式）
type TrafficReportItem struct {
	N string `json:"n"` // 服务名（name缩写）
	U int64  `json:"u"` // 上行流量（up缩写）
	D int64  `json:"d"` // 下行流量（down缩写）
}

// SetHTTPReportURL configures the panel address and node secret used by the
// HTTP reporters. The scheme family is resolved by GlobalPanelScheme, shared
// with the WebSocket reporter.
func SetHTTPReportURL(addr string, secret string) {
	host, explicit := normalizeReportAddress(addr)
	if host == "" {
		host = strings.TrimSpace(addr)
	}

	aesCrypto, err := crypto.NewAESCrypto(secret)
	if err != nil {
		fmt.Printf("❌ 创建 HTTP AES 加密器失败: %v\n", err)
		aesCrypto = nil
	} else {
		fmt.Printf("🔐 HTTP AES 加密器创建成功\n")
	}

	reportMu.Lock()
	reportHost = host
	reportExplicitScheme = explicit
	reportSecret = secret
	httpAESCrypto = aesCrypto
	reportMu.Unlock()
}

func reportTarget() (host, explicit, secret string, aesCrypto *crypto.AESCrypto) {
	reportMu.RLock()
	defer reportMu.RUnlock()
	return reportHost, reportExplicitScheme, reportSecret, httpAESCrypto
}

// reportURLs builds the candidate URLs for one panel endpoint in the order
// the scheme resolver dictates (a single URL once a family is explicit or
// pinned).
func reportURLs(host string, explicitScheme string, path string) []string {
	schemes := GlobalPanelScheme().Candidates(explicitScheme)
	urls := make([]string, 0, len(schemes))
	for _, scheme := range schemes {
		urls = append(urls, scheme+"://"+host+path)
	}
	return urls
}

func normalizeReportAddress(addr string) (string, string) {
	raw := strings.TrimSpace(addr)
	if raw == "" {
		return "", ""
	}

	scheme := ""
	if idx := strings.Index(raw, "://"); idx > 0 {
		scheme = strings.ToLower(strings.TrimSpace(raw[:idx]))
		if parsed, err := url.Parse(raw); err == nil {
			if host := strings.TrimSpace(parsed.Host); host != "" {
				return host, scheme
			}
		}
		raw = raw[idx+3:]
	}

	if idx := strings.IndexAny(raw, "/?#"); idx >= 0 {
		raw = raw[:idx]
	}
	return strings.TrimSpace(raw), scheme
}

func urlScheme(rawURL string) string {
	idx := strings.Index(rawURL, "://")
	if idx <= 0 {
		return ""
	}
	return rawURL[:idx]
}

// panelRejectedError marks an answer the panel itself gave (HTTP 2xx with a
// body other than "ok"). Retrying such a batch cannot succeed by itself, as
// opposed to a transport failure.
type panelRejectedError struct {
	url  string
	body string
}

func (e *panelRejectedError) Error() string {
	return fmt.Sprintf("%s => 服务器响应: %s (期望: ok)", e.url, e.body)
}

// IsPanelRejection reports whether err is a definitive rejection by the panel
// (as opposed to a transport or HTTP-level failure).
func IsPanelRejection(err error) bool {
	var rejected *panelRejectedError
	return errors.As(err, &rejected)
}

// postJSONWithFallback posts requestBody to the first working candidate URL.
// All candidates belong to the scheme families allowed by the resolver; when
// one of them succeeds (or the panel answers definitively) the family is
// pinned so later requests never probe the other one.
func postJSONWithFallback(ctx context.Context, urls []string, explicitScheme string, requestBody []byte, userAgent string, timeout time.Duration, extraHeaders http.Header) (bool, error) {
	if len(urls) == 0 {
		return false, fmt.Errorf("上报URL未设置")
	}
	_, _, secret, _ := reportTarget()
	scheme := GlobalPanelScheme()

	var errs []string
	for i, targetURL := range urls {
		req, err := http.NewRequest("POST", targetURL, bytes.NewBuffer(requestBody))
		if err != nil {
			errs = append(errs, fmt.Sprintf("%s => 创建请求失败: %v", targetURL, err))
			if i < len(urls)-1 {
				fmt.Printf("⚠️ HTTP上报尝试失败，准备回退: %s => 创建请求失败: %v\n", targetURL, err)
			}
			continue
		}

		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("User-Agent", userAgent)
		if secret != "" {
			req.Header.Set(NodeSecretHeader, secret)
		}
		for name, values := range extraHeaders {
			for _, v := range values {
				req.Header.Add(name, v)
			}
		}

		resp, err := reportDo(ctx, req, timeout)
		if err != nil {
			errs = append(errs, fmt.Sprintf("%s => 请求失败: %v", targetURL, err))
			if i < len(urls)-1 {
				fmt.Printf("⚠️ HTTP上报尝试失败，准备回退: %s => 请求失败: %v\n", targetURL, err)
			}
			continue
		}

		var responseBytes bytes.Buffer
		_, readErr := responseBytes.ReadFrom(io.LimitReader(resp.Body, 64*1024))
		resp.Body.Close()
		if readErr != nil {
			errs = append(errs, fmt.Sprintf("%s => 读取响应失败: %v", targetURL, readErr))
			if i < len(urls)-1 {
				fmt.Printf("⚠️ HTTP上报尝试失败，准备回退: %s => 读取响应失败: %v\n", targetURL, readErr)
			}
			continue
		}

		if resp.StatusCode < 200 || resp.StatusCode > 299 {
			errs = append(errs, fmt.Sprintf("%s => HTTP响应错误: %d %s", targetURL, resp.StatusCode, resp.Status))
			if i < len(urls)-1 {
				fmt.Printf("⚠️ HTTP上报尝试失败，准备回退: %s => HTTP响应错误: %d %s\n", targetURL, resp.StatusCode, resp.Status)
			}
			continue
		}

		// The panel answered: whichever family carried this request works.
		scheme.Pin(explicitScheme, urlScheme(targetURL))

		responseText := strings.TrimSpace(responseBytes.String())
		if responseText == "ok" {
			if i > 0 {
				fmt.Printf("↪️ HTTP上报已回退到: %s\n", targetURL)
			}
			return true, nil
		}
		return false, &panelRejectedError{url: targetURL, body: responseText}
	}

	return false, fmt.Errorf("发送HTTP请求失败: %s", strings.Join(errs, " | "))
}

// encryptReportBody wraps payload in the AES envelope the panel expects. With
// a configured crypto an encryption failure is an error: the agent must never
// fall back to sending the plaintext report.
func encryptReportBody(aesCrypto *crypto.AESCrypto, payload []byte) ([]byte, error) {
	if aesCrypto == nil {
		return payload, nil
	}
	encryptedData, err := aesCrypto.Encrypt(payload)
	if err != nil {
		return nil, fmt.Errorf("加密上报数据失败: %w", err)
	}
	encryptedMessage := map[string]interface{}{
		"encrypted": true,
		"data":      encryptedData,
		"timestamp": time.Now().Unix(),
	}
	body, err := json.Marshal(encryptedMessage)
	if err != nil {
		return nil, fmt.Errorf("序列化加密上报数据失败: %w", err)
	}
	return body, nil
}

// trafficBatchIDHeader names the header that carries the batch ID of a traffic
// upload. The panel (flowUpload) uses it to count a retried batch only once.
const trafficBatchIDHeader = "X-Flvx-Flow-Batch"

// sendBatchTrafficReport 批量发送多个服务的流量报告到HTTP接口
// batchID 在同一批数据重试期间保持不变，面板据此去重。
func sendBatchTrafficReport(ctx context.Context, batchID string, reportItems []TrafficReportItem) (bool, error) {
	host, explicit, _, aesCrypto := reportTarget()
	if host == "" {
		return false, fmt.Errorf("流量上报URL未设置")
	}

	jsonData, err := json.Marshal(reportItems)
	if err != nil {
		return false, fmt.Errorf("序列化报告数据失败: %v", err)
	}
	requestBody, err := encryptReportBody(aesCrypto, jsonData)
	if err != nil {
		return false, err
	}

	var headers http.Header
	if batchID != "" {
		headers = http.Header{trafficBatchIDHeader: []string{batchID}}
	}
	return postJSONWithFallback(
		ctx,
		reportURLs(host, explicit, flowUploadPath),
		explicit,
		requestBody,
		"GOST-Traffic-Reporter/1.0",
		5*time.Second,
		headers,
	)
}

// sendConfigReport 发送配置报告到HTTP接口
func sendConfigReport(ctx context.Context) (bool, error) {
	host, explicit, _, aesCrypto := reportTarget()
	if host == "" {
		return false, fmt.Errorf("配置上报URL未设置")
	}

	// 获取配置数据
	configData, err := getConfigData()
	if err != nil {
		return false, fmt.Errorf("获取配置数据失败: %v", err)
	}
	requestBody, err := encryptReportBody(aesCrypto, configData)
	if err != nil {
		return false, err
	}

	return postJSONWithFallback(
		ctx,
		reportURLs(host, explicit, flowConfigPath),
		explicit,
		requestBody,
		"Config-Reporter/1.0",
		10*time.Second,
		nil,
	)
}

// StartConfigReporter 启动配置定时上报器（每10分钟上报一次）
func StartConfigReporter(ctx context.Context) {
	if host, _, _, _ := reportTarget(); host == "" {
		fmt.Printf("⚠️ 配置上报URL未设置，跳过定时上报\n")
		return
	}

	fmt.Printf("🚀 配置定时上报器已启动，每10分钟上报一次（WebSocket连接稳定后启动）\n")

	// 创建10分钟定时器
	ticker := time.NewTicker(10 * time.Minute)
	defer ticker.Stop()

	// 立即执行一次配置上报
	go func() {
		success, err := sendConfigReport(ctx)
		if err != nil {
			fmt.Printf("❌ 初始配置上报失败: %v\n", err)
		} else if success {
			fmt.Printf("✅ 初始配置上报成功\n")
		}
	}()

	// 定时上报循环
	for {
		select {
		case <-ticker.C:
			go func() {
				success, err := sendConfigReport(ctx)
				if err != nil {
					fmt.Printf("❌ 定时配置上报失败: %v\n", err)
				} else if success {
					fmt.Printf("✅ 定时配置上报成功\n")
				}
			}()

		case <-ctx.Done():
			fmt.Printf("⏹️ 配置定时上报器已停止\n")
			return
		}
	}
}

// serviceStatus 接口定义
type serviceStatus interface {
	Status() *Status
}

// getConfigResponse 配置响应结构
type getConfigResponse struct {
	Config *config.Config `json:"config"`
}

// getConfigData 获取配置数据（避免循环依赖）
func getConfigData() ([]byte, error) {
	// Reporting is read-only: enriching a detached snapshot must not persist
	// stale state over a config currently being reloaded or acknowledged.
	cfg := config.Global()
	for _, svc := range cfg.Services {
		if svc == nil {
			continue
		}
		s := registry.ServiceRegistry().Get(svc.Name)
		ss, ok := s.(serviceStatus)
		if ok && ss != nil {
			status := ss.Status()
			svc.Status = &config.ServiceStatus{
				CreateTime: status.CreateTime().Unix(),
				State:      string(status.State()),
			}
			if st := status.Stats(); st != nil {
				svc.Status.Stats = &config.ServiceStats{
					TotalConns:   st.Get(stats.KindTotalConns),
					CurrentConns: st.Get(stats.KindCurrentConns),
					TotalErrs:    st.Get(stats.KindTotalErrs),
					InputBytes:   st.Get(stats.KindInputBytes),
					OutputBytes:  st.Get(stats.KindOutputBytes),
				}
			}
			for _, ev := range status.Events() {
				if !ev.Time.IsZero() {
					svc.Status.Events = append(svc.Status.Events, config.ServiceEvent{
						Time: ev.Time.Unix(),
						Msg:  ev.Message,
					})
				}
			}
		}
	}

	var resp getConfigResponse
	resp.Config = cfg

	buf := &bytes.Buffer{}
	resp.Config.Write(buf, "json")
	return buf.Bytes(), nil
}
