package wxmp

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"wx_channel/internal/database/model"
	"wx_channel/internal/download/registry"
	scraper "wx_channel/pkg/scraper/wxmp"
)

func init() {
	registry.Register(&handler{})
}

type handler struct{}

func (h *handler) PlatformID() string { return PlatformID }

func (h *handler) BuildDownloadTask(contentJSON json.RawMessage, config registry.DownloadConfig) (*registry.DownloadInfo, *model.Content, *model.Account, error) {
	var data scraper.ArticleCgiDataNew
	if err := json.Unmarshal(contentJSON, &data); err != nil {
		return nil, nil, nil, fmt.Errorf("解析文章数据失败: %w", err)
	}

	content, err := ToContent(&data)
	if err != nil {
		return nil, nil, nil, err
	}
	account, err := ToAccount(&data)
	if err != nil {
		return nil, nil, nil, err
	}

	externalID := ArticleExternalID(&data)
	if externalID == "" {
		return nil, nil, nil, fmt.Errorf("无法生成文章唯一标识")
	}

	title := config.Filename
	if title == "" {
		title = strings.TrimSpace(data.Title)
	}

	savePath := config.SavePath
	if savePath == "" {
		savePath = "/downloads/wx_mp"
	}

	configJSON, _ := json.Marshal(buildConfigJSON(config))
	metadataJSON, _ := json.Marshal(map[string]any{
		"platform":    PlatformID,
		"external_id": externalID,
		"author":      strings.TrimSpace(data.Author),
		"created_at":  articlePublishTimeVal(&data),
		"download_at": time.Now().Unix(),
	})

	extraJSON := buildExtraJSON(externalID, title, strings.TrimSpace(data.Author), articlePublishTimeVal(&data))

	// Resource 1: Cover image
	coverURL := strings.TrimSpace(data.CdnURL)
	coverResource := model.DownloadResource{
		Name:       title + ".jpg",
		Kind:       "cover",
		UniqueID:   externalID + "_cover",
		MergeOrder: 0,
		Extra:      extraJSON,
	}
	coverEndpoint := model.DownloadEndpoint{
		Protocol: "https",
		URL:      coverURL,
		Enabled:  1,
	}

	// Resource 2: Article page HTML
	articleURL := strings.TrimSpace(data.Link)
	articleResource := model.DownloadResource{
		Name:       title + ".html",
		Kind:       "html",
		UniqueID:   externalID + "_html",
		MergeOrder: 1,
		Extra:      extraJSON,
	}
	articleEndpoint := model.DownloadEndpoint{
		Protocol: "https",
		URL:      articleURL,
		Enabled:  1,
	}

	resources := []registry.DownloadResourceInfo{
		{
			Resource:  coverResource,
			Endpoints: []model.DownloadEndpoint{coverEndpoint},
		},
		{
			Resource:  articleResource,
			Endpoints: []model.DownloadEndpoint{articleEndpoint},
		},
	}

	return &registry.DownloadInfo{
		Task: model.DownloadTaskV1{
			Name:         title,
			Status:       model.TaskStatusWaiting,
			SavePath:     savePath,
			ConfigJSON:   string(configJSON),
			MetadataJSON: string(metadataJSON),
		},
		Resource:  coverResource,
		Endpoint:  coverEndpoint,
		Resources: resources,
	}, content, account, nil
}

// articlePublishTimeVal returns the publish timestamp as int64, or 0 if unavailable.
func articlePublishTimeVal(data *scraper.ArticleCgiDataNew) int64 {
	if pt := articlePublishTime(data); pt != nil {
		return *pt
	}
	if data.CreateTime != "" {
		if ts, err := strconv.ParseInt(data.CreateTime, 10, 64); err == nil && ts > 0 {
			return ts
		}
	}
	return 0
}

// buildExtraJSON 构建 resource.Extra JSON 字符串，供 filenameTemplate 和 onFilename hook 的 meta 参数使用。
func buildExtraJSON(id, title, author string, createdAt int64) string {
	data, _ := json.Marshal(map[string]string{
		"id":         id,
		"title":      title,
		"author":     author,
		"created_at": strconv.FormatInt(createdAt, 10),
	})
	return string(data)
}

// buildConfigJSON returns a map containing only the non-empty config fields.
func buildConfigJSON(config registry.DownloadConfig) map[string]any {
	m := make(map[string]any)
	if config.Filename != "" {
		m["filename"] = config.Filename
	}
	if config.Suffix != "" {
		m["suffix"] = config.Suffix
	}
	if config.DownloadCover {
		m["download_cover"] = true
	}
	if config.Overwrite {
		m["overwrite"] = true
	}
	if config.Duplicate {
		m["duplicate"] = true
	}
	if config.ConvertMP3 {
		m["convert_mp3"] = true
	}
	if config.UploadCloud {
		m["upload_cloud"] = true
	}
	return m
}
