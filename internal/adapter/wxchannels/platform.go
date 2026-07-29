package wxchannels

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"wx_channel/internal/database/model"
	"wx_channel/internal/download/registry"
	"wx_channel/internal/download/types"
	scraper "wx_channel/pkg/scraper/wxchannels"
)

func init() {
	registry.Register(&handler{})
}

// DownloadConfig 微信视频号下载配置
type DownloadConfig struct {
	SavePath      string  `json:"save_path"`
	Filename      string  `json:"filename"`
	Spec          *string `json:"spec"`
	Suffix        string  `json:"suffix"`
	DownloadCover bool    `json:"download_cover"`
	Overwrite     bool    `json:"overwrite"`
	Duplicate     bool    `json:"duplicate"`
	ConvertMP3    bool    `json:"convert_mp3"`
	UploadCloud   bool    `json:"upload_cloud"`
}

type handler struct{}

func (h *handler) PlatformID() string { return PlatformID }

// joinLivePayload is a minimal struct to detect joinLive response format.
// The frontend merges the joinLive data with feed profile info before sending.
type joinLivePayload struct {
	LiveSdkInfo *struct {
		LiveCdnUrl string `json:"liveCdnUrl"`
	} `json:"liveSdkInfo"`
	LiveInfo *struct {
		LiveId    string `json:"liveId"`
		StartTime int    `json:"startTime"`
	} `json:"liveInfo"`
	LiveDescription string                   `json:"liveDescription"`
	Nickname        string                   `json:"nickname"`
	Username        string                   `json:"username"`
	AnchorContact   *scraper.ChannelsContact `json:"anchorContact"`
	Contact         *scraper.ChannelsContact `json:"contact"`
}

func (h *handler) BuildDownloadTask(contentJSON json.RawMessage, configRaw json.RawMessage) (*types.DownloadTaskResult, error) {
	var config DownloadConfig
	if err := json.Unmarshal(configRaw, &config); err != nil {
		return nil, fmt.Errorf("解析下载配置失败: %w", err)
	}

	// 直播流检测：joinLive 响应包含 liveSdkInfo
	var jl joinLivePayload
	if json.Unmarshal(contentJSON, &jl) == nil && jl.LiveSdkInfo != nil && jl.LiveSdkInfo.LiveCdnUrl != "" {
		return buildLiveDownloadTask(&jl, config)
	}

	var obj scraper.ChannelsObject
	if err := json.Unmarshal(contentJSON, &obj); err != nil {
		return nil, err
	}

	content, ext, err := ToContent(&obj)
	if err != nil {
		return nil, err
	}
	account, err := ToAccount(&obj)
	if err != nil {
		return nil, err
	}

	title := config.Filename
	if title == "" {
		title = ObjectTitle(&obj)
	}
	var spec string
	if config.Spec == nil {
		// 前端未传入 spec 字段时，根据配置决定是否自动挑选清晰度
		if !GetChannelsConfig().DownloadDefaultHighest {
			spec = PickSpec(&obj)
		}
	} else {
		spec = *config.Spec
	}
	coverURL := strings.TrimSpace(content.CoverURL)
	if len(obj.ObjectDesc.Media) > 0 {
		if candidate := strings.TrimSpace(obj.ObjectDesc.Media[0].CoverUrl); candidate != "" {
			coverURL = candidate
		} else if candidate := strings.TrimSpace(obj.ObjectDesc.Media[0].ThumbUrl); candidate != "" {
			coverURL = candidate
		}
	}
	savePath := config.SavePath
	if savePath == "" {
		savePath = "/downloads/wx_channels"
	}

	contact, _ := pickAccountContact(&obj)
	decryptKey := parseKeyFromExtension(ext)
	if decryptKey == "" && obj.Type == "picture" {
		// 图片类型的 decode_key 从 files 中获取
		files := obj.Files
		if len(files) == 0 {
			files = obj.ObjectDesc.Media
		}
		if len(files) > 0 {
			decryptKey = files[0].DecodeKey
		}
	}
	baseExtraJSON := buildExtraJSON(obj.ID, title, spec, int64(obj.CreateTime), contact.Nickname, "")
	decryptExtraJSON := buildExtraJSON(obj.ID, title, spec, int64(obj.CreateTime), contact.Nickname, decryptKey)

	// 封面下载：仅创建封面资源
	if config.Suffix == ".jpg" && coverURL != "" {
		configJSON, _ := json.Marshal(buildConfigJSON(config))
		metadataJSON, _ := json.Marshal(map[string]any{
			"platform":     PlatformID,
			"id":           content.ExternalId,
			"external_id":  content.ExternalId,
			"nonce_id":     content.ExternalId2,
			"created_at":   obj.CreateTime,
			"author":       contact.Nickname,
			"download_at":  time.Now().Unix(),
			"decode_key":   decryptKey,
		})
		coverResource := model.DownloadResource{
			Name:       title + ".jpg",
			Kind:       "cover",
			UniqueID:   content.ExternalId + "_cover",
			MergeOrder: 0,
			Extra:      baseExtraJSON,
		}
		coverEndpoint := model.DownloadEndpoint{
			Protocol: "https",
			URL:      coverURL,
			Enabled:  1,
		}
		info := &types.DownloadTaskResult{
			Task: &model.DownloadTaskV1{
				Name:         title,
				UniqueID:     content.ExternalId,
				PlatformId:   PlatformID,
				Status:       model.TaskStatusWaiting,
				SavePath:     savePath,
				ConfigJSON:   string(configJSON),
				MetadataJSON: string(metadataJSON),
			},
			Resources: []*types.ResourceInfo{{
				DownloadResource: coverResource,
				Endpoints: []model.DownloadEndpoint{coverEndpoint},
			}},
			ContentDetail: ext,
			Account:   account,
			Content:   content,
		}
		return info, nil
	}

	// 图片类型：每个 media 项创建一个下载资源，同时包含背景音乐
	if obj.ObjectDesc.MediaType == scraper.MediaTypePicture {
		files := obj.Files
		if len(files) == 0 {
			files = obj.ObjectDesc.Media
		}
		if len(files) == 0 {
			return nil, fmt.Errorf("图片类型缺少文件数据")
		}

		resources := make([]*types.ResourceInfo, 0, len(files)+1)
		for i, file := range files {
			mediaURL := getMediaURL(file)
			if mediaURL == "" {
				return nil, fmt.Errorf("图片 %d 下载地址为空", i+1)
			}
			imageName := title
			if len(files) > 1 {
				imageName = fmt.Sprintf("%s_%d", title, i+1)
			}
			resources = append(resources, &types.ResourceInfo{
				DownloadResource: model.DownloadResource{
					Name:     sanitizeFilename(imageName, mediaURL),
					Kind:     "picture",
					Size:     int64(file.FileSize),
					UniqueID: content.ExternalId + "_" + strconv.Itoa(i),
					Extra:    decryptExtraJSON,
				},
				Endpoints: []model.DownloadEndpoint{{
					Protocol: "https",
					URL:      mediaURL,
					Enabled:  1,
				}},
			})
		}

		// 背景音乐
		bgm := formatBGM(&obj)
		if bgm != nil {
			resources = append(resources, &types.ResourceInfo{
				DownloadResource: model.DownloadResource{
					Name:     bgm.Name,
					Kind:     "audio",
					UniqueID: content.ExternalId + "_bgm",
					Extra:    baseExtraJSON,
				},
				Endpoints: []model.DownloadEndpoint{{
					Protocol: "http",
					URL:      bgm.URL,
					Enabled:  1,
				}},
			})
		}

		configJSON, _ := json.Marshal(buildConfigJSON(config))
		metadataJSON, _ := json.Marshal(map[string]any{
			"platform":     PlatformID,
			"id":           content.ExternalId,
			"external_id":  content.ExternalId,
			"nonce_id":     content.ExternalId2,
			"content_type": "picture",
			"created_at":   obj.CreateTime,
			"author":       contact.Nickname,
			"download_at":  time.Now().Unix(),
			"decode_key":   content.ExternalId3,
		})

		return &types.DownloadTaskResult{
			Task: &model.DownloadTaskV1{
				Name:         title,
				UniqueID:     content.ExternalId,
				PlatformId:   PlatformID,
				Status:       model.TaskStatusWaiting,
				SavePath:     savePath,
				ConfigJSON:   string(configJSON),
				MetadataJSON: string(metadataJSON),
			},
			Resources: resources,
			ContentDetail: ext,
			Account:   account,
			Content:   content,
		}, nil
	}

	// 视频类型
	downloadURL := BuildDownloadURLWithSpec(&obj, spec)
	if downloadURL == "" {
		return nil, fmt.Errorf("无法获取视频下载地址")
	}

	configJSON, _ := json.Marshal(buildConfigJSON(config))
	metadataJSON, _ := json.Marshal(map[string]any{
		"platform":    PlatformID,
		"external_id": content.ExternalId,
		"nonce_id":    content.ExternalId2,
		"spec":        spec,
		"source_url":  content.SourceURL,
		"url":         content.URL,
		"content_url": content.URL,
	})

	videoResource := model.DownloadResource{
		Name:     title,
		Kind:     "video",
		UniqueID: content.ExternalId,
		Extra:    decryptExtraJSON,
	}
	if ve, ok := ext.(*model.ContentVideo); ok {
		videoResource.Size = ve.Size
	}
	videoEndpoint := model.DownloadEndpoint{
		Protocol: "https",
		URL:      downloadURL,
		Enabled:  1,
	}
	resources := []*types.ResourceInfo{{
		DownloadResource: videoResource,
		Endpoints: []model.DownloadEndpoint{videoEndpoint},
	}}
	if config.DownloadCover && coverURL != "" {
		resources = append(resources, &types.ResourceInfo{
			DownloadResource: model.DownloadResource{
				Name:       title + ".jpg",
				Kind:       "cover",
				UniqueID:   content.ExternalId + "_cover",
				MergeOrder: 1,
				Extra:      baseExtraJSON,
			},
			Endpoints: []model.DownloadEndpoint{{
				Protocol: "https",
				URL:      coverURL,
				Enabled:  1,
			}},
		})
	}

	return &types.DownloadTaskResult{
		Task: &model.DownloadTaskV1{
			Name:         title,
			UniqueID:     content.ExternalId,
			PlatformId:   PlatformID,
			Status:       model.TaskStatusWaiting,
			SavePath:     savePath,
			ConfigJSON:   string(configJSON),
			MetadataJSON: string(metadataJSON),
		},
		Resources: resources,
		ContentDetail: ext,
		Account:   account,
		Content:   content,
	}, nil
}

// buildLiveDownloadTask 根据 joinLive 响应构建直播流下载任务。
// 作者信息优先使用 anchorContact（直播专用），其次 contact，最后用顶层 nickname/username。
//
// UniqueID 使用 liveId + sessionStartTime 组合，以区分同一直播的不同直播场次
// （例如直播中断后又重新开播，每次开播的 startTime 不同）。
func buildLiveDownloadTask(jl *joinLivePayload, config DownloadConfig) (*types.DownloadTaskResult, error) {
	liveId := ""
	sessionStartTime := int64(0)
	if jl.LiveInfo != nil {
		liveId = jl.LiveInfo.LiveId
		sessionStartTime = int64(jl.LiveInfo.StartTime)
	}

	// Pick author info: prefer AnchorContact for live, then Contact, then top-level fields.
	authorNickname := jl.Nickname
	authorUsername := jl.Username
	authorAvatarURL := ""
	if jl.LiveInfo != nil && jl.AnchorContact != nil {
		if jl.AnchorContact.Nickname != "" {
			authorNickname = jl.AnchorContact.Nickname
		}
		if jl.AnchorContact.Username != "" {
			authorUsername = jl.AnchorContact.Username
		}
		authorAvatarURL = jl.AnchorContact.HeadUrl
	} else if jl.Contact != nil {
		if jl.Contact.Nickname != "" {
			authorNickname = jl.Contact.Nickname
		}
		if jl.Contact.Username != "" {
			authorUsername = jl.Contact.Username
		}
		authorAvatarURL = jl.Contact.HeadUrl
	}

	title := config.Filename
	if title == "" {
		if jl.LiveDescription != "" {
			title = jl.LiveDescription
		} else {
			title = "直播"
		}
	}

	savePath := config.SavePath
	if savePath == "" {
		savePath = "/downloads/wx_channels"
	}

	now := time.Now().Unix()
	configJSON, _ := json.Marshal(buildConfigJSON(config))
	metadataJSON, _ := json.Marshal(map[string]any{
		"platform":     PlatformID,
		"id":           liveId,
		"content_type": "live",
		"author":       authorNickname,
		"download_at":  now,
	})

	content := &model.Content{
		Id:          BuildContentID(liveId),
		PlatformId:  wxchannels,
		ExternalId:  liveId,
		ContentType: "live",
		Title:       title,
		Timestamps: model.Timestamps{
			CreatedAt: now,
			UpdatedAt: now,
		},
	}
	if sessionStartTime > 0 {
		pt := sessionStartTime
		content.PublishTime = &pt
	}

	account := &model.Account{
		Id:         BuildAccountID(authorUsername),
		PlatformId: wxchannels,
		ExternalId: authorUsername,
		Username:   authorUsername,
		Nickname:   authorNickname,
		AvatarURL:  authorAvatarURL,
		Timestamps: model.Timestamps{
			CreatedAt: now,
			UpdatedAt: now,
		},
	}

	// UniqueID = liveId + sessionStartTime, so同一直播不同场次可创建多个下载任务。
	uniqueID := liveId + "_" + strconv.FormatInt(sessionStartTime, 10)
	if sessionStartTime == 0 {
		uniqueID = liveId + "_" + strconv.FormatInt(now, 10)
	}

	streamResource := model.DownloadResource{
		Name:          title + ".mkv",
		Kind:          "stream",
		ResourceType:  model.ResourceTypeStream,
		IsLive:        1,
		RotateMinutes: 10,
		StreamURL:     jl.LiveSdkInfo.LiveCdnUrl,
		UniqueID:      uniqueID,
	}
	streamEndpoint := model.DownloadEndpoint{
		Protocol: "livestream",
		URL:      jl.LiveSdkInfo.LiveCdnUrl,
		Enabled:  1,
	}

	return &types.DownloadTaskResult{
		Task: &model.DownloadTaskV1{
			Name:         title,
			UniqueID:     uniqueID,
			PlatformId:   PlatformID,
			Status:       model.TaskStatusWaiting,
			SavePath:     savePath,
			ConfigJSON:   string(configJSON),
			MetadataJSON: string(metadataJSON),
		},
		Resources: []*types.ResourceInfo{{
			DownloadResource: streamResource,
			Endpoints: []model.DownloadEndpoint{streamEndpoint},
		}},
		ContentDetail: nil,
		Account:   account,
		Content:   content,
	}, nil
}

// getMediaURL returns the combined download URL for a media item (url + urlToken).
// Mirrors JS get_media_url.
func getMediaURL(media scraper.ChannelsMediaItem) string {
	return media.URL + media.URLToken
}

// bgmInfo holds background music download info extracted from a picture feed.
type bgmInfo struct {
	URL  string
	Name string
}

// formatBGM extracts background music info from a picture feed's followPostInfo.
// Returns nil if no valid music URL is found. Mirrors JS format_bgm.
func formatBGM(obj *scraper.ChannelsObject) *bgmInfo {
	musicInfo := obj.ObjectDesc.FollowPostInfo.MusicInfo
	if musicInfo.MediaStreamingUrl == "" {
		return nil
	}
	name := "bgm.mp3"
	if musicInfo.Name != "" {
		name = sanitizeBGMName(musicInfo.Name) + ".mp3"
	}
	return &bgmInfo{URL: musicInfo.MediaStreamingUrl, Name: name}
}

// sanitizeBGMName removes characters unsafe for filenames.
func sanitizeBGMName(name string) string {
	r := strings.NewReplacer(
		"/", "_", "\\", "_", ":", "_", "*", "_",
		"?", "_", "\"", "_", "<", "_", ">", "_", "|", "_",
	)
	return r.Replace(name)
}

// buildExtraJSON 构建 resource.Extra JSON 字符串。
// decodeKey 非空时表示该资源需要解密，会记录在 Extra 中供后处理管线判断。
func buildExtraJSON(id, title, spec string, createdAt int64, author string, decodeKey string) string {
	type extra struct {
		ID        string `json:"id"`
		Title     string `json:"title"`
		CreatedAt string `json:"created_at"`
		Author    string `json:"author"`
		Key       string `json:"key,omitempty"`
	}
	data, _ := json.Marshal(extra{
		ID:        id,
		Title:     title,
		CreatedAt: strconv.FormatInt(createdAt, 10),
		Author:    author,
		Key:       decodeKey,
	})
	return string(data)
}

// buildConfigJSON returns a map containing only the config fields whose value is true.
// This keeps config_json compact by omitting empty/false fields.
func buildConfigJSON(config DownloadConfig) map[string]any {
	m := make(map[string]any)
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

// parseKeyFromExtension extracts the decrypt key from a content extension struct.
func parseKeyFromExtension(ext any) string {
	if ext == nil {
		return ""
	}
	switch e := ext.(type) {
	case *model.ContentVideo:
		if e.DecodeKey != "" {
			return e.DecodeKey
		}
	case *model.ContentImage:
		var kv struct {
			Key string `json:"key"`
		}
		if e.Metadata != "" && json.Unmarshal([]byte(e.Metadata), &kv) == nil {
			return kv.Key
		}
	}
	return ""
}

// sanitizeFilename ensures the filename has an extension, extracting from the URL if needed.
func sanitizeFilename(name string, rawURL string) string {
	ext := filepath.Ext(name)
	if ext == "" {
		if base := filepath.Base(rawURL); base != "" {
			if idx := strings.Index(base, "?"); idx >= 0 {
				base = base[:idx]
			}
			ext = filepath.Ext(base)
		}
		if ext == "" {
			ext = ".jpg"
		}
	}
	nameWithoutExt := strings.TrimSuffix(name, filepath.Ext(name))
	return nameWithoutExt + ext
}
