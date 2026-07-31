package shuba69

import (
	"encoding/json"

	"wx_channel/internal/database/model"
	"wx_channel/internal/download/registry"
	"wx_channel/internal/download/types"
	"wx_channel/pkg/util"
)

const platformID = "69shuba"

func init() {
	registry.Register(&handler{})
}

type handler struct{}

func (h *handler) PlatformID() string { return platformID }

// DownloadConfig 69书吧下载配置
type DownloadConfig struct {
	SavePath string `json:"save_path"`
	Filename string `json:"filename"`
}

func (h *handler) BuildDownloadTask(contentJSON json.RawMessage, configRaw json.RawMessage) (*types.DownloadTaskResult, error) {
	// 使用 mock 数据，用于前端测试
	novel := MockNovel()

	info, err := BuildDownloadTask(novel, configRaw)
	if err != nil {
		return nil, err
	}

	now := util.NowMillis()
	content := &model.Content{
		Id:          platformID + ":" + novel.ProfileURL,
		PlatformId:  platformID,
		ExternalId:  novel.ProfileURL,
		ContentType: "novel",
		Title:       novel.Name,
		CoverURL:    novel.CoverURL,
		URL:         novel.ProfileURL,
		Timestamps: model.Timestamps{
			CreatedAt: now,
			UpdatedAt: now,
		},
	}

	var account *model.Account
	if novel.Author != "" {
		account = &model.Account{
			PlatformId: platformID,
			ExternalId: novel.Author,
			Nickname:   novel.Author,
			Timestamps: model.Timestamps{
				CreatedAt: now,
				UpdatedAt: now,
			},
		}
	}

	info.ContentDetail = &model.ContentNovel{
		ContentId:    content.Id,
		AuthorName:   novel.Author,
		ChapterCount: len(novel.Chapters),
	}
	info.Account = account
	info.Content = content
	info.Task.ContentId = &content.Id
	return info, nil
}
