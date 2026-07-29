package protocol

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"

	"wx_channel/pkg/clawreq"
	"wx_channel/pkg/hermes"
)

// HTTPDriver 是 HTTP/HTTPS 协议驱动，使用 clawreq (CycleTLS) 提供
// Chrome 112 的 JA3/uTLS 指纹，避免被风控识别为 Go HTTP 客户端。
type HTTPDriver struct {
	mu     sync.Mutex
	client *clawreq.Client
}

// NewHTTPDriver 创建新的 HTTP 协议驱动实例。
func NewHTTPDriver() *HTTPDriver {
	client, _ := clawreq.New(clawreq.Config{
		Profile:         clawreq.ProfileChrome,
		FollowRedirects: true,
	})
	return &HTTPDriver{client: client}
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
// clawreq 会缓冲完整响应体，适用于公众号文章等中小型资源。
func (d *HTTPDriver) Open(ctx context.Context, endpoint hermes.Endpoint, request hermes.ReadRequest) (io.ReadCloser, error) {
	var opts []clawreq.RequestOption
	if request.UseRange {
		opts = append(opts, clawreq.WithHeader("Range", fmt.Sprintf("bytes=%d-%d", request.OffsetStart, request.OffsetEnd)))
	}

	resp, err := d.do(ctx, endpoint, opts...)
	if err != nil {
		return nil, err
	}

	if request.UseRange {
		if resp.StatusCode != http.StatusPartialContent {
			return nil, fmt.Errorf("服务器不支持请求范围，状态码 %d", resp.StatusCode)
		}
		start, end, _, ok := parseContentRange(resp.Header.Get("Content-Range"))
		if !ok || start != request.OffsetStart || end > request.OffsetEnd {
			return nil, errors.New("服务器返回的 Content-Range 与请求不匹配")
		}
	} else if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("服务器返回错误状态码: %d", resp.StatusCode)
	}

	return io.NopCloser(bytes.NewReader(resp.Body)), nil
}

// do 发送 GET 请求。覆盖默认 Accept 头（去掉 image/webp），
// 避免 WeChat CDN 等服务器将图片转码为 webp 格式。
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

	d.mu.Lock()
	defer d.mu.Unlock()
	return d.client.Do(ctx, "GET", endpoint.URL, nil, allOpts...)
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
