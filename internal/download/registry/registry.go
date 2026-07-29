// Package registry holds platform download-task builder registrations.
package registry

import (
	"encoding/json"
	"fmt"
	"sync"

	"wx_channel/internal/database/model"
	"wx_channel/internal/pipeline"
)

// DownloadResourceInfo 描述一个资源及其镜像端点。
type DownloadResourceInfo struct {
	Resource  model.DownloadResource
	Endpoints []model.DownloadEndpoint
}

// DownloadInfo 下载任务构建结果
type DownloadInfo struct {
	Task      model.DownloadTaskV1
	Resource  model.DownloadResource
	Endpoint  model.DownloadEndpoint
	Resources []DownloadResourceInfo
	// Extension carries content-type-specific data set by platform adapters.
	Extension any `json:"-"`
	// Account for the content
	Account *model.Account `json:"-"`
	// Content is the base content model (common fields).
	Content *model.Content `json:"-"`
}

// PlatformHandler 平台处理器接口。
// 每个平台模块实现此接口，负责解析自身的 scraper 类型并生成下载任务。
type PlatformHandler interface {
	// PlatformID 返回平台唯一标识，如 "wxchannels"、"wx_mp"
	PlatformID() string

	// BuildDownloadTask 根据平台原始内容 JSON 和下载配置，生成 V1 下载模型。
	// contentJSON: 平台 scraper 对象的 JSON 原始数据
	// configJSON: 平台自定义下载配置 JSON（目录、文件名、清晰度、覆盖策略等）
	// Content 和 Account 嵌入在返回的 DownloadInfo 中。
	BuildDownloadTask(contentJSON json.RawMessage, configJSON json.RawMessage) (*DownloadInfo, error)
}

// PostProcessor 后处理接口。平台处理器可选实现此接口，根据上下文配置返回后处理管道。
type PostProcessor interface {
	PostProcessPipeline(pc *pipeline.Context) *pipeline.Pipeline
}

var (
	handlersMu sync.RWMutex
	handlers   = map[string]PlatformHandler{}
)

// Register 注册一个平台处理器。应在 init() 中调用。
func Register(h PlatformHandler) {
	handlersMu.Lock()
	defer handlersMu.Unlock()
	id := h.PlatformID()
	if _, dup := handlers[id]; dup {
		panic(fmt.Sprintf("registry: duplicate platform handler %q", id))
	}
	handlers[id] = h
}

// Get 根据平台 ID 获取处理器，不存在返回 nil。
func Get(platformID string) PlatformHandler {
	handlersMu.RLock()
	defer handlersMu.RUnlock()
	return handlers[platformID]
}
