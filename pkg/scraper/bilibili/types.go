package bilibili

// VideoInfo B站视频信息
type VideoInfo struct {
	URL      string // 视频播放地址
	AudioURL string // 音频地址（DASH格式时独立）
	Title    string // 视频标题
	VideoID  string // 视频ID (BV号或ep号)
	CoverURL string // 封面图地址
	Page     int    // 分P页码
	Source   string // 来源标识
}

// ViewResponse 视频信息API响应 (x/web-interface/view)
type ViewResponse struct {
	Code    int       `json:"code"`
	Message string    `json:"message"`
	Data    VideoData `json:"data"`
}

// VideoData 视频元数据
type VideoData struct {
	Bvid      string  `json:"bvid"`
	Aid       int64   `json:"aid"`
	Cid       int64   `json:"cid"`
	Title     string  `json:"title"`
	Pic       string  `json:"pic"`
	Desc      string  `json:"desc"`
	Owner     Owner   `json:"owner"`
	Pages     []Page  `json:"pages"`
	RedirectURL string `json:"redirect_url"`
}

// Owner UP主信息
type Owner struct {
	Mid  int64  `json:"mid"`
	Name string `json:"name"`
	Face string `json:"face"`
}

// Page 分P信息
type Page struct {
	Cid      int64  `json:"cid"`
	Page     int    `json:"page"`
	Part     string `json:"part"`
	Duration int    `json:"duration"`
}

// PlayURLResponse 播放地址API响应 (x/player/playurl)
type PlayURLResponse struct {
	Code    int          `json:"code"`
	Message string       `json:"message"`
	Data    PlayURLData  `json:"data"`
}

// PlayURLData 播放地址数据
type PlayURLData struct {
	From    string     `json:"from"`
	Quality int        `json:"quality"`
	Format  string     `json:"format"`
	Durl    []DurlItem `json:"durl"`
	Dash    DashInfo   `json:"dash"`
}

// DurlItem 普通视频流分段
type DurlItem struct {
	URL  string `json:"url"`
	Size int64  `json:"size"`
}

// DashInfo DASH格式信息
type DashInfo struct {
	Video []DashItem `json:"video"`
	Audio []DashItem `json:"audio"`
}

// DashItem DASH流媒体项
type DashItem struct {
	ID      int    `json:"id"`
	BaseURL string `json:"base_url"`
	Codecs  string `json:"codecs"`
	Width   int    `json:"width"`
	Height  int    `json:"height"`
	Size    int64  `json:"size"`
}

// PGCSeasonResponse 番剧季API响应 (pgc/view/web/season)
type PGCSeasonResponse struct {
	Code    int         `json:"code"`
	Message string      `json:"message"`
	Result  PGCResult   `json:"result"`
}

// PGCResult 番剧结果
type PGCResult struct {
	Episodes []PGCEpisode   `json:"episodes"`
	Section  []PGCSection   `json:"section"`
}

// PGCEpisode 番剧剧集
type PGCEpisode struct {
	EpID       int64  `json:"ep_id"`
	Title      string `json:"title"`
	ShowTitle  string `json:"show_title"`
	ShareCopy  string `json:"share_copy"`
	LongTitle  string `json:"long_title"`
	Cover      string `json:"cover"`
}

// PGCSection 番剧分段
type PGCSection struct {
	Episodes []PGCEpisode `json:"episodes"`
}

// PGCSeasonSectionResponse 番剧季分段响应 (pgc/web/season/section)
type PGCSeasonSectionResponse struct {
	Code    int              `json:"code"`
	Message string           `json:"message"`
	Result  PGCSeasonSection `json:"result"`
}

// PGCSeasonSection 番剧季分段
type PGCSeasonSection struct {
	MainSection PGCMainSection `json:"main_section"`
	Section     []PGCSection   `json:"section"`
}

// PGCMainSection 番剧主分段
type PGCMainSection struct {
	Episodes []PGCEpisode `json:"episodes"`
}

// PGCPlayURLResponse 番剧播放地址响应 (pgc/player/web/v2/playurl)
type PGCPlayURLResponse struct {
	Code    int         `json:"code"`
	Message string      `json:"message"`
	Result  PGCPlayData `json:"result"`
}

// PGCPlayData 番剧播放数据
type PGCPlayData struct {
	VideoInfo PGCVideoInfo `json:"video_info"`
}

// PGCVideoInfo 番剧视频信息
type PGCVideoInfo struct {
	Dash DashInfo `json:"dash"`
}

// PUGVSeasonResponse 课程API响应 (pugv/view/web/season)
type PUGVSeasonResponse struct {
	Code    int          `json:"code"`
	Message string       `json:"message"`
	Data    PUGVSeasonData `json:"data"`
}

// PUGVSeasonData 课程数据
type PUGVSeasonData struct {
	Episodes []PUGVEpisode `json:"episodes"`
}

// PUGVEpisode 课程剧集
type PUGVEpisode struct {
	ID    int64  `json:"id"`
	Aid   int64  `json:"aid"`
	Cid   int64  `json:"cid"`
	Title string `json:"title"`
	Cover string `json:"cover"`
}

// PUGVPlayURLResponse 课程播放地址响应 (pugv/player/web/playurl)
type PUGVPlayURLResponse struct {
	Code    int          `json:"code"`
	Message string       `json:"message"`
	Data    PUGVPlayData `json:"data"`
}

// PUGVPlayData 课程播放数据
type PUGVPlayData struct {
	Dash DashInfo `json:"dash"`
}
