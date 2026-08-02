package protocol

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"wx_channel/pkg/clawreq"
	"wx_channel/pkg/hermes"
)

// HTTPDriver 是 HTTP/HTTPS 协议驱动，使用 clawreq (CycleTLS) 提供
// Chrome 112 的 JA3/uTLS 指纹，避免被风控识别为 Go HTTP 客户端。
// 使用客户端池支持并发 HTTP Range 请求，消除单客户端互斥锁带来的串行瓶颈。
type HTTPDriver struct {
	pool    chan *clawreq.Client
	stdHTTP *http.Client
}

const httpDriverPoolSize = 3

// NewHTTPDriver 创建新的 HTTP 协议驱动实例。
func NewHTTPDriver() *HTTPDriver {
	pool := make(chan *clawreq.Client, httpDriverPoolSize)
	for i := 0; i < httpDriverPoolSize; i++ {
		client, _ := clawreq.New(clawreq.Config{
			Profile:         clawreq.ProfileChrome,
			FollowRedirects: true,
		})
		pool <- client
	}
	return &HTTPDriver{
		pool: pool,
		stdHTTP: &http.Client{
			Timeout: 300 * time.Second,
			Transport: &http.Transport{
				DialContext: (&net.Dialer{
					Timeout: 5 * time.Second,
				}).DialContext,
			},
		},
	}
}

// Protocols 返回该驱动支持的协议标识符。
func (d *HTTPDriver) Protocols() []string { return []string{"http", "https"} }

// prepareProbeSize 探测时下载的字节数，用于 Range 能力检测和 magic bytes 类型检测。
const prepareProbeSize = 512

// Prepare 探测资源的大小、Range 能力、Content-Type 以及前 512 字节（用于 magic bytes 检测）。
func (d *HTTPDriver) Prepare(ctx context.Context, endpoint hermes.Endpoint) (hermes.PreparedResource, error) {
	resp, err := d.do(ctx, endpoint, clawreq.WithHeader("Range", fmt.Sprintf("bytes=0-%d", prepareProbeSize-1)))
	if err != nil {
		return hermes.PreparedResource{}, err
	}

	prepared := hermes.PreparedResource{
		ContentType: resp.Header.Get("Content-Type"),
		ProbeData:   resp.Body,
	}
	if resp.StatusCode == http.StatusPartialContent {
		start, end, total, ok := parseContentRange(resp.Header.Get("Content-Range"))
		if !ok || start != 0 {
			return hermes.PreparedResource{}, errors.New("服务器返回了无效的 Content-Range")
		}
		_ = end // end 取决于实际返回字节数，合法范围 0..prepareProbeSize-1
		prepared.Size = total
		prepared.SupportsRange = true
		return prepared, nil
	}
	if resp.StatusCode == http.StatusRequestedRangeNotSatisfiable {
		var total int64
		if _, scanErr := fmt.Sscanf(strings.TrimSpace(resp.Header.Get("Content-Range")), "bytes */%d", &total); scanErr == nil && total == 0 {
			return prepared, nil
		}
	}
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		if cl := resp.Header.Get("Content-Length"); cl != "" {
			if size, err := strconv.ParseInt(cl, 10, 64); err == nil && size >= 0 {
				prepared.Size = size
			}
		}
		return prepared, nil
	}
	return hermes.PreparedResource{}, fmt.Errorf("资源探测返回状态码 %d", resp.StatusCode)
}

// Open 根据 ReadRequest 下载资源并返回可读数据流。
// 对于 Range 请求（分片下载），使用 net/http 标准库直接发起请求，返回
// resp.Body 实现流式读取，从而在上层下载循环中产生实时进度事件。
// 对于非 Range 请求，仍使用 clawreq 以保留浏览器指纹。
func (d *HTTPDriver) Open(ctx context.Context, endpoint hermes.Endpoint, request hermes.ReadRequest) (io.ReadCloser, error) {
	if request.UseRange {
		return d.openRange(ctx, endpoint, request)
	}
	return d.openFull(ctx, endpoint)
}

// openRange 使用 net/http 标准库发起 Range 请求，返回流式 resp.Body。
// WeChat CDN 的 Range 请求无需浏览器指纹伪装，用标准库即可获得实时进度。
func (d *HTTPDriver) openRange(ctx context.Context, endpoint hermes.Endpoint, request hermes.ReadRequest) (io.ReadCloser, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint.URL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Range", fmt.Sprintf("bytes=%d-%d", request.OffsetStart, request.OffsetEnd))
	req.Header.Set("Accept-Encoding", "identity")
	req.Header.Set("Accept", "*/*")
	for key, value := range endpoint.Headers {
		req.Header.Set(key, value)
	}
	if endpoint.Cookies != "" {
		req.Header.Set("Cookie", endpoint.Cookies)
	}

	resp, err := d.stdHTTP.Do(req)
	if err != nil {
		return nil, err
	}

	if resp.StatusCode != http.StatusPartialContent {
		resp.Body.Close()
		return nil, fmt.Errorf("服务器不支持请求范围，状态码 %d", resp.StatusCode)
	}
	start, end, _, ok := parseContentRange(resp.Header.Get("Content-Range"))
	if !ok || start != request.OffsetStart || end > request.OffsetEnd {
		resp.Body.Close()
		return nil, errors.New("服务器返回的 Content-Range 与请求不匹配")
	}

	return resp.Body, nil
}

// openFull 使用 clawreq 下载完整资源（非 Range），保留浏览器指纹。
func (d *HTTPDriver) openFull(ctx context.Context, endpoint hermes.Endpoint) (io.ReadCloser, error) {
	resp, err := d.do(ctx, endpoint)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("服务器返回错误状态码: %d", resp.StatusCode)
	}
	return io.NopCloser(bytes.NewReader(resp.Body)), nil
}

// do 发送 GET 请求。覆盖默认 Accept 头（去掉 image/webp），
// 避免 WeChat CDN 等服务器将图片转码为 webp 格式。
// 使用客户端池支持并发 HTTP 请求，每个 goroutine 从池中获取独立客户端。
func (d *HTTPDriver) do(ctx context.Context, endpoint hermes.Endpoint, opts ...clawreq.RequestOption) (*clawreq.Response, error) {
	allOpts := make([]clawreq.RequestOption, 0, len(opts)+len(endpoint.Headers)+3)
	allOpts = append(allOpts, clawreq.WithHeader("Accept-Encoding", "identity"))
	allOpts = append(allOpts, clawreq.WithHeader("Accept", "*/*"))
	for key, value := range endpoint.Headers {
		allOpts = append(allOpts, clawreq.WithHeader(key, value))
	}
	if endpoint.Cookies != "" {
		allOpts = append(allOpts, clawreq.WithCookie(endpoint.Cookies))
	}
	allOpts = append(allOpts, opts...)

	client := <-d.pool
	defer func() { d.pool <- client }()
	return client.Do(ctx, "GET", endpoint.URL, nil, allOpts...)
}

func parseContentRange(value string) (start, end, total int64, ok bool) {
	if _, err := fmt.Sscanf(strings.TrimSpace(value), "bytes %d-%d/%d", &start, &end, &total); err != nil {
		return 0, 0, 0, false
	}
	if start < 0 || end < start || total <= end {
		return 0, 0, 0, false
	}
	return start, end, total, true
}
