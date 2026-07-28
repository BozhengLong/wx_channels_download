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
	"content_noencode": "<p>test content</p><span leaf=\"\"><img data-src=\"https://mmbiz.qpic.cn/mmbiz_jpg/wfz3GtheTU3Leslhe27eP6af4PIZOvdics3IwBCtKPy3pviczVWed3nribsUlxCISLqUw0rlKBrunWBhuI1eEnLJzruKmyiaUaoIfGiaknWBLrmc/640?wx_fmt=jpeg\" alt=\"浏览器指纹识别原理\" class=\"rich_pages wxw-img\" data-ratio=\"1\" data-w=\"1080\" style=\"max-width: 100%;height: auto;margin: 0px auto;display: block;\" title=\"浏览器指纹识别原理\" data-aistatus=\"1\" /></span><em><span leaf=\"\">图：FingerprintJS指纹生成逻辑</span></em>",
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
	var data scraper.ArticleCgiDataNew
	if err := json.Unmarshal([]byte(articleFixtureJSON), &data); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}

	account, err := wxmp.ToAccount(&data)
	if err != nil {
		t.Fatalf("ToAccount: %v", err)
	}

	expected := model.Account{
		Id:         "wxmp:gh_10597bfef9cf",
		PlatformId: "wxmp",
		ExternalId: "gh_10597bfef9cf",
		Username:   "猫猫的理想国度",
		Nickname:   "猫猫的理想国度",
		Alias:      "猫猫的理想国度,catyaoyao18",
		AvatarURL:  "http://mmbiz.qpic.cn/mmbiz_png/wfz3GtheTU0vN63OTFCU1NIu9TFlsnzc44XW31w5CWEoRMX0UHApPrPNaI8cXIX62U16JY9iagqN7Y2Ldc1EkpOQrhUBXhOAsJZufOZrlic2A/0?wx_fmt=png",
		Timestamps: account.Timestamps,
	}

	expectedJSON, _ := json.MarshalIndent(expected, "", "  ")
	actualJSON, _ := json.MarshalIndent(account, "", "  ")
	if string(expectedJSON) != string(actualJSON) {
		t.Errorf("Account mismatch:\n--- expected\n+++ actual\n%s\n%s",
			string(expectedJSON), string(actualJSON))
	}
}

func TestToContent_FromArticleFixture(t *testing.T) {
	var data scraper.ArticleCgiDataNew
	if err := json.Unmarshal([]byte(articleFixtureJSON), &data); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}

	content, err := wxmp.ToContent(&data)
	if err != nil {
		t.Fatalf("ToContent: %v", err)
	}

	publishTime := int64(1785123529)
	expected := model.Content{
		Id:          "wxmp:MzkyNjQ2NjI2NA==",
		PlatformId:  "wxmp",
		ContentType: "article",
		ExternalId:  "MzkyNjQ2NjI2NA==",
		ExternalId2: "4622646753560035337",
		Title:       "fingerprintjs/fingerprintjs，我用了两周，说说真实感受",
		Description: "两周实测FingerprintJS，分享浏览器指纹识别工具的真实效果、优缺点和适用场景",
		ContentURL:  "https://mp.weixin.qq.com/s/z17N2Twe7pnt7UW5hJGHiQ",
		URL:         "https://mp.weixin.qq.com/s/z17N2Twe7pnt7UW5hJGHiQ",
		CoverURL:    "https://mmbiz.qpic.cn/mmbiz_jpg/wfz3GtheTU1beBeFmQGgoEPus7qt4zRcE0mt6ibWSOZzxKQeicR8HiapGWUBkrRCbCNATtKH6oS9t0ene3UH1gkzcBicEmVXQ3NHYprLDD970xw/0?wx_fmt=jpeg",
		CoverWidth:  "",
		CoverHeight: "",
		ContentHTML: content.ContentHTML,
		PublishTime: &publishTime,
		IsOriginal:  1,
		ExtraData:   `{"id":"MzkyNjQ2NjI2NA==","title":"fingerprintjs/fingerprintjs，我用了两周，说说真实感受","author":"邻家的猫"}`,
		Timestamps:  content.Timestamps,
	}

	expectedJSON, _ := json.MarshalIndent(expected, "", "  ")
	actualJSON, _ := json.MarshalIndent(content, "", "  ")
	if string(expectedJSON) != string(actualJSON) {
		t.Errorf("Content mismatch:\n--- expected\n+++ actual\n%s\n%s",
			string(expectedJSON), string(actualJSON))
	}
}

func TestBuildDownloadTask_FromContent(t *testing.T) {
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

	// --- verify account ---
	expectedAccount := model.Account{
		Id:         "wxmp:gh_10597bfef9cf",
		PlatformId: "wxmp",
		ExternalId: "gh_10597bfef9cf",
		Username:   "猫猫的理想国度",
		Nickname:   "猫猫的理想国度",
		Alias:      "猫猫的理想国度,catyaoyao18",
		AvatarURL:  "http://mmbiz.qpic.cn/mmbiz_png/wfz3GtheTU0vN63OTFCU1NIu9TFlsnzc44XW31w5CWEoRMX0UHApPrPNaI8cXIX62U16JY9iagqN7Y2Ldc1EkpOQrhUBXhOAsJZufOZrlic2A/0?wx_fmt=png",
		Timestamps: account.Timestamps,
	}
	expectedJSON, _ := json.MarshalIndent(expectedAccount, "", "  ")
	actualJSON, _ := json.MarshalIndent(account, "", "  ")
	if string(expectedJSON) != string(actualJSON) {
		t.Errorf("Account mismatch:\n--- expected\n+++ actual\n%s\n%s",
			string(expectedJSON), string(actualJSON))
	}

	// --- verify content ---
	publishTime := int64(1785123529)
	contentHTML := `<p>test content</p><span leaf=""><img data-src="https://mmbiz.qpic.cn/mmbiz_jpg/wfz3GtheTU3Leslhe27eP6af4PIZOvdics3IwBCtKPy3pviczVWed3nribsUlxCISLqUw0rlKBrunWBhuI1eEnLJzruKmyiaUaoIfGiaknWBLrmc/640?wx_fmt=jpeg" alt="浏览器指纹识别原理" class="rich_pages wxw-img" data-ratio="1" data-w="1080" style="max-width: 100%;height: auto;margin: 0px auto;display: block;" title="浏览器指纹识别原理" data-aistatus="1" /></span><em><span leaf="">图：FingerprintJS指纹生成逻辑</span></em>`
	expectedContent := model.Content{
		Id:          "wxmp:MzkyNjQ2NjI2NA==",
		PlatformId:  "wxmp",
		ContentType: "article",
		ExternalId:  "MzkyNjQ2NjI2NA==",
		ExternalId2: "4622646753560035337",
		Title:       "fingerprintjs/fingerprintjs，我用了两周，说说真实感受",
		Description: "两周实测FingerprintJS，分享浏览器指纹识别工具的真实效果、优缺点和适用场景",
		ContentURL:  "https://mp.weixin.qq.com/s/z17N2Twe7pnt7UW5hJGHiQ",
		URL:         "https://mp.weixin.qq.com/s/z17N2Twe7pnt7UW5hJGHiQ",
		CoverURL:    "https://mmbiz.qpic.cn/mmbiz_jpg/wfz3GtheTU1beBeFmQGgoEPus7qt4zRcE0mt6ibWSOZzxKQeicR8HiapGWUBkrRCbCNATtKH6oS9t0ene3UH1gkzcBicEmVXQ3NHYprLDD970xw/0?wx_fmt=jpeg",
		CoverWidth:  "",
		CoverHeight: "",
		ContentHTML: contentHTML,
		PublishTime: &publishTime,
		IsOriginal:  1,
		ExtraData:   `{"id":"MzkyNjQ2NjI2NA==","title":"fingerprintjs/fingerprintjs，我用了两周，说说真实感受","author":"邻家的猫"}`,
		Timestamps:  content.Timestamps,
	}
	expectedJSON, _ = json.MarshalIndent(expectedContent, "", "  ")
	actualJSON, _ = json.MarshalIndent(content, "", "  ")
	if string(expectedJSON) != string(actualJSON) {
		t.Errorf("Content mismatch:\n--- expected\n+++ actual\n%s\n%s",
			string(expectedJSON), string(actualJSON))
	}

	// --- verify DownloadInfo ---
	imageURL := `https://mmbiz.qpic.cn/mmbiz_jpg/wfz3GtheTU3Leslhe27eP6af4PIZOvdics3IwBCtKPy3pviczVWed3nribsUlxCISLqUw0rlKBrunWBhuI1eEnLJzruKmyiaUaoIfGiaknWBLrmc/640?wx_fmt=jpeg`
	coverURL := `https://mmbiz.qpic.cn/mmbiz_jpg/wfz3GtheTU1beBeFmQGgoEPus7qt4zRcE0mt6ibWSOZzxKQeicR8HiapGWUBkrRCbCNATtKH6oS9t0ene3UH1gkzcBicEmVXQ3NHYprLDD970xw/0?wx_fmt=jpeg`
	wechatHeaderJSON := `{"Referer":"https://mp.weixin.qq.com/","User-Agent":"Mozilla/5.0 (iPhone; CPU iPhone OS 17_0 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Mobile/15E148 MicroMessenger/8.0.50(0x1800322f) NetType/WIFI Language/zh_CN"}`
	extraJSON := `{"author":"猫猫的理想国度","created_at":"1785123529","id":"MzkyNjQ2NjI2NA==","title":"fingerprintjs/fingerprintjs，我用了两周，说说真实感受"}`
	metadataJSON := `{"author":"猫猫的理想国度","biz_type":0,"created_at":1785123529,"external_id":"MzkyNjQ2NjI2NA==","platform":"wxmp"}`
	coverName := "fingerprintjs/fingerprintjs，我用了两周，说说真实感受_cover.jpg"

	expectedInfo := registry.DownloadInfo{
		Task: model.DownloadTaskV1{
			Name:         "fingerprintjs/fingerprintjs，我用了两周，说说真实感受",
			Status:       model.TaskStatusWaiting,
			SavePath:     "/downloads/wx_mp",
			ConfigJSON:   "{}",
			MetadataJSON: metadataJSON,
			Timestamps:   info.Task.Timestamps,
		},
		Resource: model.DownloadResource{
			Name:       coverName,
			Kind:       "cover",
			UniqueID:   "MzkyNjQ2NjI2NA==_cover",
			MergeOrder: 101,
			Extra:      extraJSON,
		},
		Endpoint: model.DownloadEndpoint{
			Protocol:   "https",
			URL:        coverURL,
			Enabled:    1,
			Headers:    wechatHeaderJSON,
			Timestamps: info.Endpoint.Timestamps,
		},
		Resources: []registry.DownloadResourceInfo{
			{
				Resource: model.DownloadResource{
					Name:       "fingerprintjs/fingerprintjs，我用了两周，说说真实感受.html",
					Kind:       "html",
					UniqueID:   "MzkyNjQ2NjI2NA==_html",
					MergeOrder: 0,
					Extra:      extraJSON,
				},
			},
			{
				Resource: model.DownloadResource{
					Name:       "ddab01c616c40d6512a2ac0fec54b2fc",
					Kind:       "image",
					UniqueID:   "MzkyNjQ2NjI2NA==_img_0",
					MergeOrder: 100,
					Extra:      extraJSON,
				},
				Endpoints: []model.DownloadEndpoint{{
					Protocol: "https",
					URL:      imageURL,
					Enabled:  1,
					Headers:  wechatHeaderJSON,
				}},
			},
			{
				Resource: model.DownloadResource{
					Name:       coverName,
					Kind:       "cover",
					UniqueID:   "MzkyNjQ2NjI2NA==_cover",
					MergeOrder: 101,
					Extra:      extraJSON,
				},
				Endpoints: []model.DownloadEndpoint{{
					Protocol: "https",
					URL:      coverURL,
					Enabled:  1,
					Headers:  wechatHeaderJSON,
				}},
			},
		},
	}
	expectedJSON, _ = json.MarshalIndent(expectedInfo, "", "  ")
	actualJSON, _ = json.MarshalIndent(info, "", "  ")
	if string(expectedJSON) != string(actualJSON) {
		t.Errorf("DownloadInfo mismatch:\n--- expected\n+++ actual\n%s\n%s",
			string(expectedJSON), string(actualJSON))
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

	extraJSON := `{"author":"猫猫的理想国度","created_at":"1785123529","id":"MzkyNjQ2NjI2NA==","title":"自定义文件名"}`
	wechatHeaderJSON := `{"Referer":"https://mp.weixin.qq.com/","User-Agent":"Mozilla/5.0 (iPhone; CPU iPhone OS 17_0 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Mobile/15E148 MicroMessenger/8.0.50(0x1800322f) NetType/WIFI Language/zh_CN"}`
	imageURL := `https://mmbiz.qpic.cn/mmbiz_jpg/wfz3GtheTU3Leslhe27eP6af4PIZOvdics3IwBCtKPy3pviczVWed3nribsUlxCISLqUw0rlKBrunWBhuI1eEnLJzruKmyiaUaoIfGiaknWBLrmc/640?wx_fmt=jpeg`
	coverURL := `https://mmbiz.qpic.cn/mmbiz_jpg/wfz3GtheTU1beBeFmQGgoEPus7qt4zRcE0mt6ibWSOZzxKQeicR8HiapGWUBkrRCbCNATtKH6oS9t0ene3UH1gkzcBicEmVXQ3NHYprLDD970xw/0?wx_fmt=jpeg`

	expectedInfo := registry.DownloadInfo{
		Task: model.DownloadTaskV1{
			Name:         "自定义文件名",
			Status:       model.TaskStatusWaiting,
			SavePath:     "/custom/path",
			ConfigJSON:   `{"download_cover":true,"filename":"自定义文件名","overwrite":true}`,
			MetadataJSON: `{"author":"猫猫的理想国度","biz_type":0,"created_at":1785123529,"external_id":"MzkyNjQ2NjI2NA==","platform":"wxmp"}`,
			Timestamps:   info.Task.Timestamps,
		},
		Resource: model.DownloadResource{
			Name:       "自定义文件名_cover.jpg",
			Kind:       "cover",
			UniqueID:   "MzkyNjQ2NjI2NA==_cover",
			MergeOrder: 101,
			Extra:      extraJSON,
		},
		Endpoint: model.DownloadEndpoint{
			Protocol: "https",
			URL:      coverURL,
			Enabled:  1,
			Headers:  wechatHeaderJSON,
		},
		Resources: []registry.DownloadResourceInfo{
			{
				// 1. content_noencode 保存为 html 文件
				Resource: model.DownloadResource{
					Name:       "自定义文件名.html",
					Kind:       "html",
					UniqueID:   "MzkyNjQ2NjI2NA==_html",
					MergeOrder: 0,
					Extra:      extraJSON,
				},
			},
			{
				// 2. content_noencode 中的图片
				Resource: model.DownloadResource{
					Name:       "ddab01c616c40d6512a2ac0fec54b2fc",
					Kind:       "image",
					UniqueID:   "MzkyNjQ2NjI2NA==_img_0",
					MergeOrder: 100,
					Extra:      extraJSON,
				},
				Endpoints: []model.DownloadEndpoint{{
					Protocol: "https",
					URL:      imageURL,
					Enabled:  1,
					Headers:  wechatHeaderJSON,
				}},
			},
			{
				// 3. 封面图片
				Resource: model.DownloadResource{
					Name:       "自定义文件名_cover.jpg",
					Kind:       "cover",
					UniqueID:   "MzkyNjQ2NjI2NA==_cover",
					MergeOrder: 101,
					Extra:      extraJSON,
				},
				Endpoints: []model.DownloadEndpoint{{
					Protocol: "https",
					URL:      coverURL,
					Enabled:  1,
					Headers:  wechatHeaderJSON,
				}},
			},
		},
	}

	expectedJSON, _ := json.MarshalIndent(expectedInfo, "", "  ")
	actualJSON, _ := json.MarshalIndent(info, "", "  ")
	if string(expectedJSON) != string(actualJSON) {
		t.Errorf("DownloadInfo mismatch:\n--- expected\n+++ actual\n%s\n%s",
			string(expectedJSON), string(actualJSON))
	}
}
