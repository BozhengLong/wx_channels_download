package douyin

// VideoInfo 抖音视频信息
type VideoInfo struct {
	URL      string // 视频播放地址
	Title    string // 视频标题
	VideoID  string // 视频ID
	CoverURL string // 封面图地址
	Source   string // 来源标识 (mobile/web)
}

// DouyinWebVideoProfileResp web端API响应
type DouyinWebVideoProfileResp struct {
	AwemeDetail AwemeDetail `json:"aweme_detail"`
	StatusCode  int         `json:"status_code"`
}

// AwemeDetail 视频详情
type AwemeDetail struct {
	AwemeId  string  `json:"aweme_id"`
	Desc     string  `json:"desc"`
	Author   Author  `json:"author"`
	Video    Video   `json:"video"`
	Music    Music   `json:"music"`
	Duration int     `json:"duration"`
	ShareInfo ShareInfo `json:"share_info"`
}

// Author 作者信息
type Author struct {
	Nickname string `json:"nickname"`
	Uid      string `json:"uid"`
	SecUid   string `json:"sec_uid"`
}

// Video 视频信息
type Video struct {
	PlayAddr     PlayAddr     `json:"play_addr"`
	PlayAddrH264 PlayAddrH264 `json:"play_addr_h264"`
	PlayAddr265  PlayAddr265  `json:"play_addr_265"`
	Cover        Cover        `json:"cover"`
	OriginCover  OriginCover  `json:"origin_cover"`
	Duration     int          `json:"duration"`
	Width        int          `json:"width"`
	Height       int          `json:"height"`
	BitRate      []BitRate    `json:"bit_rate"`
}

// BitRate 码率信息
type BitRate struct {
	BitRate  int      `json:"bit_rate"`
	PlayAddr PlayAddr `json:"play_addr"`
	GearName string   `json:"gear_name"`
}

// PlayAddr 播放地址
type PlayAddr struct {
	Uri      string   `json:"uri"`
	UrlList  []string `json:"url_list"`
	Width    int      `json:"width"`
	Height   int      `json:"height"`
}

// PlayAddrH264 H264播放地址
type PlayAddrH264 struct {
	Uri      string   `json:"uri"`
	UrlList  []string `json:"url_list"`
	Width    int      `json:"width"`
	Height   int      `json:"height"`
}

// PlayAddr265 H265播放地址
type PlayAddr265 struct {
	Uri      string   `json:"uri"`
	UrlList  []string `json:"url_list"`
	Width    int      `json:"width"`
	Height   int      `json:"height"`
}

// Cover 封面
type Cover struct {
	Uri      string   `json:"uri"`
	UrlList  []string `json:"url_list"`
	Width    int      `json:"width"`
	Height   int      `json:"height"`
}

// OriginCover 原始封面
type OriginCover struct {
	Uri      string   `json:"uri"`
	UrlList  []string `json:"url_list"`
	Width    int      `json:"width"`
	Height   int      `json:"height"`
}

// Music 音乐信息
type Music struct {
	Title  string  `json:"title"`
	Author string  `json:"author"`
	PlayUrl PlayUrl `json:"play_url"`
}

// PlayUrl 音乐播放地址
type PlayUrl struct {
	Uri      string   `json:"uri"`
	UrlList  []string `json:"url_list"`
	Width    int      `json:"width"`
	Height   int      `json:"height"`
}

// ShareInfo 分享信息
type ShareInfo struct {
	ShareUrl  string `json:"share_url"`
	ShareDesc string `json:"share_desc"`
}
