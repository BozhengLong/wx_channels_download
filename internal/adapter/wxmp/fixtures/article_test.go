package wxmp_test

import (
	"encoding/json"
	"testing"

	wxmp "wx_channel/internal/adapter/wxmp"
	"wx_channel/internal/database/model"
	"wx_channel/internal/download/registry"
	scraper "wx_channel/pkg/scraper/wxmp"
)

const articleFixtureJSON = `{
	"user_name": "gh_10597bfef9cf",
	"nick_name": "猫猫的理想国度",
	"round_head_img": "http://mmbiz.qpic.cn/mmbiz_png/wfz3GtheTU0vN63OTFCU1NIu9TFlsnzc44XW31w5CWEoRMX0UHApPrPNaI8cXIX62U16JY9iagqN7Y2Ldc1EkpOQrhUBXhOAsJZufOZrlic2A/0?wx_fmt=png",
	"title": "fingerprintjs/fingerprintjs，我用了两周，说说真实感受",
	"desc": "两周实测FingerprintJS，分享浏览器指纹识别工具的真实效果、优缺点和适用场景",
	"content_noencode": "<p>test content</p>",
	"create_time": "2026-07-27 11:38",
	"cdn_url": "https://mmbiz.qpic.cn/mmbiz_jpg/wfz3GtheTU1beBeFmQGgoEPus7qt4zRcE0mt6ibWSOZzxKQeicR8HiapGWUBkrRCbCNATtKH6oS9t0ene3UH1gkzcBicEmVXQ3NHYprLDD970xw/0?wx_fmt=jpeg",
	"link": "https://mp.weixin.qq.com/s/z17N2Twe7pnt7UW5hJGHiQ",
	"source_url": "",
	"alias": "catyaoyao18",
	"author": "邻家的猫",
	"ori_create_time": 1785123529,
	"comment_id": "4622646753560035337",
	"copyright_info": {
		"copyright_stat": 1,
		"ori_article_type": "",
		"is_cartoon_copyright": 0
	},
	"picture_page_info_list": [
		{
			"cdn_url": "https://mmbiz.qpic.cn/mmbiz_jpg/wfz3GtheTU3Leslhe27eP6af4PIZOvdics3IwBCtKPy3pviczVWed3nribsUlxCISLqUw0rlKBrunWBhuI1eEnLJzruKmyiaUaoIfGiaknWBLrmc/640?wx_fmt=jpeg",
			"width": 1080,
			"height": 1080
		}
	],
	"bizuin": "MzkyNjQ2NjI2NA==",
	"mid": 2247484478,
	"idx": 1,
	"hd_head_img": "http://wx.qlogo.cn/mmhead/ChCs6YSVOGWNPP4VuNSdhpGZwst40ANdjHTicichbk7msYics5N9rzphUElOfjhmPypTyicLibpKZDU0/0",
	"ori_head_img_url": "http://wx.qlogo.cn/mmhead/ChCs6YSVOGWNPP4VuNSdhpGZwst40ANdjHTicichbk7msYics5N9rzphUElOfjhmPypTyicLibpKZDU0/132"
}`

func TestToAccount_FromArticleFixture(t *testing.T) {
	var data scraper.ArticleCgiData
	if err := json.Unmarshal([]byte(articleFixtureJSON), &data); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}

	account, err := wxmp.ToAccount(&data)
	if err != nil {
		t.Fatalf("ToAccount: %v", err)
	}

	if account.Id != "wxmp:gh_10597bfef9cf" {
		t.Errorf("Id = %q, want %q", account.Id, "wxmp:gh_10597bfef9cf")
	}
	if account.PlatformId != "wxmp" {
		t.Errorf("PlatformId = %q, want %q", account.PlatformId, "wxmp")
	}
	if account.ExternalId != "gh_10597bfef9cf" {
		t.Errorf("ExternalId = %q, want %q", account.ExternalId, "gh_10597bfef9cf")
	}
	if account.Username != "猫猫的理想国度" {
		t.Errorf("Username = %q, want %q", account.Username, "猫猫的理想国度")
	}
	if account.Nickname != "猫猫的理想国度" {
		t.Errorf("Nickname = %q, want %q", account.Nickname, "猫猫的理想国度")
	}
	if account.Alias != "catyaoyao18" {
		t.Errorf("Alias = %q, want %q", account.Alias, "catyaoyao18")
	}
	expectedAvatar := "http://mmbiz.qpic.cn/mmbiz_png/wfz3GtheTU0vN63OTFCU1NIu9TFlsnzc44XW31w5CWEoRMX0UHApPrPNaI8cXIX62U16JY9iagqN7Y2Ldc1EkpOQrhUBXhOAsJZufOZrlic2A/0?wx_fmt=png"
	if account.AvatarURL != expectedAvatar {
		t.Errorf("AvatarURL = %q, want %q", account.AvatarURL, expectedAvatar)
	}
}

func TestToContent_FromArticleFixture(t *testing.T) {
	var data scraper.ArticleCgiData
	if err := json.Unmarshal([]byte(articleFixtureJSON), &data); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}

	content, err := wxmp.ToContent(&data)
	if err != nil {
		t.Fatalf("ToContent: %v", err)
	}

	if content.Id != "wxmp:MzkyNjQ2NjI2NA==_2247484478_1" {
		t.Errorf("Id = %q, want %q", content.Id, "wxmp:MzkyNjQ2NjI2NA==_2247484478_1")
	}
	if content.PlatformId != "wxmp" {
		t.Errorf("PlatformId = %q, want %q", content.PlatformId, "wxmp")
	}
	if content.ContentType != "article" {
		t.Errorf("ContentType = %q, want %q", content.ContentType, "article")
	}
	if content.ExternalId != "MzkyNjQ2NjI2NA==_2247484478_1" {
		t.Errorf("ExternalId = %q, want %q", content.ExternalId, "MzkyNjQ2NjI2NA==_2247484478_1")
	}
	if content.ExternalId2 != "4622646753560035337" {
		t.Errorf("ExternalId2 = %q, want %q", content.ExternalId2, "4622646753560035337")
	}
	if content.Title != "fingerprintjs/fingerprintjs，我用了两周，说说真实感受" {
		t.Errorf("Title = %q", content.Title)
	}
	if content.Description != "两周实测FingerprintJS，分享浏览器指纹识别工具的真实效果、优缺点和适用场景" {
		t.Errorf("Description = %q", content.Description)
	}
	expectedURL := "https://mp.weixin.qq.com/s/z17N2Twe7pnt7UW5hJGHiQ"
	if content.ContentURL != expectedURL {
		t.Errorf("ContentURL = %q, want %q", content.ContentURL, expectedURL)
	}
	if content.URL != expectedURL {
		t.Errorf("URL = %q, want %q", content.URL, expectedURL)
	}
	if content.SourceURL != "" {
		t.Errorf("SourceURL = %q, want empty", content.SourceURL)
	}
	expectedCover := "https://mmbiz.qpic.cn/mmbiz_jpg/wfz3GtheTU1beBeFmQGgoEPus7qt4zRcE0mt6ibWSOZzxKQeicR8HiapGWUBkrRCbCNATtKH6oS9t0ene3UH1gkzcBicEmVXQ3NHYprLDD970xw/0?wx_fmt=jpeg"
	if content.CoverURL != expectedCover {
		t.Errorf("CoverURL = %q, want %q", content.CoverURL, expectedCover)
	}
	if content.CoverWidth != "1080" {
		t.Errorf("CoverWidth = %q, want %q", content.CoverWidth, "1080")
	}
	if content.CoverHeight != "1080" {
		t.Errorf("CoverHeight = %q, want %q", content.CoverHeight, "1080")
	}
	if content.PublishTime == nil || *content.PublishTime != 1785123529 {
		t.Errorf("PublishTime = %v, want ptr to 1785123529", content.PublishTime)
	}
	if content.IsOriginal != 1 {
		t.Errorf("IsOriginal = %d, want 1", content.IsOriginal)
	}

	expectedExtra := `{"author":"邻家的猫"}`
	if content.ExtraData != expectedExtra {
		t.Errorf("ExtraData = %q, want %q", content.ExtraData, expectedExtra)
	}
}

func TestBuildDownloadTask_FromArticleFixture(t *testing.T) {
	contentJSON := json.RawMessage(articleFixtureJSON)

	h := registry.Get(wxmp.PlatformID)
	if h == nil {
		t.Fatal("handler not registered for platform wxmp")
	}

	config := registry.DownloadConfig{
		SavePath: "/downloads/wx_mp",
	}
	info, content, account, err := h.BuildDownloadTask(contentJSON, config)
	if err != nil {
		t.Fatalf("BuildDownloadTask: %v", err)
	}

	// --- verify DownloadInfo ---
	if info == nil {
		t.Fatal("info is nil")
	}
	if info.Task.Name != "fingerprintjs/fingerprintjs，我用了两周，说说真实感受" {
		t.Errorf("Task.Name = %q", info.Task.Name)
	}
	if info.Task.Status != model.TaskStatusWaiting {
		t.Errorf("Task.Status = %d, want %d", info.Task.Status, model.TaskStatusWaiting)
	}
	if info.Task.SavePath != "/downloads/wx_mp" {
		t.Errorf("Task.SavePath = %q, want %q", info.Task.SavePath, "/downloads/wx_mp")
	}
	if info.Task.ConfigJSON == "" {
		t.Error("Task.ConfigJSON is empty")
	}
	if info.Task.MetadataJSON == "" {
		t.Error("Task.MetadataJSON is empty")
	}

	// verify metadata
	var metadata map[string]any
	if err := json.Unmarshal([]byte(info.Task.MetadataJSON), &metadata); err != nil {
		t.Fatalf("metadata JSON: %v", err)
	}
	if metadata["platform"] != "wxmp" {
		t.Errorf("metadata platform = %q, want wxmp", metadata["platform"])
	}
	if metadata["external_id"] != "MzkyNjQ2NjI2NA==_2247484478_1" {
		t.Errorf("metadata external_id = %q", metadata["external_id"])
	}
	if metadata["author"] != "邻家的猫" {
		t.Errorf("metadata author = %q, want 邻家的猫", metadata["author"])
	}

	// verify resources
	if len(info.Resources) != 2 {
		t.Fatalf("Resources count = %d, want 2", len(info.Resources))
	}
	if info.Resources[0].Resource.Kind != "cover" {
		t.Errorf("Resources[0].Kind = %q, want cover", info.Resources[0].Resource.Kind)
	}
	if info.Resources[1].Resource.Kind != "html" {
		t.Errorf("Resources[1].Kind = %q, want html", info.Resources[1].Resource.Kind)
	}

	// --- verify content ---
	if content == nil {
		t.Fatal("content is nil")
	}
	if content.Id != "wxmp:MzkyNjQ2NjI2NA==_2247484478_1" {
		t.Errorf("Content.Id = %q, want %q", content.Id, "wxmp:MzkyNjQ2NjI2NA==_2247484478_1")
	}
	if content.ContentType != "article" {
		t.Errorf("Content.ContentType = %q, want article", content.ContentType)
	}

	// --- verify account ---
	if account == nil {
		t.Fatal("account is nil")
	}
	if account.Id != "wxmp:gh_10597bfef9cf" {
		t.Errorf("Account.Id = %q, want %q", account.Id, "wxmp:gh_10597bfef9cf")
	}
	if account.ExternalId != "gh_10597bfef9cf" {
		t.Errorf("Account.ExternalId = %q, want %q", account.ExternalId, "gh_10597bfef9cf")
	}
	if account.Nickname != "猫猫的理想国度" {
		t.Errorf("Account.Nickname = %q, want %q", account.Nickname, "猫猫的理想国度")
	}
}

func TestBuildDownloadTask_WithCustomConfig(t *testing.T) {
	contentJSON := json.RawMessage(articleFixtureJSON)

	h := registry.Get(wxmp.PlatformID)
	if h == nil {
		t.Fatal("handler not registered for platform wxmp")
	}

	config := registry.DownloadConfig{
		SavePath:      "/custom/path",
		Filename:      "自定义文件名",
		DownloadCover: true,
		Overwrite:     true,
	}
	info, _, _, err := h.BuildDownloadTask(contentJSON, config)
	if err != nil {
		t.Fatalf("BuildDownloadTask: %v", err)
	}

	if info.Task.Name != "自定义文件名" {
		t.Errorf("Task.Name = %q, want %q", info.Task.Name, "自定义文件名")
	}
	if info.Task.SavePath != "/custom/path" {
		t.Errorf("Task.SavePath = %q, want %q", info.Task.SavePath, "/custom/path")
	}

	var cfg map[string]any
	if err := json.Unmarshal([]byte(info.Task.ConfigJSON), &cfg); err != nil {
		t.Fatalf("config JSON: %v", err)
	}
	if cfg["filename"] != "自定义文件名" {
		t.Errorf("config filename = %q", cfg["filename"])
	}
	if cfg["download_cover"] != true {
		t.Error("config download_cover should be true")
	}
	if cfg["overwrite"] != true {
		t.Error("config overwrite should be true")
	}
}
