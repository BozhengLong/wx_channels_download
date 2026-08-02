package protocol

import (
	"bytes"
	"context"
	"io"

	"wx_channel/pkg/hermes"
)

// InlineDriver 是内联内容协议驱动，用于处理无需网络下载、但需要持久化到本地的资源。
// 内容数据直接存放在 Endpoint.URL 字段中，Prepare 和 Open 均从内存读取。
type InlineDriver struct{}

// NewInlineDriver 创建一个新的内联协议驱动。
func NewInlineDriver() *InlineDriver {
	return &InlineDriver{}
}

// Protocols 返回 inline 协议标识符。
func (d *InlineDriver) Protocols() []string { return []string{"inline"} }

// Prepare 返回内联资源的大小和内容类型。
func (d *InlineDriver) Prepare(ctx context.Context, endpoint hermes.Endpoint) (hermes.PreparedResource, error) {
	data := endpoint.URL
	return hermes.PreparedResource{
		Size:          int64(len(data)),
		SupportsRange: true,
		ContentType:   "text/html",
	}, nil
}

// Open 返回一个从内存数据读取的 ReadCloser，支持 Range 请求。
func (d *InlineDriver) Open(ctx context.Context, endpoint hermes.Endpoint, req hermes.ReadRequest) (io.ReadCloser, error) {
	data := []byte(endpoint.URL)

	start := req.OffsetStart
	end := int64(len(data)) - 1

	if req.OffsetEnd > 0 && req.OffsetEnd < end {
		end = req.OffsetEnd
	}

	if start > end {
		start = end
	}

	return io.NopCloser(bytes.NewReader(data[start : end+1])), nil
}
