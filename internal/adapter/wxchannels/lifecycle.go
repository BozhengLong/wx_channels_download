package wxchannels

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"time"

	"github.com/rs/zerolog"
	"gorm.io/gorm"

	"wx_channel/internal/adapterctx"
	"wx_channel/internal/database/model"
	"wx_channel/internal/download/registry"
	"wx_channel/internal/events"
	"wx_channel/internal/pipeline"
)

// RegisterLifecycleHooks subscribes to download lifecycle events and triggers
// the post-processing pipeline for wxchannels tasks.
func RegisterLifecycleHooks(ctx adapterctx.AdapterContext) {
	if ctx.Bus == nil || ctx.DB == nil {
		return
	}
	logger := &ctx.Logger
	basePath := ctx.BasePath

	ctx.Bus.Subscribe(events.TypeDownloadTaskFinished, func(e events.Event) {
		ev, ok := e.(events.DownloadTaskFinished)
		if !ok {
			return
		}
		onDownloadFinished(ctx.DB, logger, basePath, ev.TaskID)
	})
}

// onDownloadFinished loads task and content data, populates the pipeline context,
// and runs the platform's post-processing pipeline.
func onDownloadFinished(db *gorm.DB, logger *zerolog.Logger, basePath string, taskID int) {
	// 1. Load task from DB
	var task model.DownloadTaskV1
	if err := db.Where("id = ?", taskID).First(&task).Error; err != nil {
		logger.Warn().Err(err).Int("task_id", taskID).Msg("postprocess: load task failed")
		return
	}

	// 3. Parse config_json into a generic map for pipeline consumption.
	var cfg map[string]any
	if task.ConfigJSON != "" {
		json.Unmarshal([]byte(task.ConfigJSON), &cfg)
	}
	if cfg == nil {
		cfg = make(map[string]any)
	}

	// 4. Check if handler implements PostProcessor
	h := registry.Get(PlatformID)
	if h == nil {
		return
	}
	pp, ok := h.(registry.PostProcessor)
	if !ok {
		return
	}

	// 4. Load first resource to determine the input file path
	var resource model.DownloadResource
	if err := db.Where("task_id = ?", taskID).Order("merge_order ASC, id ASC").First(&resource).Error; err != nil {
		logger.Warn().Err(err).Int("task_id", taskID).Msg("postprocess: load resource failed")
		return
	}

	inputFile := filepath.Join(basePath, resource.Name)

	// 6. Populate pipeline context
	pc := pipeline.NewContext()
	pc.Values["input_file"] = inputFile
	pc.Values["save_path"] = basePath
	pc.Values["task_id"] = taskID
	pc.Values["db"] = db
	pc.Values["config"] = cfg // 用户提交的下载配置 map

	// 直播流（STREAM）使用专用后处理管道：ffmpeg remux 为 MP4
	if resource.ResourceType == model.ResourceTypeStream {
		logger.Info().Int("task_id", taskID).Str("file", inputFile).Msg("postprocess: stream detected, running stream pipeline")
		sp := StreamPostProcessPipeline(pc)
		sp.OnEvent = buildPipelineLogger(logger, taskID)
		go func() {
			if result, err := sp.Run(context.Background(), pc); err != nil {
				logPipelineRunError(logger, taskID, inputFile, err, "postprocess: stream pipeline failed")
				markTaskFailed(db, logger, taskID, err)
			} else if result != nil {
				logger.Info().Int("task_id", taskID).Dur("duration", result.Duration).Msg("postprocess: stream pipeline completed")
			}
		}()
		return
	}

	// 通过 resource.Extra 中的 decode_key 判断是否需要解密
	var resourceExtra map[string]string
	if resource.Extra != "" {
		json.Unmarshal([]byte(resource.Extra), &resourceExtra)
	}
	decodeKey := resourceExtra["decode_key"]
	if decodeKey == "" {
		logger.Info().Int("task_id", taskID).Str("kind", resource.Kind).Msg("postprocess: resource has no decode_key, skipping")
		return
	}

	// 非 STREAM 资源走常规管道
	pc.Values["decode_key"] = decodeKey

	// 7. Build and run pipeline
	p := pp.PostProcessPipeline(pc)
	p.OnEvent = func(evt pipeline.Event) {
		switch evt.Kind {
		case pipeline.EventNodeError:
			logger.Error().
				Str("pipeline", evt.Pipeline).
				Str("node", evt.NodeID).
				Err(evt.Error).
				Int("task_id", taskID).
				Msg("postprocess: pipeline node error")
		case pipeline.EventPipelineDone:
			logger.Info().
				Str("pipeline", evt.Pipeline).
				Int("task_id", taskID).
				Msg("postprocess: pipeline done")
		}
	}

	logger.Info().Int("task_id", taskID).Str("file", inputFile).Msg("postprocess: starting pipeline")

	ctx := context.Background()
	if result, err := p.Run(ctx, pc); err != nil {
		logPipelineRunError(logger, taskID, inputFile, err, "postprocess: pipeline failed")
		markTaskFailed(db, logger, taskID, err)
	} else if result != nil {
		logger.Info().Int("task_id", taskID).Dur("duration", result.Duration).Msg("postprocess: pipeline completed")
	}
}

// markTaskFailed 将任务标记为失败并写入错误信息到数据库。
func markTaskFailed(db *gorm.DB, logger *zerolog.Logger, taskID int, err error) {
	now := time.Now().UnixMilli()
	if updateErr := db.Model(&model.DownloadTaskV1{}).Where("id = ?", taskID).
		Updates(map[string]any{
			"status":        model.TaskStatusFailed,
			"error_message": err.Error(),
			"updated_at":    now,
		}).Error; updateErr != nil {
		logger.Warn().Err(updateErr).Int("task_id", taskID).Msg("postprocess: 回写失败状态到数据库失败")
	} else {
		logger.Info().Int("task_id", taskID).Int("status", model.TaskStatusFailed).Msg("postprocess: 任务已标记为失败")
	}
}

// logPipelineRunError 记录管道运行失败的节点、底层原因和输入文件。
func logPipelineRunError(logger *zerolog.Logger, taskID int, inputFile string, err error, message string) {
	event := logger.Error().
		Err(err).
		Str("error_detail", err.Error()).
		Int("task_id", taskID).
		Str("file", inputFile)

	var nodeErr *pipeline.NodeError
	if errors.As(err, &nodeErr) {
		event = event.
			Str("pipeline", nodeErr.Pipeline).
			Str("node", nodeErr.NodeID).
			Str("node_type", nodeErr.NodeType)
		if nodeErr.Err != nil {
			event = event.Str("cause", nodeErr.Err.Error())
		}
	}

	event.Msgf("%s: %v", message, err)
}

// buildPipelineLogger 创建管道事件日志回调，供 STREAM 等管道复用。
func buildPipelineLogger(logger *zerolog.Logger, taskID int) func(pipeline.Event) {
	return func(evt pipeline.Event) {
		switch evt.Kind {
		case pipeline.EventNodeError:
			logger.Error().
				Str("pipeline", evt.Pipeline).
				Str("node", evt.NodeID).
				Err(evt.Error).
				Int("task_id", taskID).
				Msg("postprocess: pipeline node error")
		case pipeline.EventPipelineDone:
			logger.Info().
				Str("pipeline", evt.Pipeline).
				Int("task_id", taskID).
				Msg("postprocess: pipeline done")
		}
	}
}
