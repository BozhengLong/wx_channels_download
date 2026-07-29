package types

import (
	"wx_channel/internal/database/model"
)

// DownloadTaskResult 平台处理器构建下载任务的结果。
type DownloadTaskResult struct {
	Task      *model.DownloadTaskV1
	Resources []*ResourceInfo
	// Extension carries content-type-specific data set by platform adapters.
	ContentDetail any
	// Account for the content
	Account *model.Account
	// Content is the base content model (common fields).
	Content *model.Content
}

// ResourceInfo 描述一个资源及其镜像端点。DownloadResource 嵌入，可直接访问 Name/Kind/Size 等字段。
type ResourceInfo struct {
	model.DownloadResource
	Endpoints []model.DownloadEndpoint
}

// NewDownloadTaskResult creates a DownloadTaskResult with the given task-level fields.
func NewDownloadTaskResult(name, uniqueID, platformID, configJSON, metadataJSON string) *DownloadTaskResult {
	return &DownloadTaskResult{
		Task: &model.DownloadTaskV1{
			Name:         name,
			UniqueID:     uniqueID,
			PlatformId:   platformID,
			ConfigJSON:   configJSON,
			MetadataJSON: metadataJSON,
		},
	}
}

// AddResource appends a resource and its endpoints, returning self for chaining.
func (r *DownloadTaskResult) AddResource(resource model.DownloadResource, endpoints ...model.DownloadEndpoint) *DownloadTaskResult {
	r.Resources = append(r.Resources, &ResourceInfo{
		DownloadResource: resource,
		Endpoints:        endpoints,
	})
	return r
}
