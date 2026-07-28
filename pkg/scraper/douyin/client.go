package douyin

import (
	"fmt"
	"strings"
)

// Client 抖音视频抓取客户端
// 内部优先使用 DouyinMobile（无需cookie），失败后回退到 DouyinWeb（需要cookie）
type Client struct {
	mobile *DouyinMobileClient
	web    *DouyinWebClient
}

// NewClient 创建抖音客户端
// cookie 用于web端API调用，mobile端不需要
func NewClient(cookie string) *Client {
	return &Client{
		mobile: NewDouyinMobileClient(),
		web:    NewDouyinWebClient(cookie),
	}
}

// GetVideoInfo 获取视频信息
// 优先使用移动端抓取，失败后使用web端API
func (c *Client) GetVideoInfo(rawURL string) (*VideoInfo, error) {
	// 先尝试 mobile（无需cookie）
	info, mobileErr := c.mobile.Parse(rawURL)
	if mobileErr == nil {
		info.Source = "mobile"
		return info, nil
	}

	// mobile 失败，尝试 web
	videoID, extractErr := c.web.ExtraVideoId(rawURL)
	if extractErr != nil {
		return nil, fmt.Errorf("douyin: both methods failed: mobile=%v, web_extract=%v", mobileErr, extractErr)
	}

	resp, fetchErr := c.web.FetchVideoProfile(videoID)
	if fetchErr != nil {
		return nil, fmt.Errorf("douyin: mobile failed, web fetch failed: %v", fetchErr)
	}

	if resp.StatusCode != 0 {
		return nil, fmt.Errorf("douyin: web API returned status_code=%d", resp.StatusCode)
	}

	return convertWebResp(resp), nil
}

// convertWebResp 将web端API响应转换为VideoInfo
func convertWebResp(resp *DouyinWebVideoProfileResp) *VideoInfo {
	detail := resp.AwemeDetail
	video := detail.Video

	// 选择最佳视频URL：优先H264播放地址
	var videoURL string
	if len(video.PlayAddrH264.UrlList) > 0 {
		videoURL = video.PlayAddrH264.UrlList[0]
	} else if len(video.PlayAddr265.UrlList) > 0 {
		videoURL = video.PlayAddr265.UrlList[0]
	} else if len(video.PlayAddr.UrlList) > 0 {
		videoURL = video.PlayAddr.UrlList[0]
	} else {
		// 尝试码率列表
		for _, br := range video.BitRate {
			if len(br.PlayAddr.UrlList) > 0 {
				videoURL = br.PlayAddr.UrlList[0]
				break
			}
		}
	}

	// 替换水印地址为无水印地址
	videoURL = strings.Replace(videoURL, "playwm", "play", 1)

	// 封面URL
	var coverURL string
	if len(video.OriginCover.UrlList) > 0 {
		coverURL = video.OriginCover.UrlList[0]
	} else if len(video.Cover.UrlList) > 0 {
		coverURL = video.Cover.UrlList[0]
	}

	title := sanitizeFilename(detail.Desc)
	if title == "" {
		title = fmt.Sprintf("douyin_%s", detail.AwemeId)
	}

	return &VideoInfo{
		URL:      videoURL,
		Title:    title,
		VideoID:  detail.AwemeId,
		CoverURL: coverURL,
		Source:   "web",
	}
}
