package hermes

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/url"
	"os"
	"path/filepath"
	"runtime/debug"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/dop251/goja"
	"github.com/rs/zerolog"

	"wx_channel/pkg/util"
)

// EventType 下载器事件类型。
type EventType string

const (
	EventCreated  EventType = "created"
	EventStarted  EventType = "started"
	EventProgress EventType = "progress"
	EventPaused   EventType = "paused"
	EventFinished EventType = "finished"
	EventFailed   EventType = "failed"
	EventDeleted  EventType = "deleted"
)

// 任务状态值与持久化层的 download_task_v1 状态保持稳定映射。
const (
	TaskStatusWaiting     = 0
	TaskStatusPreparing   = 1
	TaskStatusDownloading = 2
	TaskStatusPaused      = 3
	TaskStatusMerging     = 4
	TaskStatusFinished    = 5
	TaskStatusFailed      = 6
	TaskStatusCancelled   = 7
)

const (
	ResourceTypeFile       = "FILE"
	ResourceTypeCollection = "COLLECTION"
	ResourceTypeStream     = "STREAM"
)

const (
	defaultSegmentCount = 32
	minimumSegmentSize  = int64(25 * 1024 * 1024)
	progressInterval    = 500 * time.Millisecond
	progressLogInterval = 3 * time.Second
	maxReadAttempts     = 3
)

// Endpoint 是协议驱动需要的下载源信息。Headers 和 Cookies 仅传给驱动，
// 不会被写入日志或事件。
type Endpoint struct {
	ID       int
	Protocol string
	URL      string
	Priority int
	Headers  map[string]string
	Cookies  string
}

// Task 下载器需要的任务信息（由外部通过 LoadTask 提供）。
// ResourceID 用于标识当前正在处理的资源，在多资源下载时传递资源级上下文。
type Task struct {
	ID               int
	Name             string
	SavePath         string
	FilenameTemplate string
	ResourceID       int
	Platform         string    // PlatformId from DB, used by postprocessor for platform routing
	Endpoints        []Endpoint
	Resources        []Resource
	Config           string // ConfigJSON from DB, download configuration for hooks
	Metadata         string // MetadataJSON from DB, content metadata for hooks
}

// Resource 是 Task 中可独立下载的文件资源。
type Resource struct {
	ID           int
	Name         string
	Kind         string // "html", "image", "video", etc.
	ResourceType string // "FILE" | "STREAM"
	Endpoints    []Endpoint
	Extra        map[string]string // 用户自定义字段，与下载无关，透传到 hook
	Extension    string            // 用户指定的后缀，Content-Type 和 magic bytes 都不可用时使用（如 ".mp4"）
}

// SegmentRange 是协议无关的有限字节范围，两端均包含。
type SegmentRange struct {
	Index       int
	OffsetStart int64
	OffsetEnd   int64
	Size        int64
}

// Segment 是 Store 中可恢复的统一分片状态。
type Segment struct {
	ID          int
	Index       int
	URL         string
	OffsetStart int64
	OffsetEnd   int64
	Size        int64
	Downloaded  int64
}

// EventHandler 接收任务生命周期和进度事件。
// progress 为 nil 时表示非进度事件（如 started, finished, failed 等）。
type EventHandler func(taskID int, event EventType, progress *TaskProgress)

// TaskProgress carries the current aggregate download progress, computed
// entirely from in-memory state without database queries.
type TaskProgress struct {
	TotalSize      int64              `json:"total_size"`
	Downloaded     int64              `json:"downloaded"`
	Speed          int64              `json:"speed"`
	ResourceCount  int                `json:"resource_count"`
	Resources      []ResourceProgress `json:"resources"`
	Keepalive      bool               `json:"-"` // true when emitted as keepalive (no real progress change)
}

// ResourceProgress carries a single resource's download progress.
type ResourceProgress struct {
	ID           int    `json:"id"`
	Name         string `json:"name,omitempty"`
	Kind         string `json:"kind,omitempty"`
	ResourceType string `json:"resource_type,omitempty"`
	Size         int64  `json:"size"`
	Downloaded   int64  `json:"downloaded"`
	Speed        int64  `json:"speed"`
}

type segmentProgress struct {
	slot       int
	downloaded int64
	speed      int64
	done       bool
	err        error
}

// PreparedResource 是驱动探测得到的协议无关资源信息。
type PreparedResource struct {
	Size          int64
	SupportsRange bool
	ContentType   string
	ProbeData     []byte // 探测请求返回的前 512 字节，用于 magic bytes 检测
}

// ReadRequest 描述 Writer 希望从协议驱动读取的范围。
type ReadRequest struct {
	OffsetStart int64
	OffsetEnd   int64
	UseRange    bool
}

type endpointCandidate struct {
	endpoint Endpoint
	protocol string
	driver   ProtocolDriver
}

// ProtocolDriver 只负责连接、认证、探测和读取；文件布局、并发和状态机由下载器负责。
// 新协议注册驱动即可接入调度器，不应在驱动中直接写目标文件。
type ProtocolDriver interface {
	Protocols() []string
	Prepare(ctx context.Context, endpoint Endpoint) (PreparedResource, error)
	Open(ctx context.Context, endpoint Endpoint, request ReadRequest) (io.ReadCloser, error)
}

// Store 隔离下载执行层与数据库。
type Store interface {
	LoadTask(taskID int) (*Task, error)
	UpdateStatus(taskID int, status int) error
	ActivateTask(taskID int) error
	UpdateProgress(taskID int, downloaded int64, speed int64) error
	UpdateResourceSize(taskID int, size int64) error
	DeactivateConnections(taskID int) error
	FinishTask(taskID int) error
	RecordError(taskID int, errMsg string) error
	CreateSegments(resourceID int, url string, ranges []SegmentRange) ([]int, error)
	LoadSegmentInfo(resourceID int) ([]Segment, error)
	UpdateSegmentProgress(segID int, downloaded int64) error
}

// ResourceStore 为多资源任务提供精确到资源的进度更新能力。
// 未实现时 Engine 回退到 Store 的任务级更新方法。
type ResourceStore interface {
	UpdateResourceProgress(resourceID int, downloaded int64, speed int64) error
	UpdateResourceSizeByID(resourceID int, size int64) error
	FinishResource(resourceID int) error
}

// OutputNameUpdate keeps persisted download metadata aligned with the output
// path chosen from a response Content-Type before the first file write.
type OutputNameUpdate struct {
	TaskID       int
	ResourceID   int
	ResourceName string
	TaskName     string
	SavePath     string
}

// OutputNameStore is implemented by stores that persist task/resource output
// names. It is optional so non-persistent Engine users remain supported.
type OutputNameStore interface {
	UpdateOutputName(update OutputNameUpdate) error
}

// Postprocessor defines platform-specific post-download processing.
// Called by Engine after all resources download, before .tmp renaming and DB updates.
type Postprocessor interface {
	Process(ctx context.Context, info *PostprocessInfo) error
}

// PostprocessInfo provides postprocessing context.
type PostprocessInfo struct {
	TaskID    int
	TaskName  string
	SavePath  string
	Config    map[string]any
	Metadata  map[string]any
	Resources []PostprocessResource
}

// PostprocessResource describes one downloaded resource for postprocessing.
type PostprocessResource struct {
	ID           int
	Name         string            // Current filename
	Kind         string            // "video", "image", "html", etc.
	ResourceType string            // "FILE", "STREAM"
	Extra        map[string]string // Platform metadata (decode_key, etc.)
	TargetExt    string            // Correct final extension (e.g., ".mp4")
	FilePath     string            // Absolute path to downloaded file
}

// Engine 是协议无关的有限资源下载调度器。
// FILE 和 COLLECTION 由同一任务调度，STREAM 由录制调度器处理。
type Engine struct {
	mu                  sync.Mutex
	eventMu             sync.RWMutex
	maxConcurrent       int
	sem                 chan struct{}
	jobs                map[int]*job
	store               Store
	logger              zerolog.Logger
	onEvent             EventHandler
	drivers             map[string]ProtocolDriver
	filenameTemplate    string
	hooks               *HookManager
	basePath            string // absolute download root directory
	postprocessor       Postprocessor
	progressMu          sync.Mutex
	progressCache       map[int]*progressTracker // keyed by task ID
	progressEmitInterval time.Duration           // interval for periodic progress emission
	speedLimit           int64                    // per-segment download speed limit (bytes/sec), 0 means no limit
	segmentConcurrency   int                      // max concurrent segments per resource, 0 means unlimited (legacy)
}

// progressTracker holds in-memory progress for all resources of a task.
type progressTracker struct {
	mu                   sync.Mutex
	resources            map[int]*resourceTracker
	order                []int // resource IDs in merge_order
	lastEmitDownloaded   int64     // last emitted total downloaded, used to skip duplicate broadcasts
	lastEmitSpeed        int64     // last emitted total speed
	lastEmitTime         time.Time // last emission time, used for keepalive when segments are connecting
}

// resourceTracker holds the current download progress and metadata of a single resource.
// resourceTracker holds the current download progress and metadata of a single resource.
// speed stores the real-time speed reported by the download loop (copyReader/downloadSegment),
// which is updated every progressInterval (500ms). snapshotProgress uses this value directly
// for the WS push rather than re-computing from deltas, ensuring speed is never stale.
type resourceTracker struct {
	size         int64
	downloaded   int64
	speed        int64
	name         string
	kind         string
	resourceType string
}

type cancellationReason uint8

const (
	cancelNone cancellationReason = iota
	cancelPause
	cancelDelete
)

type job struct {
	ctx    context.Context
	cancel context.CancelFunc
	done   chan struct{}

	mu     sync.Mutex
	reason cancellationReason
}

func (j *job) stop(reason cancellationReason) {
	j.mu.Lock()
	if reason > j.reason {
		j.reason = reason
	}
	j.mu.Unlock()
	j.cancel()
}

func (j *job) cancellationReason() cancellationReason {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.reason
}

// NewOpt is the configuration struct for Engine construction.
type NewOpt struct {
	Store               Store
	Logger              *zerolog.Logger
	MaxConcurrent       int
	FilenameTemplate    string
	BasePath            string
	ProgressEmitInterval time.Duration // 进度事件发射间隔，<=0 使用默认 180ms
	SpeedLimit          int64          // 每分片下载速度限制 (bytes/sec)，0 表示不限速
	SegmentConcurrency  int            // 每个资源的分片并发下载数，<=0 使用默认 5
}

// New creates a new Engine from the given configuration.
func New(opt NewOpt) *Engine {
	maxConcurrent := opt.MaxConcurrent
	if maxConcurrent <= 0 {
		maxConcurrent = 3
	}
	progressEmitInterval := opt.ProgressEmitInterval
	if progressEmitInterval <= 0 {
		progressEmitInterval = 180 * time.Millisecond
	}
	segmentConcurrency := opt.SegmentConcurrency
	if segmentConcurrency <= 0 {
		segmentConcurrency = 5
	}
	logger := zerolog.Nop()
	if opt.Logger != nil {
		logger = *opt.Logger
	}
	e := &Engine{
		maxConcurrent:        maxConcurrent,
		sem:                  make(chan struct{}, maxConcurrent),
		jobs:                 make(map[int]*job),
		store:                opt.Store,
		logger:               logger,
		drivers:              make(map[string]ProtocolDriver),
		filenameTemplate:     opt.FilenameTemplate,
		basePath:             opt.BasePath,
		progressCache:        make(map[int]*progressTracker),
		progressEmitInterval: progressEmitInterval,
		speedLimit:           opt.SpeedLimit,
		segmentConcurrency:   segmentConcurrency,
	}
	return e
}

// SetEventHandler 设置任务生命周期和进度事件处理器。传入 nil 禁用事件回调。
func (d *Engine) SetEventHandler(handler EventHandler) {
	d.eventMu.Lock()
	defer d.eventMu.Unlock()
	d.onEvent = handler
}

// SetHooks 设置 JS hook 管理器。传入 nil 禁用 hook。
func (d *Engine) SetHooks(h *HookManager) {
	d.hooks = h
}

// SetPostprocessor registers platform-specific post-processing.
func (d *Engine) SetPostprocessor(p Postprocessor) {
	d.postprocessor = p
}

// RegisterProtocol 注册或替换协议驱动。协议名不区分大小写。
func (d *Engine) RegisterProtocol(driver ProtocolDriver) {
	if driver == nil {
		return
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	for _, protocol := range driver.Protocols() {
		protocol = strings.ToLower(strings.TrimSpace(protocol))
		if protocol != "" {
			d.drivers[protocol] = driver
		}
	}
}

// Start 将任务交给调度器。获取并发槽位在后台进行，因此队列不会阻塞 API 请求。
func (d *Engine) Start(taskID int) error {
	if taskID <= 0 {
		return errors.New("taskID 必须大于 0")
	}
	if d.store == nil {
		return errors.New("download task store is nil")
	}

	d.mu.Lock()
	if _, exists := d.jobs[taskID]; exists {
		d.mu.Unlock()
		return nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	job := &job{ctx: ctx, cancel: cancel, done: make(chan struct{})}
	d.jobs[taskID] = job
	d.mu.Unlock()

	if err := d.store.UpdateStatus(taskID, TaskStatusPreparing); err != nil {
		cancel()
		d.mu.Lock()
		if d.jobs[taskID] == job {
			delete(d.jobs, taskID)
		}
		d.mu.Unlock()
		close(job.done)
		return fmt.Errorf("更新准备状态失败: %w", err)
	}
	d.emit(taskID, EventCreated)
	d.logger.Info().Int("taskID", taskID).Msg("task started")
	go d.schedule(taskID, job)
	return nil
}

// Pause 取消并等待当前执行实例退出，保证随后 Resume 不会与旧 Writer 同时写文件。
func (d *Engine) Pause(taskID int) {
	if job := d.findJob(taskID); job != nil {
		job.stop(cancelPause)
		<-job.done
	}
}

// PauseAll 暂停所有进行中或排队中的下载。
func (d *Engine) PauseAll() {
	d.mu.Lock()
	jobs := make([]*job, 0, len(d.jobs))
	for _, job := range d.jobs {
		jobs = append(jobs, job)
	}
	d.mu.Unlock()
	for _, job := range jobs {
		job.stop(cancelPause)
	}
	for _, job := range jobs {
		<-job.done
	}
}

// Delete 停止执行实例并标记任务为取消状态。
// 数据库实体的软删除仍由 API handler 负责。
func (d *Engine) Delete(taskID int) {
	if job := d.findJob(taskID); job != nil {
		job.stop(cancelDelete)
		<-job.done
		_ = d.store.UpdateStatus(taskID, TaskStatusCancelled)
		d.logger.Info().Int("taskID", taskID).Msg("task deleted")
		d.emit(taskID, EventDeleted)
		d.deleteTracker(taskID)
	}
}

func (d *Engine) findJob(taskID int) *job {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.jobs[taskID]
}

func (d *Engine) schedule(taskID int, job *job) {
	acquired := false
	defer func() {
		if acquired {
			<-d.sem
		}
		d.mu.Lock()
		if d.jobs[taskID] == job {
			delete(d.jobs, taskID)
		}
		d.mu.Unlock()
		close(job.done)
	}()

	select {
	case d.sem <- struct{}{}:
		acquired = true
	case <-job.ctx.Done():
		d.handleCancellation(taskID, job)
		return
	}

	var runErr error
	func() {
		defer func() {
			if recovered := recover(); recovered != nil {
				runErr = fmt.Errorf("下载协程异常退出: %v", recovered)
				d.logger.Error().
					Int("taskID", taskID).
					Interface("panic", recovered).
					Str("stack", string(debug.Stack())).
					Msg("download goroutine panicked")
			}
		}()
		runErr = d.run(taskID, job.ctx)
	}()

	if errors.Is(runErr, context.Canceled) || job.ctx.Err() != nil {
		d.handleCancellation(taskID, job)
		return
	}
	if runErr != nil {
		d.failTask(taskID, runErr.Error())
	}
}

func (d *Engine) handleCancellation(taskID int, job *job) {
	if job.cancellationReason() == cancelPause {
		d.pauseTask(taskID)
	}
}

func (d *Engine) run(taskID int, ctx context.Context) error {
	info, err := d.store.LoadTask(taskID)
	if err != nil {
		return fmt.Errorf("加载任务信息失败: %w", err)
	}
	if info == nil {
		return errors.New("加载任务信息失败: task is nil")
	}
	if len(info.Resources) == 0 {
		return errors.New("任务没有可下载资源")
	}
	resources := info.Resources

	// 任务启动日志：记录任务基本信息
	d.logger.Info().
		Int("taskID", taskID).
		Str("taskName", info.Name).
		Str("savePath", info.SavePath).
		Int("resourceCount", len(resources)).
		Msg("download task started")

	// 记录每个资源的详细信息
	for i, r := range resources {
		d.logger.Info().
			Int("taskID", taskID).
			Int("resourceID", r.ID).
			Int("resourceIndex", i+1).
			Str("resourceName", r.Name).
			Str("resourceKind", r.Kind).
			Str("resourceType", r.ResourceType).
			Int("endpointCount", len(r.Endpoints)).
			Msg("resource info")
	}

	if err := d.store.UpdateStatus(taskID, TaskStatusDownloading); err != nil {
		return fmt.Errorf("更新下载状态失败: %w", err)
	}
	if err := d.store.ActivateTask(taskID); err != nil {
		return fmt.Errorf("激活任务失败: %w", err)
	}
	d.emit(taskID, EventStarted)

	config, _ := parseConfigAndMetadata(info.Config, info.Metadata)

	// 预探测所有资源大小，记录时间开销
	probeStart := time.Now()
	resourceSizes := d.ensureResourceSizes(ctx, taskID, resources)
	probeElapsed := time.Since(probeStart).Round(time.Millisecond)

	d.initTracker(taskID, resourceSizes, resources)

	// 启动定时进度发射
	progressTicker := time.NewTicker(d.progressEmitInterval)
	defer progressTicker.Stop()
	progressDone := make(chan struct{})
	emitDone := make(chan struct{})
	defer func() {
		close(progressDone) // signal goroutine to exit on normal completion
		<-emitDone
	}()
	go func() {
		defer close(emitDone)
		for {
			select {
			case <-progressTicker.C:
				d.emitProgress(taskID)
			case <-progressDone:
				d.emitProgress(taskID) // 最后发送一次最终进度
				return
			case <-ctx.Done():
				d.emitProgress(taskID) // 最后发送一次最终进度
				return
			}
		}
	}()

	// 统计并记录资源大小探测结果
	var totalTaskSize int64
	knownSizes := 0
	unknownSizes := 0
	for _, r := range resources {
		if sz, ok := resourceSizes[r.ID]; ok && sz > 0 {
			knownSizes++
			totalTaskSize += sz
			d.logger.Info().
				Int("taskID", taskID).
				Int("resourceID", r.ID).
				Str("resourceName", r.Name).
				Int64("resourceSize", sz).
				Str("resourceSizeReadable", formatSize(sz)).
				Msg("resource size probed")
		} else {
			unknownSizes++
		}
	}
	hasSizes := totalTaskSize > 0 && len(resourceSizes) > 1

	if totalTaskSize > 0 {
		d.logger.Info().
			Int("taskID", taskID).
			Int64("totalSize", totalTaskSize).
			Str("totalSizeReadable", formatSize(totalTaskSize)).
			Int("resourceCount", len(resources)).
			Int("knownSizeCount", knownSizes).
			Int("unknownSizeCount", unknownSizes).
			Str("probeElapsed", probeElapsed.String()).
			Msg("task size summary")
	} else {
		d.logger.Info().
			Int("taskID", taskID).
			Int("resourceCount", len(resources)).
			Int("unknownSizeCount", unknownSizes).
			Str("probeElapsed", probeElapsed.String()).
			Msg("task total size unknown, downloading resource by resource")
	}

	// 并发下载所有资源
	downloadStart := time.Now()
	var extensionsMu sync.Mutex
	resourceExtensions := make(map[int]string)
	var completedSize atomic.Int64

	type resourceResult struct {
		filePath   string
		err        error
		elapsed    time.Duration
	}
	results := make([]*resourceResult, len(resources))

	downloadCtx, cancelDownloads := context.WithCancel(ctx)
	defer cancelDownloads()

	var wg sync.WaitGroup
	var firstErr error
	var errOnce sync.Once

	for i, resource := range resources {
		d.logger.Info().
			Int("taskID", taskID).
			Int("resourceID", resource.ID).
			Int("resourceIndex", i+1).
			Int("totalResources", len(resources)).
			Str("resourceName", resource.Name).
			Msg("downloading resource")

		wg.Add(1)
		go func(idx int, res Resource) {
			defer wg.Done()
			resStart := time.Now()
			localExts := make(map[int]string)
			filePath, err := d.downloadResource(downloadCtx, taskID, info.SavePath, res.ResourceType, res, config, localExts)
			elapsed := time.Since(resStart).Round(time.Millisecond)

			results[idx] = &resourceResult{filePath: filePath, err: err, elapsed: elapsed}

			if err != nil {
				if !errors.Is(err, context.Canceled) && downloadCtx.Err() == nil {
					errOnce.Do(func() {
						firstErr = fmt.Errorf("资源 %s 下载失败: %w", res.Name, err)
						cancelDownloads()
					})
				}
				d.logger.Error().
					Int("taskID", taskID).
					Int("resourceID", res.ID).
					Int("resourceIndex", idx+1).
					Str("resourceName", res.Name).
					Str("elapsed", elapsed.String()).
					Err(err).
					Msg("resource download failed")
				return
			}

			if sz, ok := resourceSizes[res.ID]; ok {
				completedSize.Add(sz)
			}
			extensionsMu.Lock()
			for k, v := range localExts {
				resourceExtensions[k] = v
			}
			extensionsMu.Unlock()

			d.logger.Info().
				Int("taskID", taskID).
				Int("resourceID", res.ID).
				Int("totalResources", len(resources)).
				Str("elapsed", elapsed.String()).
				Msg("resource downloaded")
		}(i, resource)
	}
	wg.Wait()

	// 如果父 context 已被取消（pause/delete），直接返回取消原因，
	// 不要继续执行 finishTask，避免状态跃迁 Finished → Paused 的竞争。
	if err := context.Cause(ctx); err != nil {
		return err
	}

	if firstErr != nil {
		return firstErr
	}

	// 按原始顺序收集文件路径
	filePaths := make([]string, 0, len(resources))
	for _, r := range results {
		if r != nil {
			filePaths = append(filePaths, r.filePath)
		}
	}

	if hasSizes && totalTaskSize > 0 {
		downloaded := completedSize.Load()
		totalRes := len(filePaths)
		pct := float64(downloaded) * 100 / float64(totalTaskSize)
		d.logger.Info().
			Int("taskID", taskID).
			Int64("downloadedSize", downloaded).
			Int64("totalSize", totalTaskSize).
			Float64("progressPercent", pct).
			Int("completedResources", totalRes).
			Int("totalResources", len(resources)).
			Msg("overall concurrent download progress")
	}

	// 所有资源下载完毕，记录总结信息
	downloadElapsed := time.Since(downloadStart).Round(time.Millisecond)
	logEvent := d.logger.Info().
		Int("taskID", taskID).
		Int("resourceCount", len(resources)).
		Str("downloadElapsed", downloadElapsed.String())
	if totalTaskSize > 0 && downloadElapsed.Seconds() > 0 {
		avgSpeed := int64(float64(totalTaskSize) / downloadElapsed.Seconds())
		logEvent.
			Int64("totalSize", totalTaskSize).
			Str("totalSizeReadable", formatSize(totalTaskSize)).
			Int64("avgSpeedBytes", avgSpeed).
			Str("avgSpeed", formatSpeed(avgSpeed))
	}
	logEvent.Msg("all resources downloaded, starting task finalization")

	return d.finishTask(taskID, strings.Join(filePaths, ", "), resourceExtensions)
}

func (d *Engine) downloadResource(ctx context.Context, taskID int, savePath string, resourceType string, resource Resource, config map[string]any, resourceExtensions map[int]string) (string, error) {
	originalDBName := resource.Name
	configJSON, _ := json.Marshal(config)
	resourceTask := &Task{
		ID:               taskID,
		Name:             resource.Name,
		SavePath:         savePath,
		FilenameTemplate: d.filenameTemplate,
		ResourceID:       resource.ID,
		Endpoints:        resource.Endpoints,
		Config:           string(configJSON),
	}
	candidates, err := d.endpointCandidates(resourceTask)
	if err != nil {
		return "", err
	}

	var endpointErrors []string
	var filePath string
	var expectedSize int64
	for _, candidate := range candidates {
		if err := context.Cause(ctx); err != nil {
			return "", err
		}
		if candidate.driver == nil {
			endpointErrors = append(endpointErrors, fmt.Sprintf("%s: 未注册协议驱动", candidate.protocol))
			continue
		}

		prepared, prepareErr := prepareWithRetry(ctx, candidate.driver, candidate.endpoint)
		if prepareErr != nil {
			if errors.Is(prepareErr, context.Canceled) {
				return "", prepareErr
			}
			endpointErrors = append(endpointErrors, fmt.Sprintf("%s: %v", candidate.protocol, prepareErr))
			continue
		}
		if prepared.Size < 0 {
			prepared.Size = 0
		}
		if expectedSize > 0 && prepared.Size > 0 && prepared.Size != expectedSize {
			endpointErrors = append(endpointErrors, fmt.Sprintf("%s: 镜像资源大小不一致", candidate.protocol))
			continue
		}
		if expectedSize == 0 && prepared.Size > 0 {
			expectedSize = prepared.Size
		}
		if prepared.Size > 0 {
			if err := d.updateResourceSize(taskID, resource.ID, prepared.Size); err != nil {
				return "", fmt.Errorf("更新资源大小失败: %w", err)
			}
			d.updateTrackerSize(taskID, resource.ID, prepared.Size)
		}
		if resourceTask.FilenameTemplate != "" {
			meta := buildTemplateMeta(resource.Extra, config, resourceTask.Name)
			rawName := resourceTask.Name
			if newName := d.applyFilenameTemplate(resourceTask, candidate.endpoint.URL, meta); newName != "" {
				resourceTask.Name = newName
				d.logger.Info().
					Int("taskID", taskID).
					Int("resourceID", resource.ID).
					Str("oldName", rawName).
					Str("newName", newName).
					Str("template", resourceTask.FilenameTemplate).
					Interface("meta", meta).
					Msg("filename template applied")
			}
		}

		// onFilename hook: 用户自定义最终文件名
		if d.hooks != nil && d.hooks.HasFilenameHook() {
			params := &FilenameParams{
				Meta: buildResourceMeta(resource.Extra, config),
				Task: TaskInfo{
					Name:     resourceTask.Name,
					SavePath: savePath,
					Config:   config,
				},
				Config: config,
			}
			rawName := resourceTask.Name
			if newName, err := d.hooks.InvokeFilenameHook(params, resourceTask.Name); err != nil {
				d.logger.Warn().Err(err).Msg("onFilename hook execution failed")
			} else if newName != "" {
				resourceTask.Name = newName
				d.logger.Info().
					Int("taskID", taskID).
					Int("resourceID", resource.ID).
					Str("oldName", rawName).
					Str("newName", newName).
					Msg("onFilename hook applied")
			}
		}

		_, err = d.processOutputFilename(resourceTask, candidate.endpoint.URL, prepared, resource.Extension, originalDBName, resourceExtensions)
		if err != nil {
			return "", err
		}
		filePath, err = d.filePathForResource(resourceTask, candidate.endpoint.URL)
		if err != nil {
			return "", err
		}
		if err := os.MkdirAll(filepath.Dir(filePath), 0755); err != nil {
			return "", fmt.Errorf("创建下载目录失败: %w", err)
		}

		d.logger.Info().
			Int("taskID", taskID).
			Int("resourceID", resource.ID).
			Str("filePath", d.relLogPath(filePath)).
			Msg("starting resource download")

		segmentCount := chooseSegmentCount(prepared)
		d.logger.Info().
			Int("taskID", taskID).
			Int("resourceID", resource.ID).
			Bool("segmented", segmentCount > 1).
			Int("segmentCount", segmentCount).
			Int64("segmentSize", minimumSegmentSize).
			Msg("download mode selected")
		if segmentCount > 1 {
			err = d.downloadSegments(ctx, candidate.driver, candidate.endpoint, filePath, resource.ID, prepared.Size, segmentCount, taskID)
		} else {
			err = d.downloadFile(ctx, candidate.driver, candidate.endpoint, filePath, resource.ID, prepared, taskID)
		}
		if err == nil {
			d.logger.Info().
				Int("taskID", taskID).
				Int("resourceID", resource.ID).
				Str("filePath", d.relLogPath(filePath)).
				Msg("data transfer completed")
			if prepared.Size <= 0 {
				if fileInfo, statErr := os.Stat(filePath); statErr == nil {
					if err := d.updateResourceSize(taskID, resource.ID, fileInfo.Size()); err != nil {
						return "", fmt.Errorf("更新资源最终大小失败: %w", err)
					}
					d.updateTrackerSize(taskID, resource.ID, fileInfo.Size())
				}
			}
			if store, ok := d.store.(ResourceStore); ok {
				d.logger.Info().
					Int("taskID", taskID).
					Int("resourceID", resource.ID).
					Msg("persisting resource state")
				if err := store.FinishResource(resource.ID); err != nil {
					return "", fmt.Errorf("完成资源持久化失败: %w", err)
				}
			}
			return filePath, nil
		}
		if errors.Is(err, context.Canceled) || ctx.Err() != nil {
			return "", context.Cause(ctx)
		}
		endpointErrors = append(endpointErrors, fmt.Sprintf("%s: %v", candidate.protocol, err))
		d.logger.Warn().
			Int("endpointID", candidate.endpoint.ID).
			Int("taskID", taskID).
			Int("resourceID", resource.ID).
			Err(err).
			Msg("endpoint failed, trying next mirror")
	}
	return "", fmt.Errorf("所有下载端点均不可用: %s", strings.Join(endpointErrors, "; "))
}

// processOutputFilename 统一处理下载资源输出文件名。
// 在 filenameTemplate 和 onFilename hook 处理后调用，完成：
//  1. 确定文件扩展名（Content-Type → magic bytes → 用户指定回退）
//  2. 用户输入永远当做纯文件名（忽略其中可能存在的扩展名），系统负责追加扩展名
//  3. 清理并截断基础文件名（保留目录部分）
//  4. 拼回完整路径并更新任务/资源信息到数据库
//
// 每步处理均输出日志，便于问题排查。
func (d *Engine) processOutputFilename(task *Task, endpointURL string, prepared PreparedResource, extensionFallback string, originalDBName string, resourceExtensions map[int]string) (bool, error) {
	if task == nil || task.ResourceID <= 0 {
		return false, nil
	}

	rawName := strings.TrimSpace(task.Name)
	if rawName == "" {
		return false, nil
	}

	// 步骤 1: 分离目录和基础文件名（用户输入是纯文件名，不自带扩展名）
	dir, baseName := filepath.Split(rawName)
	d.logger.Info().
		Int("taskID", task.ID).
		Int("resourceID", task.ResourceID).
		Str("rawName", rawName).
		Str("dir", dir).
		Str("baseName", baseName).
		Msg("output filename processing started")

	// 步骤 2: 确定扩展名
	// 优先级：Content-Type → magic bytes → 用户指定回退后缀
	ext := extensionForContentType(prepared.ContentType)
	if ext != "" {
		d.logger.Info().
			Int("taskID", task.ID).
			Int("resourceID", task.ResourceID).
			Str("extension", ext).
			Str("contentType", prepared.ContentType).
			Msg("extension from content type")
	}
	if ext == "" {
		if detectedType := detectContentTypeFromBytes(prepared.ProbeData); detectedType != "" {
			ext = extensionForContentType(detectedType)
			if ext != "" {
				d.logger.Info().
				Int("taskID", task.ID).
				Int("resourceID", task.ResourceID).
				Str("extension", ext).
				Str("detectedType", detectedType).
				Msg("extension from magic bytes")
			}
		}
	}
	if ext == "" {
		ext = extensionFallback
		if ext != "" {
			d.logger.Info().
				Int("taskID", task.ID).
				Int("resourceID", task.ResourceID).
				Str("extension", ext).
				Msg("using user-specified fallback extension")
		}
	}

	// 持久化扩展名，供 finishTask 阶段文件重命名使用
	if ext != "" && resourceExtensions != nil {
		resourceExtensions[task.ResourceID] = ext
	}

	// 步骤 3: 检查是否已存在下载分片（断点续传跳过文件名处理）
	if ext != "" && task.ResourceID > 0 {
		segments, err := d.store.LoadSegmentInfo(task.ResourceID)
		if err != nil {
			return false, fmt.Errorf("读取已有下载分片失败: %w", err)
		}
		if len(segments) > 0 {
			d.logger.Info().
			Int("taskID", task.ID).
			Int("resourceID", task.ResourceID).
			Int("segmentCount", len(segments)).
			Msg("existing segments found, skipping filename processing (resume)")
			return false, nil
		}
	}

	// 步骤 4: 检查输出文件是否已存在（检查 .tmp 和已后处理的最终文件）
	if ext != "" {
		tmpExt := ".tmp"
		// 需要检查的潜在文件名：临时文件 .tmp 和 已后处理的最终文件（带 config suffix）
		candidateNames := []string{dir + baseName + tmpExt}
		if cfgSuffix := getConfigString(task.Config, "suffix"); cfgSuffix != "" && cfgSuffix != tmpExt {
			candidateNames = append(candidateNames, dir+baseName+cfgSuffix)
		}

		var currentPath string
		var fileExists bool
		for _, tryName := range candidateNames {
			tmpTask := &Task{
				ID: task.ID, Name: tryName,
				SavePath: task.SavePath, ResourceID: task.ResourceID,
			}
			if path, err := d.filePathForResource(tmpTask, endpointURL); err == nil {
				if info, statErr := os.Stat(path); statErr == nil && info.Size() > 0 {
					currentPath = path
					fileExists = true
					d.logger.Info().
						Int("taskID", task.ID).
						Int("resourceID", task.ResourceID).
						Str("filePath", currentPath).
						Msg("existing output file detected")
					break
				}
			}
		}

		if fileExists {
			d.logger.Info().
			Int("taskID", task.ID).
			Int("resourceID", task.ResourceID).
			Str("filePath", currentPath).
			Str("config", task.Config).
			Msg("file exists with config")
			isDup := getConfigBool(task.Config, "duplicate")
			d.logger.Info().
				Int("taskID", task.ID).
				Int("resourceID", task.ResourceID).
				Bool("duplicate", isDup).
				Msg("duplicate config parsed")
			// duplicate=true: 临时文件已存在时自动追加数字后缀 (1), (2) ...
			if isDup {
				newName := d.findNextDuplicateName(task, currentPath, dir, baseName, tmpExt)
				d.logger.Info().
				Int("taskID", task.ID).
				Int("resourceID", task.ResourceID).
				Str("existingPath", currentPath).
				Str("newName", newName).
				Msg("file exists, duplicate enabled")
				task.Name = newName
				// DB 持久化临时文件名，最终扩展名由 finishTask 阶段写入
				if _, err := d.persistResourceName(task, newName, originalDBName, "duplicate"); err != nil {
					d.logger.Warn().
						Int("taskID", task.ID).
						Int("resourceID", task.ResourceID).
						Err(err).
						Msg("failed to update resource name")
				}
				return false, nil
			}
			// duplicate=false: 文件已存在，跳过下载但更新 DB 资源名保证一致性
			task.Name = dir + baseName + tmpExt
			d.logger.Info().
				Int("taskID", task.ID).
				Int("resourceID", task.ResourceID).
				Str("existingPath", currentPath).
				Str("oldDBName", originalDBName).
				Str("newDBName", task.Name).
				Msg("file exists, duplicate disabled, resource name persisted to DB")
			if _, err := d.persistResourceName(task, task.Name, originalDBName, "overwrite"); err != nil {
				d.logger.Warn().
					Int("taskID", task.ID).
					Int("resourceID", task.ResourceID).
					Err(err).
					Msg("failed to update resource name")
			}
			return false, nil
		}
	}

	// 步骤 5: 如果没有扩展名，放弃文件名处理
	if ext == "" {
		d.logger.Info().
			Int("taskID", task.ID).
			Int("resourceID", task.ResourceID).
			Msg("cannot determine extension, skipping filename processing")
		return false, nil
	}

	// 步骤 6: 清理并截断基础文件名（保留目录部分不变）
	fp := NewFilenameProcessor("", nil)
	cleanBase, err := fp.SanitizeFilename(baseName)
	if err != nil {
		return false, fmt.Errorf("清理文件名失败: %w", err)
	}
	d.logger.Info().
		Int("taskID", task.ID).
		Int("resourceID", task.ResourceID).
		Str("oldName", baseName).
		Str("cleanName", cleanBase).
		Msg("filename sanitized")

	// 截断过长文件名（235字节限制需包含临时扩展名 .tmp）
	tmpExt := ".tmp"
	maxBaseLen := fp.maxNameLength - len(tmpExt)
	if maxBaseLen > 0 && len(cleanBase) > maxBaseLen {
		truncated := fp.truncateString(cleanBase, maxBaseLen)
		d.logger.Info().
			Int("taskID", task.ID).
			Int("resourceID", task.ResourceID).
			Int("oldLen", len(cleanBase)).
			Int("newLen", len(truncated)).
			Msg("filename truncated due to length")
		cleanBase = truncated
	}
	if cleanBase == "" {
		return false, fmt.Errorf("文件名仅包含无效字符")
	}

	// 步骤 7: 拼回完整临时文件路径（.tmp 后缀，最终扩展名由 finishTask 阶段写入）
	resourceName := dir + cleanBase + tmpExt
	d.logger.Info().
		Int("taskID", task.ID).
		Int("resourceID", task.ResourceID).
		Str("resourceName", resourceName).
		Str("baseName", cleanBase).
		Str("tmpExt", tmpExt).
		Str("dir", dir).
		Msg("final temp output filename")

	// 步骤 8: 与数据库原始名称比对，名称未变化则跳过 DB 更新
	if resourceName == originalDBName {
		d.logger.Info().
			Int("taskID", task.ID).
			Int("resourceID", task.ResourceID).
			Msg("filename matches DB, skipping DB update")
		task.Name = resourceName
		return false, nil
	}

	// 步骤 9: 更新临时资源名到数据库
	task.Name = resourceName
	if updated, err := d.persistResourceName(task, resourceName, originalDBName, "new"); err != nil {
		return false, err
	} else {
		return updated, nil
	}
}

func extensionForContentType(contentType string) string {
	mediaType, _, err := mime.ParseMediaType(contentType)
	if err != nil {
		return ""
	}
	mediaType = strings.ToLower(strings.TrimSpace(mediaType))
	if mediaType == "" {
		return ""
	}
	// 优先使用精确映射（处理特殊映射如 image/jpeg→.jpg）
	if ext, ok := contentTypeExtMap[mediaType]; ok {
		return ext
	}
	// 通用二进制流：服务器不知道具体类型，不应从 Content-Type 推断扩展名
	if mediaType == "application/octet-stream" {
		return ""
	}
	// fallback：使用 Go 标准库的 MIME 扩展名表（返回第一个匹配的扩展名）
	exts, err := mime.ExtensionsByType(mediaType)
	if err == nil && len(exts) > 0 {
		return exts[0]
	}
	return ""
}

// contentTypeExtMap 精确 MIME type → 扩展名映射。
// 优先于 mime.ExtensionsByType，用于处理特殊情况（如 .jpg vs .jpe）。
var contentTypeExtMap = map[string]string{
	"image/jpeg":       ".jpg",
	"image/png":        ".png",
	"image/gif":        ".gif",
	"image/webp":       ".webp",
	"image/avif":       ".avif",
	"video/mp4":        ".mp4",
	"video/webm":       ".webm",
	"video/quicktime":  ".mov",
	"video/x-msvideo":  ".avi",
	"video/x-matroska": ".mkv",
	"audio/mpeg":       ".mp3",
	"audio/mp4":        ".m4a",
	"audio/aac":        ".aac",
	"audio/ogg":        ".ogg",
	"application/pdf":  ".pdf",
	"application/zip":  ".zip",
}

// detectContentTypeFromBytes 通过 magic bytes 检测文件类型。
// 返回 MIME type 字符串，未识别返回空字符串。
// 作为 Content-Type 头缺失时的补充检测手段。
func detectContentTypeFromBytes(data []byte) string {
	if len(data) == 0 {
		return ""
	}
	switch {
	// PNG
	case len(data) >= 4 && data[0] == 0x89 && data[1] == 'P' && data[2] == 'N' && data[3] == 'G':
		return "image/png"
	// JPEG
	case len(data) >= 3 && data[0] == 0xFF && data[1] == 0xD8 && data[2] == 0xFF:
		return "image/jpeg"
	// GIF87a / GIF89a
	case len(data) >= 4 && data[0] == 'G' && data[1] == 'I' && data[2] == 'F' && data[3] == '8':
		return "image/gif"
	// WebP
	case len(data) >= 12 && data[0] == 'R' && data[1] == 'I' && data[2] == 'F' && data[3] == 'F' &&
		data[8] == 'W' && data[9] == 'E' && data[10] == 'B' && data[11] == 'P':
		return "image/webp"
	// BMP
	case len(data) >= 2 && data[0] == 'B' && data[1] == 'M':
		return "image/bmp"
	// MP4 / M4A (ftyp box at offset 4)
	case len(data) >= 12 && string(data[4:8]) == "ftyp":
		return "video/mp4"
	// MKV / WebM (EBML header)
	case len(data) >= 4 && data[0] == 0x1A && data[1] == 0x45 && data[2] == 0xDF && data[3] == 0xA3:
		return "video/x-matroska"
	// MP3 (ID3 tag or MPEG sync)
	case len(data) >= 3 && data[0] == 'I' && data[1] == 'D' && data[2] == '3':
		return "audio/mpeg"
	case len(data) >= 2 && data[0] == 0xFF && (data[1]&0xE0) == 0xE0:
		return "audio/mpeg"
	// OGG
	case len(data) >= 4 && data[0] == 'O' && data[1] == 'g' && data[2] == 'g' && data[3] == 'S':
		return "audio/ogg"
	// FLAC
	case len(data) >= 4 && data[0] == 'f' && data[1] == 'L' && data[2] == 'a' && data[3] == 'C':
		return "audio/flac"
	// WAV
	case len(data) >= 12 && string(data[0:4]) == "RIFF" && string(data[8:12]) == "WAVE":
		return "audio/wav"
	// PDF
	case len(data) >= 5 && string(data[0:5]) == "%PDF-":
		return "application/pdf"
	// ZIP (PK\x03\x04)
	case len(data) >= 4 && data[0] == 'P' && data[1] == 'K' && data[2] == 0x03 && data[3] == 0x04:
		return "application/zip"
	// RAR
	case len(data) >= 7 && data[0] == 'R' && data[1] == 'a' && data[2] == 'r' && data[3] == '!' && data[4] == 0x1A && data[5] == 0x07:
		return "application/x-rar-compressed"
	// 7z
	case len(data) >= 6 && data[0] == '7' && data[1] == 'z' && data[2] == 0xBC && data[3] == 0xAF && data[4] == 0x27 && data[5] == 0x1C:
		return "application/x-7z-compressed"
	// GZIP
	case len(data) >= 2 && data[0] == 0x1F && data[1] == 0x8B:
		return "application/gzip"
	default:
		return ""
	}
}

func (d *Engine) updateResourceSize(taskID, resourceID int, size int64) error {
	if store, ok := d.store.(ResourceStore); ok {
		return store.UpdateResourceSizeByID(resourceID, size)
	}
	return d.store.UpdateResourceSize(taskID, size)
}

func (d *Engine) updateResourceProgress(taskID, resourceID int, downloaded, speed int64) error {
	if store, ok := d.store.(ResourceStore); ok {
		return store.UpdateResourceProgress(resourceID, downloaded, speed)
	}
	return d.store.UpdateProgress(taskID, downloaded, speed)
}

func prepareWithRetry(ctx context.Context, driver ProtocolDriver, endpoint Endpoint) (PreparedResource, error) {
	var lastErr error
	for attempt := 0; attempt < maxReadAttempts; attempt++ {
		prepared, err := driver.Prepare(ctx, endpoint)
		if err == nil {
			return prepared, nil
		}
		if errors.Is(err, context.Canceled) {
			return PreparedResource{}, err
		}
		if ctx.Err() != nil {
			return PreparedResource{}, context.Cause(ctx)
		}
		lastErr = err
		if attempt < maxReadAttempts-1 && !waitForRetry(ctx, attempt) {
			return PreparedResource{}, context.Cause(ctx)
		}
	}
	return PreparedResource{}, lastErr
}

func (d *Engine) applyFilenameTemplate(task *Task, endpointURL string, meta map[string]string) string {
	// If template contains {{var}} syntax, use shared template var replacement
	if strings.Contains(task.FilenameTemplate, "{{") {
		return cleanPathSeparators(util.ReplaceTemplateVars(task.FilenameTemplate, meta))
	}

	// Fall through to JS VM evaluation for expression-based templates
	urlBasename := ""
	if u, err := url.Parse(endpointURL); err == nil {
		urlBasename = filepath.Base(u.Path)
	}

	vm := goja.New()
	vm.Set("name", task.Name)
	vm.Set("task_id", task.ID)
	vm.Set("resource_id", task.ResourceID)
	vm.Set("url_basename", urlBasename)

	vm.Set("formatTime", func(call goja.FunctionCall) goja.Value {
		if len(call.Arguments) < 1 {
			return vm.ToValue("")
		}
		return vm.ToValue(time.Now().Format(call.Argument(0).String()))
	})

	vm.Set("padStart", func(call goja.FunctionCall) goja.Value {
		if len(call.Arguments) < 2 {
			return call.Arguments[0]
		}
		s := call.Argument(0).String()
		length := int(call.Argument(1).ToInteger())
		pad := "0"
		if len(call.Arguments) >= 3 {
			pad = call.Argument(2).String()
		}
		for len(s) < length {
			s = pad + s
		}
		return vm.ToValue(s)
	})

	result, err := vm.RunString(task.FilenameTemplate)
	if err != nil {
		d.logger.Warn().Err(err).Msg("filename template error")
		return ""
	}

	return cleanPathSeparators(result.String())
}

// cleanPathSeparators trims whitespace around each / separator in a path string,
// so that e.g. "AuthorName / VideoTitle" becomes "AuthorName/VideoTitle".
// Leading/trailing whitespace is also trimmed.
func cleanPathSeparators(s string) string {
	parts := strings.Split(s, "/")
	for i, p := range parts {
		parts[i] = strings.TrimSpace(p)
	}
	return strings.Trim(strings.Join(parts, "/"), "/")
}

func (d *Engine) endpointCandidates(info *Task) ([]endpointCandidate, error) {
	endpoints := append([]Endpoint(nil), info.Endpoints...)
	if len(endpoints) == 0 {
		return nil, errors.New("任务没有可用下载端点")
	}
	sort.SliceStable(endpoints, func(i, j int) bool { return endpoints[i].Priority < endpoints[j].Priority })

	candidates := make([]endpointCandidate, 0, len(endpoints))
	for _, endpoint := range endpoints {
		protocol := strings.ToLower(strings.TrimSpace(endpoint.Protocol))
		if protocol == "" {
			parsed, err := url.Parse(endpoint.URL)
			if err == nil {
				protocol = strings.ToLower(parsed.Scheme)
			}
		}
		d.mu.Lock()
		driver := d.drivers[protocol]
		d.mu.Unlock()
		candidates = append(candidates, endpointCandidate{endpoint: endpoint, protocol: protocol, driver: driver})
	}
	return candidates, nil
}

// ensureResourceSizes probes each resource to determine its size before the
// download loop starts. When all resource sizes are known upfront, the API can
// compute correct task-level aggregate progress (sum of all resource segments
// divided by sum of all resource sizes), avoiding the 100%→partial→100%
// oscillation that occurs when sizes are discovered one resource at a time.
// Failures are non-fatal; the download loop will retry Prepares as needed.
// Returns a map of resourceID→size for resources whose size was successfully
// determined.
func (d *Engine) ensureResourceSizes(ctx context.Context, taskID int, resources []Resource) map[int]int64 {
	sizes := make(map[int]int64)
	for i := range resources {
		res := &resources[i]
		candidates, err := d.endpointCandidates(&Task{Endpoints: res.Endpoints})
		if err != nil {
			continue
		}
		for _, c := range candidates {
			if ctx.Err() != nil {
				return sizes
			}
			if c.driver == nil {
				continue
			}
			prepared, err := c.driver.Prepare(ctx, c.endpoint)
			if err != nil {
				continue
			}
			if prepared.Size > 0 {
				_ = d.updateResourceSize(taskID, res.ID, prepared.Size)
				sizes[res.ID] = prepared.Size
				break
			}
		}
	}
	return sizes
}

// absFilePath constructs absolute path: basePath + savePath + name.
func (d *Engine) absFilePath(savePath, name string) string {
	return filepath.Join(d.basePath, savePath, name)
}

// relLogPath converts absolute absPath to relative (strips basePath prefix).
func (d *Engine) relLogPath(absPath string) string {
	if d.basePath == "" {
		return absPath
	}
	rel, err := filepath.Rel(d.basePath, absPath)
	if err != nil || strings.HasPrefix(rel, "..") {
		return absPath
	}
	return rel
}

// filePathForResource resolves the absolute on-disk path for a task's resource.
func (d *Engine) filePathForResource(info *Task, endpointURL string) (string, error) {
	name := strings.TrimSpace(info.Name)
	if name == "" {
		if parsed, err := url.Parse(endpointURL); err == nil {
			name = filepath.Base(parsed.Path)
		}
	}
	name = filepath.Clean(name)
	name = strings.TrimLeft(name, "/")
	// Strip leading path traversal prefixes (same effect as filepath.Base but preserves subdirectories)
	for strings.HasPrefix(name, "../") {
		name = name[3:]
	}
	// Prevent path traversal attacks
	if name == "" || name == "." || name == ".." || strings.HasPrefix(name, "../") || strings.Contains(name, string(filepath.Separator)+"..") {
		return "", errors.New("无法确定下载文件名")
	}

	return d.absFilePath(info.SavePath, name), nil
}

// taskFilePath is the legacy function kept for backward compatibility.
func taskFilePath(info *Task, endpointURL string) (string, error) {
	if strings.TrimSpace(info.SavePath) == "" {
		return "", errors.New("保存路径不能为空")
	}
	name := strings.TrimSpace(info.Name)
	if name == "" {
		if parsed, err := url.Parse(endpointURL); err == nil {
			name = filepath.Base(parsed.Path)
		}
	}
	name = filepath.Clean(name)
	name = strings.TrimLeft(name, "/")
	// Strip leading path traversal prefixes (same effect as filepath.Base but preserves subdirectories)
	for strings.HasPrefix(name, "../") {
		name = name[3:]
	}
	// Prevent path traversal attacks
	if name == "" || name == "." || name == ".." || strings.HasPrefix(name, "../") || strings.Contains(name, string(filepath.Separator)+"..") {
		return "", errors.New("无法确定下载文件名")
	}

	savePath := filepath.Clean(info.SavePath)
	return filepath.Join(savePath, name), nil
}

func chooseSegmentCount(prepared PreparedResource) int {
	if !prepared.SupportsRange || prepared.Size <= minimumSegmentSize {
		return 1
	}
	count := int((prepared.Size + minimumSegmentSize - 1) / minimumSegmentSize)
	if count > defaultSegmentCount {
		count = defaultSegmentCount
	}
	return count
}

// splitFile 将文件等分为 n 个非空分片，余数分散到前面的分片中。
func splitFile(fileSize int64, n int) []SegmentRange {
	if n <= 0 || fileSize <= 0 {
		return nil
	}
	if int64(n) > fileSize {
		n = int(fileSize)
	}
	baseSize := fileSize / int64(n)
	remainder := fileSize % int64(n)
	ranges := make([]SegmentRange, n)
	var offset int64
	for i := 0; i < n; i++ {
		size := baseSize
		if int64(i) < remainder {
			size++
		}
		ranges[i] = SegmentRange{Index: i, OffsetStart: offset, OffsetEnd: offset + size - 1, Size: size}
		offset += size
	}
	return ranges
}

func (d *Engine) downloadFile(
	ctx context.Context,
	driver ProtocolDriver,
	endpoint Endpoint,
	filePath string,
	resourceID int,
	prepared PreparedResource,
	taskID int,
) error {
	segments, err := d.store.LoadSegmentInfo(resourceID)
	if err != nil {
		return fmt.Errorf("加载分片信息失败: %w", err)
	}
	ranges := []SegmentRange{{Index: 0, OffsetStart: 0, OffsetEnd: maxInt64(0, prepared.Size-1), Size: prepared.Size}}
	if len(segments) != 1 || segments[0].OffsetStart != 0 || segments[0].Size != prepared.Size {
		ids, err := d.store.CreateSegments(resourceID, endpoint.URL, ranges)
		if err != nil {
			return fmt.Errorf("创建分片记录失败: %w", err)
		}
		if len(ids) != 1 {
			return errors.New("创建分片记录失败: 返回的 ID 数量不正确")
		}
		segments = []Segment{{ID: ids[0], Index: 0, URL: endpoint.URL, Size: prepared.Size, OffsetEnd: ranges[0].OffsetEnd}}
	}

	var downloaded int64
	if fi, statErr := os.Stat(filePath); statErr == nil {
		downloaded = fi.Size()
	}
	if prepared.Size > 0 && downloaded == prepared.Size {
		if err := d.persistProgress(taskID, resourceID, segments[0].ID, downloaded, 0); err != nil {
			return err
		}
		d.updateTracker(taskID, resourceID, downloaded, 0)
		return nil
	}
	if !prepared.SupportsRange || downloaded < 0 || (prepared.Size > 0 && downloaded > prepared.Size) {
		downloaded = 0
	}

	for attempt := 0; attempt < maxReadAttempts; attempt++ {
		if err := context.Cause(ctx); err != nil {
			return err
		}
		useRange := prepared.SupportsRange && downloaded > 0
		request := ReadRequest{OffsetStart: downloaded, OffsetEnd: prepared.Size - 1, UseRange: useRange}
		reader, err := driver.Open(ctx, endpoint, request)
		if err != nil {
			if !waitForRetry(ctx, attempt) {
				return context.Cause(ctx)
			}
			if attempt == maxReadAttempts-1 {
				return fmt.Errorf("打开下载源失败: %w", err)
			}
			continue
		}

		flags := os.O_CREATE | os.O_WRONLY
		if useRange {
			flags |= os.O_APPEND
		} else {
			flags |= os.O_TRUNC
			downloaded = 0
		}
		file, openErr := os.OpenFile(filePath, flags, 0644)
		if openErr != nil {
			reader.Close()
			return fmt.Errorf("打开目标文件失败: %w", openErr)
		}

		err = d.copyReader(ctx, reader, file, prepared.Size, &downloaded, taskID, resourceID, func(total, speed int64) error {
			return d.persistProgress(taskID, resourceID, segments[0].ID, total, speed)
		})
		closeErr := errors.Join(reader.Close(), file.Close())
		if err == nil {
			err = closeErr
		}
		if err == nil && (prepared.Size <= 0 || downloaded == prepared.Size) {
			return d.persistProgress(taskID, resourceID, segments[0].ID, downloaded, 0)
		}
		if errors.Is(err, context.Canceled) {
			return err
		}
		if prepared.Size > 0 && downloaded >= prepared.Size {
			return fmt.Errorf("下载数据大小异常: 期望 %d 字节，实际 %d 字节", prepared.Size, downloaded)
		}
		if attempt == maxReadAttempts-1 {
			if err == nil {
				err = io.ErrUnexpectedEOF
			}
			return fmt.Errorf("下载读取失败: %w", err)
		}
		if !prepared.SupportsRange {
			downloaded = 0
		}
		if !waitForRetry(ctx, attempt) {
			return context.Cause(ctx)
		}
	}
	return io.ErrUnexpectedEOF
}

func (d *Engine) copyReader(
	ctx context.Context,
	reader io.Reader,
	writer io.Writer,
	expectedSize int64,
	downloaded *int64,
	taskID int,
	resourceID int,
	onProgress func(total, speed int64) error,
) error {
	buf := make([]byte, 32*1024)
	lastProgress := time.Now()
	lastLog := time.Now()
	lastDownloaded := *downloaded
	lastLogDownloaded := *downloaded
	for {
		chunkStart := time.Now()
		if err := context.Cause(ctx); err != nil {
			_ = onProgress(*downloaded, 0)
			return err
		}
		readBuf := buf
		if expectedSize > 0 {
			remaining := expectedSize - *downloaded
			if remaining == 0 {
				return nil
			}
			if remaining < int64(len(readBuf)) {
				readBuf = readBuf[:remaining]
			}
		}
		n, readErr := reader.Read(readBuf)
		if n > 0 {
			if _, err := writer.Write(readBuf[:n]); err != nil {
				return fmt.Errorf("写入文件失败: %w", err)
			}
			*downloaded += int64(n)
			if d.speedLimit > 0 {
				expected := time.Duration(float64(n) / float64(d.speedLimit) * float64(time.Second))
				elapsed := time.Since(chunkStart)
				if expected > elapsed {
					select {
					case <-ctx.Done():
						return context.Cause(ctx)
					case <-time.After(expected - elapsed):
					}
				}
			}
		}
		now := time.Now()
		elapsed := now.Sub(lastProgress).Seconds()
		var speed int64
		if elapsed > 0 {
			speed = int64(float64(*downloaded-lastDownloaded) / elapsed)
		}
		if err := onProgress(*downloaded, speed); err != nil {
			return err
		}
		lastProgress = now
		lastDownloaded = *downloaded
		// Progress log every 3 seconds for diagnostics
		if now.Sub(lastLog) >= progressLogInterval {
			if expectedSize > 0 {
				pct := float64(*downloaded) * 100 / float64(expectedSize)
				logSpeed := calcSpeed(lastLog, lastLogDownloaded, now, *downloaded)
				d.logger.Info().
					Int("taskID", taskID).
					Int("resourceID", resourceID).
					Int64("downloaded", *downloaded).
					Int64("totalSize", expectedSize).
					Float64("percent", pct).
					Str("speed", formatSpeed(logSpeed)).
					Msg("download progress")
			} else {
				d.logger.Info().
					Int("taskID", taskID).
					Int("resourceID", resourceID).
					Int64("downloaded", *downloaded).
					Msg("download progress (size unknown)")
			}
			lastLog = now
			lastLogDownloaded = *downloaded
		}
		if readErr != nil {
			if readErr == io.EOF {
				if expectedSize > 0 && *downloaded != expectedSize {
					return io.ErrUnexpectedEOF
				}
				return nil
			}
			return readErr
		}
	}
}

func (d *Engine) downloadSegments(
	ctx context.Context,
	driver ProtocolDriver,
	endpoint Endpoint,
	filePath string,
	resourceID int,
	fileSize int64,
	segmentCount int,
	taskID int,
) error {
	ranges := splitFile(fileSize, segmentCount)
	segments, err := d.store.LoadSegmentInfo(resourceID)
	if err != nil {
		return fmt.Errorf("加载分片信息失败: %w", err)
	}
	if !segmentsMatchRanges(segments, ranges) {
		ids, err := d.store.CreateSegments(resourceID, endpoint.URL, ranges)
		if err != nil {
			return fmt.Errorf("创建分片记录失败: %w", err)
		}
		if len(ids) != len(ranges) {
			return errors.New("创建分片记录失败: 返回的 ID 数量不正确")
		}
		segments = make([]Segment, len(ranges))
		for i, r := range ranges {
			segments[i] = Segment{ID: ids[i], Index: r.Index, URL: endpoint.URL, OffsetStart: r.OffsetStart, OffsetEnd: r.OffsetEnd, Size: r.Size}
		}
	}

	// Resume logic: if final file already exists with correct size, all segments are done.
	if fi, statErr := os.Stat(filePath); statErr == nil && fi.Size() == fileSize {
		d.updateTracker(taskID, resourceID, fileSize, 0)
		states := make([]segmentProgress, len(segments))
		for i, seg := range segments {
			states[i] = segmentProgress{slot: i, downloaded: seg.Size, done: true}
		}
		_ = d.persistAggregate(taskID, resourceID, segments, states)
		return nil
	}
	// Verify segment files match DB progress; reset only mismatched segments.
	for i := range segments {
		segPath := fmt.Sprintf("%s.seg%d", filePath, segments[i].Index)
		fi, statErr := os.Stat(segPath)
		if statErr != nil || fi.Size() != segments[i].Downloaded {
			segments[i].Downloaded = 0
			if err := d.store.UpdateSegmentProgress(segments[i].ID, 0); err != nil {
				return fmt.Errorf("重置分片进度失败: %w", err)
			}
			os.Remove(segPath)
		}
	}

	workerCtx, cancelWorkers := context.WithCancel(ctx)
	defer cancelWorkers()
	progressCh := make(chan segmentProgress, len(segments)*2)
	var wg sync.WaitGroup
	segSem := make(chan struct{}, d.segmentConcurrency)
	for slot, segment := range segments {
		if segment.Downloaded >= segment.Size {
			progressCh <- segmentProgress{slot: slot, downloaded: segment.Size, done: true}
			continue
		}
		wg.Add(1)
		go func(slot int, segment Segment) {
			defer wg.Done()
			select {
			case segSem <- struct{}{}:
			case <-workerCtx.Done():
				return
			}
			defer func() { <-segSem }()
			d.downloadSegment(workerCtx, driver, endpoint, filePath, segment, slot, progressCh)
		}(slot, segment)
	}
	go func() {
		wg.Wait()
		close(progressCh)
	}()

	states := make([]segmentProgress, len(segments))
	for i, segment := range segments {
		states[i].slot = i
		states[i].downloaded = segment.Downloaded
	}
	lastLog := time.Now()
	lastLogDownloaded := int64(0)
	for i := range states {
		lastLogDownloaded += states[i].downloaded
	}
	lastPersist := time.Now()
	var firstErr error
	var progressEventCount int64
	lastProgressEventCount := time.Now()
	lastProgressEventCountN := int64(0)
	for progress := range progressCh {
		progressEventCount++
		if progress.slot < 0 || progress.slot >= len(states) {
			if firstErr == nil {
				firstErr = errors.New("收到无效的分片进度索引")
				cancelWorkers()
			}
			continue
		}
		states[progress.slot] = progress
		if progress.err != nil && firstErr == nil {
			firstErr = progress.err
			cancelWorkers()
		}
		// Always update in-memory tracker for real-time WS progress.
		var totalStateDL, totalStateSpd int64
		for _, s := range states {
			totalStateDL += s.downloaded
			totalStateSpd += s.speed
		}
		d.updateTracker(taskID, resourceID, totalStateDL, totalStateSpd)
		// Throttle DB persistence to progressInterval to avoid excessive writes.
		if time.Since(lastPersist) >= progressInterval || progress.done || progress.err != nil {
			if err := d.persistAggregate(taskID, resourceID, segments, states); err != nil && firstErr == nil {
				firstErr = err
				cancelWorkers()
			}
			lastPersist = time.Now()
		}
		// Progress log every 3 seconds for diagnostics
		if time.Since(lastLog) >= progressLogInterval {
			var totalDl int64
			for _, s := range states {
				totalDl += s.downloaded
			}
			pct := float64(totalDl) * 100 / float64(fileSize)
			logSpeed := calcSpeed(lastLog, lastLogDownloaded, time.Now(), totalDl)
			// Count how many progress events were received per second in this window
			eventWindow := time.Since(lastProgressEventCount)
			eventsPerSec := float64(progressEventCount-lastProgressEventCountN) / eventWindow.Seconds()
			d.logger.Info().
				Int("taskID", taskID).
				Int("resourceID", resourceID).
				Int64("downloaded", totalDl).
				Int64("totalSize", fileSize).
				Float64("percent", pct).
				Str("speed", formatSpeed(logSpeed)).
				Int("segmentCount", len(segments)).
				Int64("totalEvents", progressEventCount).
				Float64("eventsPerSec", eventsPerSec).
				Msg("segment download progress")
			// Per-slot detail for diagnostics.
			for _, s := range states {
				segSize := segments[s.slot].Size
				var segPct float64
				if segSize > 0 {
					segPct = float64(s.downloaded) * 100 / float64(segSize)
				}
				d.logger.Info().
					Int("slot", s.slot).
					Int64("downloaded", s.downloaded).
					Int64("size", segSize).
					Float64("pct", segPct).
					Str("speed", formatSpeed(s.speed)).
					Bool("done", s.done).
					Msg("seg: detail")
			}
			lastLog = time.Now()
			lastLogDownloaded = totalDl
			lastProgressEventCount = time.Now()
			lastProgressEventCountN = progressEventCount
		}
	}
	if ctx.Err() != nil {
		return context.Cause(ctx)
	}
	if firstErr != nil {
		return fmt.Errorf("分片下载失败: %w", firstErr)
	}
	for _, state := range states {
		if !state.done {
			return errors.New("分片下载未完整结束")
		}
	}
	// Merge segment files into the final file.
	if err := mergeSegmentFiles(filePath, segments); err != nil {
		return fmt.Errorf("合并分片文件失败: %w", err)
	}
	// Clean up individual segment files.
	for _, seg := range segments {
		segPath := fmt.Sprintf("%s.seg%d", filePath, seg.Index)
		os.Remove(segPath)
	}
	return d.persistAggregate(taskID, resourceID, segments, states)
}

func segmentsMatchRanges(segments []Segment, ranges []SegmentRange) bool {
	if len(segments) != len(ranges) {
		return false
	}
	for i, segment := range segments {
		r := ranges[i]
		if segment.Index != r.Index || segment.OffsetStart != r.OffsetStart || segment.OffsetEnd != r.OffsetEnd || segment.Size != r.Size || segment.Downloaded < 0 || segment.Downloaded > segment.Size {
			return false
		}
	}
	return true
}

func (d *Engine) downloadSegment(
	ctx context.Context,
	driver ProtocolDriver,
	endpoint Endpoint,
	filePath string,
	segment Segment,
	slot int,
	progressCh chan<- segmentProgress,
) {
	downloaded := segment.Downloaded
	lastProgress := time.Now()
	lastDownloaded := downloaded
	lastSegLog := time.Now()
	lastSegLogDownloaded := downloaded

	segPath := fmt.Sprintf("%s.seg%d", filePath, segment.Index)
	file, err := os.OpenFile(segPath, os.O_CREATE|os.O_RDWR|os.O_APPEND, 0644)
	if err != nil {
		progressCh <- segmentProgress{slot: slot, downloaded: downloaded, done: true, err: fmt.Errorf("打开分片文件失败: %w", err)}
		return
	}
	defer file.Close()

	// Verify segment file size matches resume state; truncate and reset if mismatch.
	if fi, statErr := file.Stat(); statErr == nil {
		if fi.Size() != segment.Downloaded {
			if err := file.Truncate(0); err != nil {
				progressCh <- segmentProgress{slot: slot, downloaded: downloaded, done: true, err: fmt.Errorf("截断分片文件失败: %w", err)}
				return
			}
			downloaded = 0
		}
	}

	for attempt := 0; attempt < maxReadAttempts; attempt++ {
		if err := context.Cause(ctx); err != nil {
			progressCh <- segmentProgress{slot: slot, downloaded: downloaded, err: err}
			return
		}
		request := ReadRequest{OffsetStart: segment.OffsetStart + downloaded, OffsetEnd: segment.OffsetEnd, UseRange: true}
		openStart := time.Now()
		d.logger.Info().
			Int("slot", slot).
			Int("attempt", attempt+1).
			Int64("offset", segment.OffsetStart+downloaded).
			Int64("remaining", segment.Size-downloaded).
			Msg("seg: Open() starting")
		reader, err := driver.Open(ctx, endpoint, request)
		openElapsed := time.Since(openStart)
		if err != nil {
			d.logger.Info().
				Int("slot", slot).
				Int("attempt", attempt+1).
				Dur("elapsed", openElapsed).
				Err(err).
				Msg("seg: Open() failed")
			if attempt == maxReadAttempts-1 {
				progressCh <- segmentProgress{slot: slot, downloaded: downloaded, done: true, err: err}
				return
			}
			if !waitForRetry(ctx, attempt) {
				progressCh <- segmentProgress{slot: slot, downloaded: downloaded, err: context.Cause(ctx)}
				return
			}
			continue
		}
		d.logger.Info().
			Int("slot", slot).
			Int("attempt", attempt+1).
			Dur("openElapsed", openElapsed).
			Msg("seg: Open() done, reading")

		buf := make([]byte, 32*1024)
		for downloaded < segment.Size {
			chunkStart := time.Now()
			remaining := segment.Size - downloaded
			readBuf := buf
			if remaining < int64(len(readBuf)) {
				readBuf = readBuf[:remaining]
			}
			n, readErr := reader.Read(readBuf)
			if n > 0 {
				if _, err := file.Write(readBuf[:n]); err != nil {
					reader.Close()
					progressCh <- segmentProgress{slot: slot, downloaded: downloaded, done: true, err: err}
					return
				}
				downloaded += int64(n)
				if d.speedLimit > 0 {
					expected := time.Duration(float64(n) / float64(d.speedLimit) * float64(time.Second))
					elapsed := time.Since(chunkStart)
					if expected > elapsed {
						select {
						case <-ctx.Done():
							progressCh <- segmentProgress{slot: slot, downloaded: downloaded, err: context.Cause(ctx)}
							return
						case <-time.After(expected - elapsed):
						}
					}
				}
			}
			now := time.Now()
			elapsed := now.Sub(lastProgress).Seconds()
			var speed int64
			if elapsed > 0 {
				speed = int64(float64(downloaded-lastDownloaded) / elapsed)
			}
			progressCh <- segmentProgress{slot: slot, downloaded: downloaded, speed: speed}
			lastProgress = now
			lastDownloaded = downloaded
			// Periodic per-segment progress log for diagnostics (every ~1.5s or at 5% increments).
			segPct := float64(downloaded) * 100 / float64(segment.Size)
			if time.Since(lastSegLog) >= 1500*time.Millisecond ||
				int64(segPct) >= int64(float64(lastSegLogDownloaded)*100/float64(segment.Size))+5 {
				segLogSpeed := calcSpeed(lastSegLog, lastSegLogDownloaded, now, downloaded)
				d.logger.Info().
					Int("slot", slot).
					Int("index", segment.Index).
					Int64("dl", downloaded).
					Int64("size", segment.Size).
					Float64("pct", segPct).
					Str("speed", formatSpeed(segLogSpeed)).
					Msg("seg: progress")
				lastSegLog = now
				lastSegLogDownloaded = downloaded
			}
			if readErr != nil {
				reader.Close()
				d.logger.Info().
					Int("slot", slot).
					Err(readErr).
					Int64("progress", downloaded).
					Int64("total", segment.Size).
					Msg("seg: Read() error, will retry")
				if errors.Is(readErr, context.Canceled) || ctx.Err() != nil {
					progressCh <- segmentProgress{slot: slot, downloaded: downloaded, err: context.Cause(ctx)}
					return
				}
				break
			}
		}
		reader.Close()
		if downloaded == segment.Size {
			d.logger.Info().
				Int("slot", slot).
				Int64("size", segment.Size).
				Msg("seg: finished")
			progressCh <- segmentProgress{slot: slot, downloaded: downloaded, done: true}
			return
		}
		if attempt < maxReadAttempts-1 && !waitForRetry(ctx, attempt) {
			progressCh <- segmentProgress{slot: slot, downloaded: downloaded, err: context.Cause(ctx)}
			return
		}
	}
	progressCh <- segmentProgress{slot: slot, downloaded: downloaded, done: true, err: io.ErrUnexpectedEOF}
}

func mergeSegmentFiles(filePath string, segments []Segment) error {
	out, err := os.Create(filePath)
	if err != nil {
		return err
	}
	defer out.Close()
	for _, seg := range segments {
		segPath := fmt.Sprintf("%s.seg%d", filePath, seg.Index)
		f, err := os.Open(segPath)
		if err != nil {
			return fmt.Errorf("打开分片 %d 失败: %w", seg.Index, err)
		}
		_, err = io.Copy(out, f)
		f.Close()
		if err != nil {
			return fmt.Errorf("合并分片 %d 失败: %w", seg.Index, err)
		}
	}
	return nil
}

func waitForRetry(ctx context.Context, attempt int) bool {
	if attempt >= maxReadAttempts-1 {
		return true
	}
	delay := time.Duration(1<<attempt) * 100 * time.Millisecond
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}

func (d *Engine) persistProgress(taskID, resourceID, segmentID int, downloaded, speed int64) error {
	if err := d.store.UpdateSegmentProgress(segmentID, downloaded); err != nil {
		return fmt.Errorf("更新分片进度失败: %w", err)
	}
	if err := d.updateResourceProgress(taskID, resourceID, downloaded, speed); err != nil {
		return fmt.Errorf("更新任务进度失败: %w", err)
	}
	d.updateTracker(taskID, resourceID, downloaded, speed)
	return nil
}

func (d *Engine) persistAggregate(taskID, resourceID int, segments []Segment, states []segmentProgress) error {
	var totalDownloaded int64
	var totalSpeed int64
	for i, state := range states {
		totalDownloaded += state.downloaded
		totalSpeed += state.speed
		if err := d.store.UpdateSegmentProgress(segments[i].ID, state.downloaded); err != nil {
			return fmt.Errorf("更新分片进度失败: %w", err)
		}
	}
	if err := d.updateResourceProgress(taskID, resourceID, totalDownloaded, totalSpeed); err != nil {
		return fmt.Errorf("更新任务进度失败: %w", err)
	}
	d.updateTracker(taskID, resourceID, totalDownloaded, totalSpeed)
	return nil
}

func (d *Engine) finishTask(taskID int, filePath string, resourceExtensions map[int]string) error {
	// 1. Load task from Store to get full resource info
	info, err := d.store.LoadTask(taskID)
	if err != nil {
		return fmt.Errorf("加载任务信息失败: %w", err)
	}
	if info == nil {
		return errors.New("加载任务信息失败: task is nil")
	}

	// 2. Parse config and metadata
	d.logger.Info().
		Int("taskID", taskID).
		Str("rawConfig", info.Config).
		Str("rawMetadata", info.Metadata).
		Msg("finishTask: raw config and metadata")
	config, metadata := parseConfigAndMetadata(info.Config, info.Metadata)
	// Inject PlatformId from DB row into metadata for postprocessor routing.
	// MetadataJSON may not contain "platform" (it's a column on download_task_v1).
	if _, ok := metadata["platform"]; !ok && info.Platform != "" {
		metadata["platform"] = info.Platform
	}
	d.logger.Info().
		Int("taskID", taskID).
		Interface("config", config).
		Interface("metadata", metadata).
		Msg("finishTask: parsed config and metadata")

	// 3. Build PostprocessInfo with TargetExt from resourceExtensions
	ppResources := make([]PostprocessResource, 0, len(info.Resources))
	for _, r := range info.Resources {
		targetExt := resourceExtensions[r.ID]
		d.logger.Info().
			Int("taskID", taskID).
			Int("resourceID", r.ID).
			Str("resourceName", r.Name).
			Str("resourceType", r.ResourceType).
			Str("targetExt", targetExt).
			Msg("building postprocess resource info")
		ppResources = append(ppResources, PostprocessResource{
			ID:           r.ID,
			Name:         r.Name,
			Kind:         r.Kind,
			ResourceType: r.ResourceType,
			Extra:        r.Extra,
			TargetExt:    targetExt,
			FilePath:     d.absFilePath(info.SavePath, r.Name),
		})
	}

	// 4. Rename .tmp files to correct extensions (before postprocessing)
	if err := d.renameTempFiles(info.SavePath, ppResources); err != nil {
		return fmt.Errorf("重命名临时文件失败: %w", err)
	}

	// 5. Update resource names in DB (before postprocessor so assemble_html can read correct names)
	if err := d.persistResourceNames(taskID, ppResources); err != nil {
		d.logger.Warn().Int("taskID", taskID).Err(err).Msg("failed to update resource names")
	}

	// 6. Call postprocessor if set
	if d.postprocessor != nil {
		ppInfo := &PostprocessInfo{
			TaskID:    taskID,
			TaskName:  info.Name,
			SavePath:  info.SavePath,
			Config:    config,
			Metadata:  metadata,
			Resources: ppResources,
		}
		d.logger.Info().Int("taskID", taskID).Msg("starting postprocessing")
		if err := d.postprocessor.Process(context.Background(), ppInfo); err != nil {
			d.logger.Error().Int("taskID", taskID).Err(err).Msg("postprocessing failed")
			d.failTask(taskID, err.Error())
			return fmt.Errorf("后处理失败: %w", err)
		}
		d.logger.Info().Int("taskID", taskID).Msg("postprocessing completed")
	}

	// 7. Update resource names in DB again (postprocessor may have changed them)
	if err := d.persistResourceNames(taskID, ppResources); err != nil {
		d.logger.Warn().Int("taskID", taskID).Err(err).Msg("failed to update resource names (postprocessing)")
	}

	// Rebuild filePaths after possible postprocessing changes
	finalPaths := make([]string, 0, len(ppResources))
	for _, r := range ppResources {
		finalPaths = append(finalPaths, r.FilePath)
	}
	finalFilePath := strings.Join(finalPaths, ", ")

	// 8. Update task status
	d.logger.Info().Int("taskID", taskID).Msg("writing task completion status to DB")
	if err := d.store.FinishTask(taskID); err != nil {
		return fmt.Errorf("完成任务持久化失败: %w", err)
	}
	d.logger.Info().Int("taskID", taskID).Str("filePath", d.relLogPath(finalFilePath)).Msg("download completed")

	// 8. Post-download hook (async, non-blocking)
	if d.hooks != nil && d.hooks.HasFinishHook() {
		go d.invokeFinishHook(taskID, finalFilePath)
	}

	// 9. Emit EventFinished
	d.emit(taskID, EventFinished)
	d.deleteTracker(taskID)
	return nil
}

// renameTempFiles renames .tmp files to their correct extensions.
func (d *Engine) renameTempFiles(savePath string, resources []PostprocessResource) error {
	for i := range resources {
		r := &resources[i]
		if !strings.HasSuffix(r.Name, ".tmp") || r.TargetExt == "" {
			d.logger.Info().
				Int("resourceID", r.ID).
				Str("name", r.Name).
				Str("targetExt", r.TargetExt).
				Msg("renameTempFiles: skipped (not .tmp or no extension)")
			continue
		}
		newName := strings.TrimSuffix(r.Name, ".tmp") + r.TargetExt
		oldPath := d.absFilePath(savePath, r.Name)
		newPath := d.absFilePath(savePath, newName)

		if _, statErr := os.Stat(oldPath); os.IsNotExist(statErr) {
			d.logger.Warn().
			Int("resourceID", r.ID).
			Str("filePath", r.FilePath).
			Msg("temp file does not exist")
			continue
		}
		if err := os.Rename(oldPath, newPath); err != nil {
			return fmt.Errorf("重命名 %s -> %s: %w", oldPath, newPath, err)
		}
		d.logger.Info().
			Int("resourceID", r.ID).
			Str("oldPath", d.relLogPath(oldPath)).
			Str("newPath", d.relLogPath(newPath)).
			Msg("file renamed")

		r.Name = newName
		r.FilePath = newPath
	}
	return nil
}

// persistResourceNames updates resource names in the database.
func (d *Engine) persistResourceNames(taskID int, resources []PostprocessResource) error {
	store, ok := d.store.(OutputNameStore)
	if !ok {
		return nil
	}
	for _, r := range resources {
		update := OutputNameUpdate{
			TaskID:       taskID,
			ResourceID:   r.ID,
			ResourceName: r.Name,
		}
		d.logger.Info().
			Int("taskID", taskID).
			Int("resourceID", r.ID).
			Str("resourceName", r.Name).
			Msg("updating resource name in DB")
		if err := store.UpdateOutputName(update); err != nil {
			return fmt.Errorf("更新资源名失败 resource_id=%d: %w", r.ID, err)
		}
	}
	return nil
}

func (d *Engine) invokeFinishHook(taskID int, filePathsStr string) {
	info, err := d.store.LoadTask(taskID)
	if err != nil {
		d.logger.Warn().Int("taskID", taskID).Err(err).Msg("failed to load task info, skipping finish hook")
		return
	}

	filePaths := strings.Split(filePathsStr, ", ")

	resources := make([]ResourceInfo, 0, len(info.Resources))
	for _, r := range info.Resources {
		endpoints := make([]EndpointInfo, 0, len(r.Endpoints))
		for _, e := range r.Endpoints {
			endpoints = append(endpoints, EndpointInfo{
				Protocol: e.Protocol,
				URL:      e.URL,
			})
		}
		resources = append(resources, ResourceInfo{
			ID:        r.ID,
			Name:      r.Name,
			Kind:      r.ResourceType,
			Extra:     r.Extra,
			Endpoints: endpoints,
		})
	}

	config, metadata := parseConfigAndMetadata(info.Config, info.Metadata)

	ctx := &FinishContext{
		Task: TaskInfo{
			Name:     info.Name,
			SavePath: info.SavePath,
			Config:   config,
		},
		Config:    config,
		Metadata:  metadata,
		Resources: resources,
		FilePaths: filePaths,
		SavePath:  info.SavePath,
	}

	if err := d.hooks.InvokeFinishHook(ctx); err != nil {
		d.logger.Warn().Err(err).Msg("finish hook execution failed")
	}
}

func (d *Engine) pauseTask(taskID int) {
	_ = d.store.UpdateStatus(taskID, TaskStatusPaused)
	_ = d.store.DeactivateConnections(taskID)
	d.logger.Info().Int("taskID", taskID).Msg("task paused")
	d.emit(taskID, EventPaused)
	d.deleteTracker(taskID)
}

func (d *Engine) failTask(taskID int, errMsg string) {
	_ = d.store.UpdateStatus(taskID, TaskStatusFailed)
	_ = d.store.DeactivateConnections(taskID)
	_ = d.store.RecordError(taskID, errMsg)
	d.logger.Error().Int("taskID", taskID).Str("error", errMsg).Msg("task failed")
	d.emit(taskID, EventFailed)
	d.deleteTracker(taskID)
}

func (d *Engine) emit(taskID int, event EventType) {
	d.eventMu.RLock()
	handler := d.onEvent
	d.eventMu.RUnlock()
	if handler != nil {
		handler(taskID, event, nil)
	}
}

// emitProgress emits an EventProgress event with the current in-memory
// progress snapshot, avoiding any database round-trip.
func (d *Engine) emitProgress(taskID int) {
	p := d.snapshotProgress(taskID)
	if p == nil {
		d.logger.Info().Int("taskID", taskID).Msg("progress: skip emit (no change)")
		return
	}
	msg := "progress: emit to handler"
	if p.Keepalive {
		msg = "progress: emit keepalive"
	}
	d.logger.Info().
		Int("taskID", taskID).
		Int64("downloaded", p.Downloaded).
		Int64("totalSize", p.TotalSize).
		Int64("speed", p.Speed).
		Float64("pct", float64(p.Downloaded)*100/float64(maxInt64(1, p.TotalSize))).
		Msg(msg)
	d.eventMu.RLock()
	handler := d.onEvent
	d.eventMu.RUnlock()
	if handler != nil {
		handler(taskID, EventProgress, p)
	}
}

// snapshotProgress builds a TaskProgress from the in-memory tracker.
// Speed values come from the download loop (copyReader/downloadSegment) which
// computes speed every progressInterval (500ms). The periodic ticker decouples
// emission frequency from the download loop, making it independently configurable
// via ProgressEmitInterval without losing speed accuracy.
// Returns nil if no progress tracker exists for the given task.
func (d *Engine) snapshotProgress(taskID int) *TaskProgress {
	d.progressMu.Lock()
	tracker, ok := d.progressCache[taskID]
	d.progressMu.Unlock()
	if !ok {
		return nil
	}
	tracker.mu.Lock()
	defer tracker.mu.Unlock()

	var totalDownloaded int64
	var totalSpeed int64
	p := &TaskProgress{
		Resources: make([]ResourceProgress, 0, len(tracker.resources)),
	}
	for _, rID := range tracker.order {
		r := tracker.resources[rID]
		p.TotalSize += r.size
		p.Downloaded += r.downloaded
		p.Speed += r.speed
		totalDownloaded += r.downloaded
		totalSpeed += r.speed
		p.ResourceCount++
		p.Resources = append(p.Resources, ResourceProgress{
			ID:           rID,
			Name:         r.name,
			Kind:         r.kind,
			ResourceType: r.resourceType,
			Size:         r.size,
			Downloaded:   r.downloaded,
			Speed:        r.speed,
		})
	}
	// Skip emission if downloaded and speed haven't changed since last broadcast.
	// This prevents duplicate WS pushes when the progress emit interval (180ms) is
	// shorter than the segment progress reporting interval (500ms).
	// However, if >500ms has passed since the last real emission, emit anyway so
	// the frontend knows the download is still alive (e.g. during segment
	// connection establishment which can take 1-5 seconds).
	isKeepalive := false
	if totalDownloaded == tracker.lastEmitDownloaded && totalSpeed == tracker.lastEmitSpeed && totalDownloaded != p.TotalSize {
		if time.Since(tracker.lastEmitTime) < 500*time.Millisecond {
			return nil
		}
		isKeepalive = true
	}
	p.Keepalive = isKeepalive
	tracker.lastEmitDownloaded = totalDownloaded
	tracker.lastEmitSpeed = totalSpeed
	tracker.lastEmitTime = time.Now()
	return p
}

// initTracker creates a new progress tracker for the given task.
func (d *Engine) initTracker(taskID int, resourceSizes map[int]int64, resources []Resource) {
	tracker := &progressTracker{
		resources: make(map[int]*resourceTracker),
		order:     make([]int, 0, len(resources)),
	}
	for _, r := range resources {
		sz := resourceSizes[r.ID]
		tracker.resources[r.ID] = &resourceTracker{
			size:         sz,
			name:         r.Name,
			kind:         r.Kind,
			resourceType: r.ResourceType,
		}
		tracker.order = append(tracker.order, r.ID)
	}
	d.progressMu.Lock()
	d.progressCache[taskID] = tracker
	d.progressMu.Unlock()
}

// updateTracker updates a resource's downloaded bytes and speed in the in-memory tracker.
// speed comes from the download loop (copyReader/downloadSegment) computed at progressInterval (500ms).
func (d *Engine) updateTracker(taskID, resourceID int, downloaded, speed int64) {
	d.progressMu.Lock()
	tracker, ok := d.progressCache[taskID]
	d.progressMu.Unlock()
	if !ok {
		return
	}
	tracker.mu.Lock()
	if r, ok := tracker.resources[resourceID]; ok {
		r.downloaded = downloaded
		r.speed = speed
	}
	tracker.mu.Unlock()
}

// updateTrackerSize updates a resource's total size in the in-memory tracker.
// Called when Prepare discovers the actual file size during download, ensuring
// the WebSocket progress push reflects accurate size even for single-resource tasks.
func (d *Engine) updateTrackerSize(taskID, resourceID int, size int64) {
	d.progressMu.Lock()
	tracker, ok := d.progressCache[taskID]
	d.progressMu.Unlock()
	if !ok {
		return
	}
	tracker.mu.Lock()
	if r, ok := tracker.resources[resourceID]; ok {
		r.size = size
	}
	tracker.mu.Unlock()
}

// deleteTracker removes the progress tracker for a finished/failed task.
func (d *Engine) deleteTracker(taskID int) {
	d.progressMu.Lock()
	delete(d.progressCache, taskID)
	d.progressMu.Unlock()
}

func maxInt64(a, b int64) int64 {
	if a > b {
		return a
	}
	return b
}

// buildResourceMeta 从 resource.Extra 和 task config 构建简化的 ResourceMeta。
// resource.Extra 由各平台的 BuildDownloadTask 填充，不同平台的字段不同。
func buildResourceMeta(extra map[string]string, config map[string]any) ResourceMeta {
	meta := ResourceMeta{
		DownloadAt: time.Now().Unix(),
	}
	if extra != nil {
		meta.ID = extra["id"]
		meta.Title = extra["title"]
		meta.Spec = extra["spec"]
		meta.Author = extra["author"]
		if v, err := strconv.ParseInt(extra["created_at"], 10, 64); err == nil {
			meta.CreatedAt = v
		}
	}
	if config != nil {
		if platform, ok := config["platform"].(string); ok {
			meta.Platform = platform
		}
	}
	return meta
}

// buildTemplateMeta 从 resource.Extra 和 task config 构建 {{var}} 模板替换的元数据映射。
func buildTemplateMeta(extra map[string]string, config map[string]any, currentName string) map[string]string {
	meta := make(map[string]string)
	meta["download_at"] = time.Now().Format("2006-01-02")
	meta["filename"] = currentName
	if extra != nil {
		meta["id"] = extra["id"]
		meta["title"] = extra["title"]
		meta["spec"] = extra["spec"]
		meta["author"] = extra["author"]
		meta["created_at"] = extra["created_at"]
	}
	// 用户 config 中的 spec 覆盖资源元数据中的 spec
	if config != nil {
		if spec, ok := config["spec"].(string); ok && spec != "" {
			meta["spec"] = spec
		}
	}
	return meta
}

// parseConfigAndMetadata 解析下载配置和内容元数据 JSON。
// 返回合并后的 config map 和单独的 metadata map。
func parseConfigAndMetadata(configJSON, metadataJSON string) (map[string]any, map[string]any) {
	result := make(map[string]any)
	meta := make(map[string]any)
	if configJSON != "" {
		json.Unmarshal([]byte(configJSON), &result)
	}
	if metadataJSON != "" {
		if json.Unmarshal([]byte(metadataJSON), &meta) == nil {
			for k, v := range meta {
				if _, exists := result[k]; !exists {
					result[k] = v
				}
			}
		}
	}
	// Protect against json.Unmarshal setting maps to nil when input is "null".
	if result == nil {
		result = make(map[string]any)
	}
	if meta == nil {
		meta = make(map[string]any)
	}
	return result, meta
}

// calcSpeed computes download speed (bytes/sec) between two points in time.
func calcSpeed(t0 time.Time, downloaded0 int64, t1 time.Time, downloaded1 int64) int64 {
	elapsed := t1.Sub(t0).Seconds()
	if elapsed <= 0 || downloaded1 <= downloaded0 {
		return 0
	}
	return int64(float64(downloaded1-downloaded0) / elapsed)
}

// formatSpeed formats a speed value (bytes/sec) into a human-readable string.
func formatSpeed(bytesPerSec int64) string {
	if bytesPerSec <= 0 {
		return "0 B/s"
	}
	// Keep it simple: KB/s or MB/s
	if bytesPerSec >= 1024*1024 {
		return fmt.Sprintf("%.1f MB/s", float64(bytesPerSec)/(1024*1024))
	}
	return fmt.Sprintf("%.0f KB/s", float64(bytesPerSec)/1024)
}

// formatSize formats a byte count into a human-readable string.
func formatSize(bytes int64) string {
	if bytes <= 0 {
		return "0 B"
	}
	const unit = 1024
	if bytes < unit {
		return fmt.Sprintf("%d B", bytes)
	}
	div, exp := int64(unit), 0
	for n := bytes / unit; n >= unit; n /= unit {
		div *= unit
		exp++
	}
	units := []string{"KB", "MB", "GB", "TB"}
	return fmt.Sprintf("%.1f %s", float64(bytes)/float64(div), units[exp])
}

// getConfigBool 从 task 的配置 JSON 中读取指定布尔键的值。
func getConfigBool(configJSON, key string) bool {
	if configJSON == "" {
		return false
	}
	var cfg map[string]interface{}
	if err := json.Unmarshal([]byte(configJSON), &cfg); err != nil {
		return false
	}
	if v, ok := cfg[key]; ok {
		if b, ok := v.(bool); ok {
			return b
		}
	}
	return false
}

// getConfigString 从 task 的配置 JSON 中读取指定字符串键的值。
func getConfigString(configJSON, key string) string {
	if configJSON == "" {
		return ""
	}
	var cfg map[string]interface{}
	if err := json.Unmarshal([]byte(configJSON), &cfg); err != nil {
		return ""
	}
	if v, ok := cfg[key]; ok {
		if s, ok := v.(string); ok {
			return s
		}
	}
	return ""
}

// findNextDuplicateName 在文件已存在时查找下一个可用的 (n) 数字后缀文件名。
// 例如 baseName.mp4 已存在 → 尝试 baseName(1).mp4, baseName(2).mp4 ...
func (d *Engine) findNextDuplicateName(task *Task, existingPath, dir, baseName, ext string) string {
	tmpExt := ".tmp"
	for counter := 1; ; counter++ {
		candidate := fmt.Sprintf("%s(%d)%s", baseName, counter, tmpExt)
		candidatePath := d.absFilePath(task.SavePath, filepath.Join(dir, candidate))
		if _, err := os.Stat(candidatePath); os.IsNotExist(err) {
			return dir + candidate
		}
		d.logger.Info().
			Int("taskID", task.ID).
			Int("resourceID", task.ResourceID).
			Str("fileName", dir+candidate).
			Msg("duplicate file name exists, incrementing counter")
	}
}

// persistResourceName 将资源名更新到数据库。reason 用于日志标注触发场景。
func (d *Engine) persistResourceName(task *Task, resourceName, originalDBName, reason string) (bool, error) {
	if resourceName == originalDBName {
		d.logger.Info().
			Int("taskID", task.ID).
			Int("resourceID", task.ResourceID).
			Str("reason", reason).
			Msg("filename matches DB, skipping DB update")
		return false, nil
	}
	update := OutputNameUpdate{
		TaskID:       task.ID,
		ResourceID:   task.ResourceID,
		ResourceName: resourceName,
	}
	d.logger.Info().
		Int("taskID", task.ID).
		Int("resourceID", task.ResourceID).
		Str("reason", reason).
		Int("updateTaskID", update.TaskID).
		Int("updateResourceID", update.ResourceID).
		Str("updateResourceName", update.ResourceName).
		Msg("updating resource name in DB")
	if store, ok := d.store.(OutputNameStore); ok {
		if err := store.UpdateOutputName(update); err != nil {
			return false, fmt.Errorf("更新下载文件名到数据库失败: %w", err)
		}
		d.logger.Info().
			Int("taskID", task.ID).
			Int("resourceID", task.ResourceID).
			Str("oldName", originalDBName).
			Str("newName", resourceName).
			Msg("resource name updated in DB")
	} else {
		d.logger.Warn().
			Int("taskID", task.ID).
			Int("resourceID", task.ResourceID).
			Msg("store does not implement OutputNameStore, skipping DB update")
	}
	return true, nil
}
